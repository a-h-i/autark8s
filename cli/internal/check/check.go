// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package check runs native and shell checks in parallel and hands over each result as it ends.
package check

import (
	"bytes"
	"cmp"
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
	// adopter is a script of a folder in Options: what it reads is not known, so it waits for all there is.
	adopter bool
}

// Options say which checks run. Folders add the checks of each folder to the embedded ones; Only runs only the named
// checks, and Skip then leaves the named ones out.
type Options struct {
	Folders    []string
	Only, Skip []string
}

// Verdict is how a check ended.
type Verdict string

const (
	Pass Verdict = "PASS"
	Fail Verdict = "FAIL"
	// NotRun is a check that found no fault, but could not read all it should.
	NotRun Verdict = "NOT RUN"
)

// Result is one check's verdict, with what it printed, and for NotRun what it could not read.
type Result struct {
	Name    string
	Verdict Verdict
	Output  string
	Missing []string
}

// Run is a run of checks under way.
type Run struct {
	// Names are the checks that run, sorted.
	Names []string
	// Results gets each check's result as it ends, and is closed after the last one. A check that was interrupted has none.
	Results <-chan Result
}

// runner runs checks and builds, each in one of its places, on the clusters' trees it lays out.
type runner struct {
	env           tool.Env
	github        release.GitHub
	places        chan struct{}
	trees, builds string
}

// Start starts the checks on the tree env's root names, which need not be a project. The caller reads Results until it is closed.
func Start(ctx context.Context, env tool.Env, github release.GitHub, opts Options) (*Run, error) {
	files, err := checks(opts.Folders)
	if err != nil {
		return nil, err
	}
	names, err := chosen(files, opts)
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	// A short name: tofu's providers open sockets in a folder below it, and macOS allows the path of one 103 bytes.
	work, err := os.MkdirTemp("", "autark8s-")
	if err != nil {
		return nil, err
	}
	checkHome, tmp := filepath.Join(work, "home"), filepath.Join(work, "tmp")
	r := &runner{github: github, places: make(chan struct{}, max(4, runtime.GOMAXPROCS(0))), trees: filepath.Join(work, "trees"), builds: filepath.Join(work, "builds")}
	err = layOutHome(checkHome)
	for _, d := range []string{r.trees, r.builds, tmp} {
		err = errors.Join(err, os.Mkdir(d, 0o700))
	}
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(work))
	}
	root := env.Root()
	env = env.With("REPO_ROOT", root).With("CHECK_HOME", checkHome).With("CHECK_TREES", "").With("CHECK_BUILDS", "").With("TMPDIR", tmp).With("AUTARK8S", self)
	if _, err := os.Stat(filepath.Join(root, project.File)); err == nil {
		env = env.With("AUTARK8S_PROJECT", root)
	}
	r.env = env

	waits := map[string]bool{}
	for _, name := range names {
		item := files[name]
		waits[name] = item.adopter || readsTrees(item)
		if strings.HasPrefix(item.origin, "home/") {
			item.origin = filepath.Join(work, item.origin)
			files[name] = item
		}
	}
	var missing []string
	prepared := make(chan struct{})
	results := make(chan Result, len(names))
	var wg sync.WaitGroup
	wg.Go(func() {
		defer close(prepared)
		if slices.Contains(slices.Collect(maps.Values(waits)), true) {
			missing = slices.Concat(r.layOutTrees(ctx), r.layOutBuilds(ctx))
		}
	})
	for _, name := range names {
		wg.Go(func() {
			if waits[name] {
				<-prepared
			}
			result := r.runOne(ctx, name, files[name], waits[name])
			if ctx.Err() != nil {
				return
			}
			if files[name].adopter {
				result.Missing = slices.Concat(missing, result.Missing)
			}
			if result.Verdict == Pass && len(result.Missing) > 0 {
				result.Verdict = NotRun
			}
			if result.Verdict != NotRun {
				result.Missing = nil
			}
			slices.Sort(result.Missing)
			result.Missing = slices.Compact(result.Missing)
			results <- result
		})
	}
	go func() {
		wg.Wait()
		os.RemoveAll(work)
		close(results)
	}()
	return &Run{Names: names, Results: results}, nil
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
			if err := add(strings.TrimSuffix(name, ".sh"), entry{origin: filepath.Join(dir, name), adopter: true}); err != nil {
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

// readsTrees says whether one of our checks calls a function of lib/lib.sh that reads the clusters' trees.
func readsTrees(item entry) bool {
	script, _ := home.FS.ReadFile(strings.TrimPrefix(item.origin, "home/")) // the native check has no script
	return bytes.Contains(script, []byte("cluster_tree")) || bytes.Contains(script, []byte("cluster_build"))
}

// layOutTrees lays out, in trees/<cluster>, the tree Flux builds each cluster on Flux from, and returns why each missing
// one is. A missing tree gets trees/<cluster>.err, which says the same, and trees/<cluster>.unfetched when only its release
// did not arrive.
func (r *runner) layOutTrees(ctx context.Context) []string {
	var missing []string
	unreached := platform.Unreached{}
	for _, cluster := range fluxClusters(r.env.Root()) {
		dir := filepath.Join(r.trees, cluster)
		err := platform.Compose(ctx, r.env, r.github, unreached, cluster, dir)
		if err == nil {
			continue
		}
		err = errors.Join(err, os.RemoveAll(dir))
		why := fmt.Sprintf("%s: its tree cannot be laid out: %v", cluster, err)
		if _, silent := errors.AsType[release.Unreachable](err); silent {
			why = fmt.Sprintf("the platform's release for %s could not be fetched: %v. Check the network, or try again later.", cluster, err)
			_ = os.WriteFile(dir+".unfetched", nil, 0o600) // without it the kustomize check fails, which is safe
		}
		_ = os.WriteFile(dir+".err", []byte(why), 0o600) // without it cluster_tree gives no reason
		missing = append(missing, why)
	}
	return missing
}

// layOutBuilds builds each folder Flux builds for a cluster, writes what kustomize prints to
// builds/<the folder in trees>.yaml, and returns why each folder that does not build doesn't. A build that fails or warns
// is not written: cluster_build repeats it, so that each check reports it as its own.
func (r *runner) layOutBuilds(ctx context.Context) []string {
	var folders []string
	for _, layer := range []string{"", "controllers", "configs", "apps", "etcd-backup"} {
		found, _ := fs.Glob(os.DirFS(r.trees), filepath.Join("*", "kubernetes", "*", layer, "kustomization.yaml")) // fails only on a bad pattern
		for _, file := range found {
			parts := strings.Split(file, "/")
			if parts[0] == parts[2] {
				folders = append(folders, filepath.Dir(file))
			}
		}
	}
	missing := make([]string, len(folders))
	var wg sync.WaitGroup
	for i, folder := range folders {
		wg.Go(func() {
			r.places <- struct{}{}
			defer func() { <-r.places }()
			var out, said bytes.Buffer
			cmd := r.env.Command(ctx, "kustomize", "build", filepath.Join(r.trees, folder))
			cmd.Stdout, cmd.Stderr = &out, &said
			if err := runGroup(cmd); err != nil {
				_, inProject, _ := strings.Cut(folder, "/")
				missing[i] = fmt.Sprintf("%s does not build: %s", inProject, cmp.Or(strings.ReplaceAll(strings.TrimSpace(said.String()), r.trees+"/", ""), err.Error()))
				return
			}
			if said.Len() > 0 {
				return
			}
			file := filepath.Join(r.builds, folder+".yaml")
			if errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, out.Bytes(), 0o600)) != nil {
				os.Remove(file) // half a build must not be read
			}
		})
	}
	wg.Wait()
	return slices.DeleteFunc(missing, func(why string) bool { return why == "" })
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

