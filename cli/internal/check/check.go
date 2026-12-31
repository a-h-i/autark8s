// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package check runs native and shell checks in parallel and reports them in name order.
package check

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/capacity"
	"github.com/a-h-i/autark8s/cli/internal/check/home"
	"github.com/a-h-i/autark8s/cli/internal/platform"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

type entry struct {
	origin string
	native func(context.Context, tool.Env) error
}

// Options say which checks run. Folders add the checks of each folder to the embedded ones; Only runs only the named
// checks, and Skip then leaves the named ones out.
type Options struct {
	Folders    []string
	Only, Skip []string
}

// Result is one check's verdict, and what it printed.
type Result struct {
	Name   string
	Passed bool
	Output string
}

// Run runs the checks on the tree env's root names, which need not be a project, and returns their results in name order.
func Run(ctx context.Context, env tool.Env, github release.GitHub, opts Options) ([]Result, error) {
	files, err := checks(opts.Folders)
	if err != nil {
		return nil, err
	}
	names, err := chosen(files, opts)
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "autark8s-check-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	checkHome, trees, builds, tmp := filepath.Join(work, "home"), filepath.Join(work, "trees"), filepath.Join(work, "builds"), filepath.Join(work, "tmp")
	if err := layOutHome(checkHome); err != nil {
		return nil, err
	}
	for _, d := range []string{trees, builds, tmp} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return nil, err
		}
	}
	for name, item := range files {
		if !strings.HasPrefix(item.origin, "home/") {
			continue
		}
		item.origin = filepath.Join(work, item.origin)
		files[name] = item
	}
	root := env.Root()
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	env = env.With("REPO_ROOT", root).With("CHECK_HOME", checkHome).With("CHECK_TREES", trees).With("CHECK_BUILDS", builds).With("TMPDIR", tmp).With("AUTARK8S", self)
	if _, err := os.Stat(filepath.Join(root, project.File)); err == nil {
		env = env.With("AUTARK8S_PROJECT", root)
	}
	if err := layOutTrees(ctx, env, github, trees); err != nil {
		return nil, err
	}

	readers := 0
	for _, name := range names {
		if files[name].native == nil && readsBuilds(files[name].origin) {
			readers++
		}
	}
	if readers > 1 {
		if err := layOutBuilds(ctx, env, trees, builds); err != nil {
			return nil, err
		}
	}

	results := make([]Result, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = runOne(ctx, env, name, files[name])
		}()
	}
	wg.Wait()
	return results, ctx.Err()
}

// Names are the built-in checks, sorted.
func Names() []string {
	files, _ := checks(nil) // without folders, only a broken build fails
	return slices.Sorted(maps.Keys(files))
}

// checks registers native, embedded and custom checks by name.
func checks(folders []string) (map[string]entry, error) {
	files := map[string]entry{}
	add := func(name string, item entry) error {
		if have, ok := files[name]; ok {
			return fmt.Errorf("check %s is in two files: %s and %s", name, have.origin, item.origin)
		}
		files[name] = item
		return nil
	}
	if err := add("topology-schema", entry{origin: "built-in topology-schema", native: topologySchema}); err != nil {
		return nil, err
	}
	embedded, err := fs.Glob(home.FS, "check.d/*.sh")
	if err != nil {
		return nil, err
	}
	for _, path := range embedded {
		if err := add(strings.TrimSuffix(filepath.Base(path), ".sh"), entry{origin: "home/" + path}); err != nil {
			return nil, err
		}
	}
	for _, folder := range folders {
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("no such directory: %s", folder)
		}
		dir, err := filepath.Abs(folder)
		if err != nil {
			return nil, err
		}
		found, err := fs.Glob(os.DirFS(dir), "*.sh")
		if err != nil {
			return nil, err
		}
		for _, name := range found {
			if err := add(strings.TrimSuffix(name, ".sh"), entry{origin: filepath.Join(dir, name)}); err != nil {
				return nil, err
			}
		}
	}
	return files, nil
}

// chosen are the names of the checks to run, sorted.
func chosen(files map[string]entry, opts Options) ([]string, error) {
	all := slices.Sorted(maps.Keys(files))
	for _, n := range slices.Concat(opts.Only, opts.Skip) {
		if !slices.Contains(all, n) {
			return nil, fmt.Errorf("unknown check: %s (checks: %s)", n, strings.Join(all, " "))
		}
	}
	names := all
	if len(opts.Only) > 0 {
		names = slices.Compact(slices.Sorted(slices.Values(opts.Only)))
	}
	names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return slices.Contains(opts.Skip, n) })
	if len(names) == 0 {
		return nil, errors.New("--skip leaves no check to run")
	}
	return names, nil
}

