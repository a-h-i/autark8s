// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// update.go takes a project to a version as an adopter does.

package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

// maxStops is how often an update may stop before the journey gives up on it.
const maxStops = 20

// settle calls start, then goOn as often as the update stops on conflicts, resolving them, and returns the files that had one and the final output.
func settle(m *machine, root string, start, goOn func() (string, error)) ([]string, string, error) {
	var settled []string
	out, err := start()
	for range maxStops {
		if err == nil {
			return settled, out, nil
		}
		names, listErr := m.run(root, "", "git", "grep", "-lE", "^<<<<<<< ")
		if listErr != nil {
			return settled, out, failure(out, err)
		}
		for name := range strings.Lines(names) {
			name = strings.TrimSpace(name)
			raw, err := os.ReadFile(filepath.Join(root, name))
			if err != nil {
				return settled, out, err
			}
			text, err := resolve(string(raw))
			if err != nil {
				return settled, out, fmt.Errorf("%s: %w", name, err)
			}
			if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
				return settled, out, err
			}
			settled = append(settled, name)
		}
		out, err = goOn()
	}
	return settled, out, failure(out, fmt.Errorf("the update still stops after %d times", maxStops))
}

// updateToRelease runs the released CLI's update to the published version tag.
func updateToRelease(m *machine, root, cli, tag string) ([]string, string, error) {
	return settle(m, root,
		func() (string, error) { return m.inProject(root, cli, "autark8s", "update", "--to", tag) },
		func() (string, error) { return m.inProject(root, cli, "autark8s", "update", "--continue") })
}

// digestOf is a digest no release has, for the artifact of a version in progress.
func digestOf(artifact, tag string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(artifact+"@"+tag)))
}

// unreleased answers for the versions in progress as if they were released, each with digests of its own.
type unreleased struct{ route }

func (u unreleased) List() ([]release.Release, error) {
	var out []release.Release
	for _, tag := range slices.Concat(u.Published, u.Unreleased) {
		if compareTags(tag, u.Latest) <= 0 || slices.Contains(u.Unreleased, tag) {
			out = append(out, release.Release{Tag: tag})
		}
	}
	return out, nil
}

func (u unreleased) Digest(artifact, tag string, insecure bool) (string, error) {
	if slices.Contains(u.Unreleased, tag) {
		return digestOf(artifact, tag), nil
	}
	return release.Registry{}.Digest(artifact, tag, insecure)
}

// digestsOf are the version's digests.
func (u unreleased) digestsOf(tag string) (d digests, err error) {
	if d.Platform, err = u.Digest(release.PlatformArtifact, tag, false); err != nil {
		return d, err
	}
	d.Modules, err = u.Digest(release.ModuleArtifact, tag, false)
	return d, err
}

func (u unreleased) Artifact(artifact, version string) (string, error) {
	return u.Digest(artifact, version, false)
}

func (u unreleased) CLI(version string, _ func(string) error) error {
	return fmt.Errorf("update asks for the CLI of %s, and it is that CLI", version)
}

func (u unreleased) Tools(string) error { return nil }

// nextOptions are those of this source's update to the version in progress; what it says goes to out.
func nextOptions(m *machine, root, cli string, r route, out *bytes.Buffer) update.Options {
	return update.Options{
		Root: root, To: r.Next, Build: buildinfo.Parse(r.Next), Out: out,
		Releases: unreleased{r}, Digests: unreleased{r}, Verify: unreleased{r}, Snapshots: update.Registered(),
		Confirm: func(string) (bool, error) { return false, nil },
		Handoff: func(string, []string, string, ...string) error {
			return errors.New("update hands off to another CLI, and it is the version in progress")
		},
		Run: func(dir, name string, args ...string) error {
			pinned, err := pinLatest(dir, r)
			if err != nil {
				return err
			}
			said, err := m.run(dir, cli, name, args...)
			out.WriteString(said)
			return errors.Join(err, pinned.restore())
		},
	}
}

// updateToNext runs this source's update to the version in progress.
func updateToNext(m *machine, root, cli string, r route) ([]string, string, error) {
	var out bytes.Buffer
	opts := nextOptions(m, root, cli, r, &out)
	call := func(do func(update.Options) error) func() (string, error) {
		return func() (string, error) {
			out.Reset()
			err := do(opts)
			return out.String(), err
		}
	}
	return settle(m, root, call(update.Run), call(update.Continue))
}

// abortUpdateToNext gives up this source's update.
func abortUpdateToNext(m *machine, root, cli string, r route) (string, error) {
	var out bytes.Buffer
	err := update.Abort(nextOptions(m, root, cli, r, &out))
	return out.String(), err
}

// pin is a project's mise.toml with the latest release in place of an unreleased one.
type pin struct {
	path     string
	was, now []byte
	// latest and unreleased are the lines that pin them; unreleased is empty when the file had no such pin.
	latest, unreleased []byte
}

// restore puts the unreleased pin back and keeps any other change made meanwhile. It refuses when the pin itself changed.
func (p pin) restore() error {
	if len(p.unreleased) == 0 {
		return nil
	}
	got, err := os.ReadFile(p.path)
	if err != nil {
		return err
	}
	if bytes.Equal(got, p.now) {
		return os.WriteFile(p.path, p.was, 0o644)
	}
	if bytes.Count(p.now, p.latest) != 1 || bytes.Count(got, p.latest) != 1 {
		return fmt.Errorf("%s had %q in place of an unreleased version, and a command left that line out or added another: the journey cannot put the version back", filepath.Base(p.path), p.latest)
	}
	return os.WriteFile(p.path, bytes.Replace(got, p.latest, p.unreleased, 1), 0o644)
}

// pinLatest puts the latest release in place of an unreleased one in mise.toml, since mise locks only what it can download.
func pinLatest(root string, r route) (pin, error) {
	path := filepath.Join(root, "mise.toml")
	was, err := os.ReadFile(path)
	if err != nil {
		return pin{}, err
	}
	var names []string
	for _, tag := range r.Unreleased {
		names = append(names, regexp.QuoteMeta(tag))
	}
	unreleased := regexp.MustCompile(`(?m)^version = "(` + strings.Join(names, "|") + `)"`)
	latest := []byte(`version = "` + r.Latest + `"`)
	now := unreleased.ReplaceAll(was, latest)
	return pin{path, was, now, latest, unreleased.Find(was)}, os.WriteFile(path, now, 0o644)
}
