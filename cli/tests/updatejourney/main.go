// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Command updatejourney takes a project of the oldest supported release, with an adopter's edits, to the latest release and
// then to this source, and compares each arrival with a new project that has the same edits.
package main

import (
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

func main() {
	repo := flag.String("root", "..", "the repository's root")
	seed := flag.Uint64("seed", rand.Uint64N(1_000_000), "picks the adopter's edits; a run prints its own")
	keep := flag.Bool("keep", false, "keep the projects of a run that passes too")
	flag.Parse()
	started := time.Now()
	fmt.Printf("seed %d: run it again with `mise run update-journey --seed %d`\n", *seed, *seed)
	err := journey(*repo, *seed, *keep)
	fmt.Printf("took %s\n", since(started))
	if err != nil {
		fmt.Fprintf(os.Stderr, "update-journey: seed %d: %v\n", *seed, err)
		os.Exit(1)
	}
	fmt.Printf("passed with seed %d\n", *seed)
}

// journey makes the projects, takes the older one through its two updates, and returns what is wrong with it.
func journey(repo string, seed uint64, keep bool) (err error) {
	repo, err = filepath.Abs(repo)
	if err != nil {
		return err
	}
	folder := filepath.Join(repo, "tests/update-journey")
	base, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	m, err := newMachine(filepath.Join(base, "autark8s-update-journey"))
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			fmt.Printf("the projects are in %s\n", m.work)
		}
		m.close(keep || err != nil)
	}()

	if err := m.adopt(); err != nil {
		return err
	}
	downloads := filepath.Join(repo, ".cache/update-journey")
	published, err := os.ReadFile(filepath.Join(downloads, "releases"))
	if err != nil {
		return fmt.Errorf("the older project could not be made: start the journey with `mise run update-journey`: %w", err)
	}
	r, err := newRoute(folder, strings.Fields(string(published)), func(tag string) bool {
		_, err := os.Stat(filepath.Join(repo, "docs/releases", tag+".md"))
		return err == nil
	}, snapshotVersions())
	if err != nil {
		return err
	}
	steps, err := manualSteps(folder, r)
	if err != nil {
		return err
	}
	fmt.Printf("from %s to %s, then to this source as %s\n", r.Oldest, r.Latest, r.Next)

	old, latest, next, err := makeProjects(m, repo, folder, filepath.Join(downloads, "clis"), r)
	if err != nil {
		return err
	}
	edits, err := pick(seed, []string{old.root, latest.root, next.root})
	if err != nil {
		return err
	}
	fmt.Println("the adopter's edits:")
	for _, e := range edits {
		fmt.Printf("  %s\n", e)
	}
	for _, p := range []project{old, latest, next} {
		for _, e := range edits {
			if err := e.apply(p.root); err != nil {
				return err
			}
		}
		if err := m.commit(p.root, "The adopter's own"); err != nil {
			return err
		}
	}

	// The report on the latest release blocks nothing: that version is frozen.
	differences, conflicts, err := arrive(m, folder, old.root, r, r.Latest, latest, edits, between(steps, r.Oldest, r.Latest),
		func() ([]string, error) { return updateToRelease(m, old.root, old.cli, r.Latest) })
	if err != nil {
		return err
	}
	report(r.Latest, differences)
	differences, more, err := arrive(m, folder, old.root, r, r.Next, next, edits, between(steps, r.Latest, r.Next),
		func() ([]string, error) { return updateToNext(m, old.root, next.cli, r) })
	if err != nil {
		return err
	}
	report("this source", differences)
	if len(conflicts)+len(more) == 0 {
		return errors.New("no update met a conflict, so none was resolved: make an edit beside a line that a release changes (edits.go)")
	}
	if err := m.checkHosts(); err != nil {
		return err
	}
	if len(differences) > 0 {
		return fmt.Errorf("an updated project differs from a new one in %d places, listed above: add an update step under %s, or its manual step's script", len(differences), r.Next)
	}
	return nil
}

// manualStep runs a script in the project with the latest release in place of an unreleased pin, as update's own commands run.
func manualStep(m *machine, root, cli, script string, r route) (string, error) {
	pinned, err := pinLatest(root, r)
	if err != nil {
		return "", err
	}
	out, err := m.inProject(root, cli, script)
	return out, errors.Join(err, pinned.restore())
}