// layOutHome writes the embedded home, with capacity.sh in its lib/, to dir.
func layOutHome(dir string) error {
	if err := os.CopyFS(dir, home.FS); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "lib", "capacity.sh"), []byte(capacity.Script), 0o644)
}

// layOutTrees lays out, in trees/<cluster>, the tree Flux builds each cluster on Flux from, once for every check that
// builds it. A cluster whose tree can't be laid out gets trees/<cluster>.err, saying why; failing to remove the tree or
// write the .err is the run's error.
func layOutTrees(ctx context.Context, env tool.Env, github release.GitHub, trees string) error {
	for _, cluster := range fluxClusters(env.Root()) {
		dir := filepath.Join(trees, cluster)
		err := platform.Compose(ctx, env, github, cluster, dir)
		if err == nil {
			continue
		}
		if recordErr := errors.Join(os.RemoveAll(dir), os.WriteFile(dir+".err", []byte(err.Error()), 0o600)); recordErr != nil {
			return fmt.Errorf("lay out %s's tree: %w; and record why: %w", cluster, err, recordErr)
		}
	}
	return nil
}

// readsBuilds says whether the check in file calls cluster_build of lib/lib.sh.
func readsBuilds(file string) bool {
	script, err := os.ReadFile(file)
	return err == nil && bytes.Contains(script, []byte("cluster_build "))
}

// layOutBuilds builds each folder Flux builds for a cluster, once for every check that reads it, and writes what
// kustomize prints to builds/<the folder in trees>.yaml. A build that fails or warns is left out: cluster_build repeats
// it, so that each check reports it as its own.
func layOutBuilds(ctx context.Context, env tool.Env, trees, builds string) error {
	var folders []string
	for _, layer := range []string{"", "controllers", "configs", "apps", "etcd-backup"} {
		found, err := fs.Glob(os.DirFS(trees), filepath.Join("*", "kubernetes", "*", layer, "kustomization.yaml"))
		if err != nil {
			return err
		}
		for _, file := range found {
			parts := strings.Split(file, "/")
			if parts[0] == parts[2] {
				folders = append(folders, filepath.Dir(file))
			}
		}
	}
	errs := make([]error, len(folders))
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i, folder := range folders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			var out, warnings bytes.Buffer
			cmd := env.Command(ctx, "kustomize", "build", filepath.Join(trees, folder))
			cmd.Stdout, cmd.Stderr = &out, &warnings
			if err := runGroup(cmd); err != nil || warnings.Len() > 0 {
				return
			}
			file := filepath.Join(builds, folder+".yaml")
			errs[i] = errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, out.Bytes(), 0o600))
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// fluxClusters are the clusters with a kubernetes/<cluster>/<cluster>.autark8s.yaml, sorted.
func fluxClusters(root string) []string {
	entries, _ := os.ReadDir(filepath.Join(root, "kubernetes"))
	var clusters []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(root, "kubernetes", e.Name(), e.Name()+".autark8s.yaml")); e.IsDir() && err == nil {
			clusters = append(clusters, e.Name())
		}
	}
	return clusters
}

// termGrace is the longest an interrupted check has to stop after SIGTERM before its process group is killed.
var termGrace = 5 * time.Second

// runGroup runs cmd in a process group of its own, which a cancel ends: what cmd started stops with it.
func runGroup(cmd tool.Cmd) error {
	interrupted := false
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		} else if err != nil {
			return err
		}
		interrupted = true
		return nil
	}
	cmd.WaitDelay = termGrace
	err := cmd.Run()
	if interrupted {
		// A tool that outlived the SIGTERM must not outlive the run, which removes its TMPDIR.
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return err
}

// runOne runs one selected check.
func runOne(ctx context.Context, env tool.Env, name string, item entry) Result {
	if item.native != nil {
		err := item.native(ctx, env)
		if err != nil {
			return Result{Name: name, Output: err.Error()}
		}
		return Result{Name: name, Passed: true}
	}
	script := `source "$CHECK_HOME/lib/lib.sh" && source "$1" && "check_${2//-/_}"`
	cmd := env.Bash(ctx, script, item.origin, name)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := runGroup(cmd)
	var exited *exec.ExitError
	if err != nil && !errors.As(err, &exited) {
		fmt.Fprintf(&out, "the check could not be run to its end: %v\n", err)
	}
	return Result{Name: name, Passed: err == nil, Output: strings.TrimRight(out.String(), "\n")}
}
