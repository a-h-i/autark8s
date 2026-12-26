// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Command updatejourney takes a project of the oldest supported release, with an adopter's edits, to this source: by way of the
// latest release, and in one update. It compares each arrival with a new project that has the same edits.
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

// journey makes the projects, takes the older one to this source on both ways, and returns what is wrong with it.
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
	fmt.Printf("from %s to this source as %s: by way of %s, and in one update\n", r.Oldest, r.Next, r.Latest)

	old, latest, next, err := makeProjects(m, repo, folder, filepath.Join(downloads, "clis"), r)
	if err != nil {
		return errors.Join(err, m.checkHosts())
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

	direct := filepath.Join(m.work, "updated-at-once")
	if err := os.CopyFS(direct, os.DirFS(old.root)); err != nil {
		return err
	}
	toNext := func(root string) func() ([]string, error) {
		return func() ([]string, error) { return updateToNext(m, root, next.cli, r) }
	}
	ways := []*way{
		{name: "by way of " + r.Latest, root: old.root, legs: []leg{
			{r.Latest, latest, between(steps, r.Oldest, r.Latest), func() ([]string, error) { return updateToRelease(m, old.root, old.cli, r.Latest) }},
			{r.Next, next, between(steps, r.Latest, r.Next), toNext(old.root)},
		}},
		{name: "in one update", root: direct, legs: []leg{
			{r.Next, next, between(steps, r.Oldest, r.Next), toNext(direct)},
		}},
	}
	var wait sync.WaitGroup
	for _, w := range ways {
		wait.Go(func() { w.err = w.travel(m, folder, r, edits) })
	}
	wait.Wait()
	var wrong []error
	for _, w := range ways {
		// The report on the latest release blocks nothing: that version is frozen.
		for i, differences := range w.differences {
			report(w.legs[i].tag+", "+w.name, differences)
		}
		if w.err != nil {
			wrong = append(wrong, fmt.Errorf("%s: %w", w.name, w.err))
		}
	}
	return errors.Join(append(wrong, m.checkHosts())...)
}

// leg is one update of a way: to the version tag, then through its manual steps, to compare with the new project fresh.
type leg struct {
	tag     string
	fresh   project
	scripts []string
	goThere func() ([]string, error)
}

// way is how the project at root gets to this source, and what was found on it.
type way struct {
	name, root string
	legs       []leg
	// differences are those at the end of each leg that was finished.
	differences [][]string
	err         error
}

// travel goes through the legs, and fails when none met a conflict or the last arrival differs from a new project.
func (w *way) travel(m *machine, folder string, r route, edits []edit) error {
	met := 0
	for _, l := range w.legs {
		differences, conflicts, err := w.arrive(m, folder, r, l, edits)
		if err != nil {
			return err
		}
		w.differences = append(w.differences, differences)
		met += len(conflicts)
	}
	if met == 0 {
		return errors.New("no update met a conflict, so none was resolved: make an edit beside a line that a release changes (edits.go)")
	}
	if last := w.differences[len(w.differences)-1]; len(last) > 0 {
		return fmt.Errorf("an updated project differs from a new one in %d places, listed above: add an update step under %s, or its manual step's script", len(last), r.Next)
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

// arrive updates the project through the leg, and returns its differences from the new project and the files that had a conflict.
func (w *way) arrive(m *machine, folder string, r route, l leg, edits []edit) (differences, conflicts []string, err error) {
	root, tag, fresh := w.root, l.tag, l.fresh
	started := time.Now()
	conflicts, err = l.goThere()
	if err != nil {
		return nil, nil, fmt.Errorf("the update to %s failed: %w", tag, err)
	}
	fmt.Printf("%s: updated to %s in %s; conflicts resolved: %s\n", w.name, tag, since(started), orNone(conflicts))
	for _, script := range l.scripts {
		if out, err := manualStep(m, root, fresh.cli, script, r); err != nil {
			return nil, nil, fmt.Errorf("the manual step %s failed: %w", rel(folder, script), failure(out, err))
		}
		fmt.Printf("%s: ran %s\n", w.name, rel(folder, script))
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
	fmt.Printf("differences from a new project at %s: %d\n", where, len(differences))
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

// project is a project, the folder of the CLI that made it, the release that CLI is of, and the version whose make script creates it.
type project struct{ root, cli, release, make string }

// makeProjects makes a project of the oldest version, one of the latest and one of this source, at the same time.
func makeProjects(m *machine, repo, folder, clis string, r route) (old, latest, next project, err error) {
	next = project{root: filepath.Join(m.work, "new-next"), cli: filepath.Join(m.work, "cli-next"), release: r.Latest, make: r.Next}
	old = project{root: filepath.Join(m.work, "updated"), release: r.Oldest, make: r.Oldest}
	latest = project{root: filepath.Join(m.work, "new-latest"), release: r.Latest, make: r.Latest}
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
			script, err := makeScript(folder, p.make)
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