// runGroup runs cmd in a process group of its own, and ends the group with it: nothing that cmd started, such as the git
// of a stopped tofu, outlives it or the TMPDIR that the run removes.
func runGroup(cmd tool.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = termGrace
	err := cmd.Run()
	if cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return err
}

// runOne runs one check, once it has a place. Missing is then what the functions of lib/lib.sh could not give it.
func (r *runner) runOne(ctx context.Context, name string, item entry, trees bool) Result {
	r.places <- struct{}{}
	defer func() { <-r.places }()
	if item.native != nil {
		if err := item.native(ctx, r.env); err != nil {
			return Result{Name: name, Verdict: Fail, Output: err.Error()}
		}
		return Result{Name: name, Verdict: Pass}
	}
	tmp, err := os.MkdirTemp(r.env.Get("TMPDIR"), "")
	record := filepath.Join(tmp, ".missed")
	if err := errors.Join(err, os.WriteFile(record, nil, 0o600)); err != nil {
		return Result{Name: name, Verdict: Fail, Output: err.Error()}
	}
	env := r.env.With("TMPDIR", tmp).With("CHECK_MISSED", record)
	if trees {
		env = env.With("CHECK_TREES", r.trees).With("CHECK_BUILDS", r.builds)
	}
	script := `source "$CHECK_HOME/lib/lib.sh" && source "$1" && "check_${2//-/_}"`
	cmd := env.Bash(ctx, script, item.origin, name)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = runGroup(cmd)
	var exited *exec.ExitError
	if err != nil && !errors.As(err, &exited) {
		fmt.Fprintf(&out, "the check could not be run to its end: %v\n", err)
	}
	result := Result{Name: name, Verdict: Pass}
	if err != nil {
		result.Verdict, result.Output = Fail, strings.TrimRight(out.String(), "\n")
	}
	said, err := os.ReadFile(record)
	result.Missing = strings.FieldsFunc(strings.ReplaceAll(string(said), r.trees+"/", ""), func(c rune) bool { return c == 0 })
	if err != nil {
		result.Missing = []string{"what it could not read is not known: its record is gone"}
	}
	return result
}