// arrive updates the project at root to tag, runs the manual steps, and returns its differences from the new project and the files that
// had a conflict.
func arrive(m *machine, folder, root string, r route, tag string, fresh project, edits []edit, scripts []string, goThere func() ([]string, error)) (differences, conflicts []string, err error) {
	started := time.Now()
	conflicts, err = goThere()
	if err != nil {
		return nil, nil, fmt.Errorf("the update to %s failed: %w", tag, err)
	}
	fmt.Printf("updated to %s in %s; conflicts resolved: %s\n", tag, since(started), orNone(conflicts))
	for _, script := range scripts {
		if out, err := manualStep(m, root, fresh.cli, script, r); err != nil {
			return nil, nil, fmt.Errorf("the manual step %s failed: %w", rel(folder, script), failure(out, err))
		}
		fmt.Printf("ran %s\n", rel(folder, script))
	}
	if err := m.commit(root, "The manual steps to "+tag); err != nil {
		return nil, nil, err
	}
	for _, e := range edits {
		if !e.kept(root) {
			return nil, nil, fmt.Errorf("the update to %s lost an edit of the adopter's: %s", tag, e)
		}
	}
	sops, err := m.run(fresh.root, fresh.cli, "bash", "-c", "mise which sops 2>/dev/null")
	if err != nil {
		return nil, nil, failure(sops, err)
	}
	open := func(root, file string) ([]byte, error) {
		cmd := exec.Command(strings.TrimSpace(sops), "decrypt", file)
		cmd.Dir, cmd.Env = root, m.env
		return cmd.Output()
	}
	updated, made := side{Root: root, Release: tag, Open: open}, side{Root: fresh.root, Release: fresh.release, Open: open}
	for _, s := range []*side{&updated, &made} {
		if s.Digests, err = (unreleased{r}).digestsOf(s.Release); err != nil {
			return nil, nil, err
		}
	}
	differences, err = compare(updated, made)
	return differences, conflicts, err
}

func since(t time.Time) time.Duration { return time.Since(t).Round(time.Second) }

func orNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

func report(where string, differences []string) {
	fmt.Printf("differences from a new project of %s: %d\n", where, len(differences))
	for _, d := range differences {
		fmt.Printf("  %s\n", d)
	}
}

// snapshotVersions are the full versions update has steps for.
func snapshotVersions() []string {
	var out []string
	for tag := range update.Registered() {
		out = append(out, tag)
	}
	return out
}

// project is a project, the folder of the CLI that made it, and the release that CLI is of.
type project struct{ root, cli, release string }

// makeProjects makes a project of the oldest version, one of the latest and one of this source, at the same time.
func makeProjects(m *machine, repo, folder, clis string, r route) (old, latest, next project, err error) {
	next = project{root: filepath.Join(m.work, "new-next"), cli: filepath.Join(m.work, "cli-next"), release: r.Latest}
	old = project{root: filepath.Join(m.work, "updated"), release: r.Oldest}
	latest = project{root: filepath.Join(m.work, "new-latest"), release: r.Latest}
	if err := buildCLI(repo, next.cli, r.Latest); err != nil {
		return old, latest, next, err
	}
	for _, p := range []*project{&old, &latest} {
		p.cli = filepath.Join(clis, p.release)
		if _, err := os.Stat(filepath.Join(p.cli, "autark8s")); err != nil {
			return old, latest, next, fmt.Errorf("the older project could not be made: start the journey with `mise run update-journey`: %w", err)
		}
	}
	made := []project{old, latest, next}
	errs := make([]error, len(made))
	var wait sync.WaitGroup
	for i, p := range made {
		wait.Go(func() {
			started := time.Now()
			script, err := makeScript(folder, p.release)
			if err != nil {
				errs[i] = err
				return
			}
			digest, err := release.Registry{}.Digest(release.PlatformArtifact, p.release, false)
			if err != nil {
				errs[i] = fmt.Errorf("a project of %s could not be made: %w", p.release, err)
				return
			}
			if out, err := m.run(m.work, p.cli, script, p.root, digest); err != nil {
				errs[i] = fmt.Errorf("a project of %s could not be made: %s: %w", p.release, rel(folder, script), failure(out, err))
				return
			}
			fmt.Printf("made %s with %s in %s\n", filepath.Base(p.root), rel(folder, script), since(started))
		})
	}
	wait.Wait()
	return old, latest, next, errors.Join(errs...)
}

// ownEnv is the environment the journey was started in, before adopt changes it.
var ownEnv = os.Environ()

// buildCLI builds this source's CLI into dir, stamped as the release tag.
func buildCLI(repo, dir, tag string) error {
	raw, err := os.ReadFile(filepath.Join(repo, "cli/internal/project/starter/mise/autark8s.toml"))
	if err != nil {
		return err
	}
	var pins struct{ Tools map[string]any }
	if err := toml.Unmarshal(raw, &pins); err != nil {
		return err
	}
	stamps := fmt.Sprintf("-X main.version=%s -X github.com/a-h-i/autark8s/cli/internal/release.CosignVersion=%v", tag, pins.Tools["cosign"])
	cmd := exec.Command("go", "build", "-buildvcs=false", "-ldflags", stamps, "-o", filepath.Join(dir, "autark8s"), "./autark8s")
	cmd.Dir, cmd.Env = filepath.Join(repo, "cli"), ownEnv
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build the CLI: %w", failure(string(out), err))
	}
	return nil
}
