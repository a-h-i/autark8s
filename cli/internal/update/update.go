// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// update.go holds Run, the whole update, from reading the pins to printing the release notes.

package update

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Options is what Run works with.
type Options struct {
	// Root is the project's folder.
	Root string
	// To is the release to reach; empty is the newest full release.
	To string
	// Yes installs the dependencies without asking.
	Yes       bool
	Releases  Releases
	Digests   Digests
	Snapshots Snapshots
	Run       Runner
	In        io.Reader
	Out       io.Writer
}

// Run updates the project: it refuses a project with a pin on a folder, pins on different releases or
// uncommitted changes to tracked files, makes the branch from HEAD, commits each version, then offers to
// install the dependencies and prints the release-notes links. It changes files only.
func Run(o Options) error {
	pins, err := readPins(o.Root)
	if err != nil {
		return err
	}
	if folders := pins.folders(); len(folders) > 0 {
		lines := make([]string, len(folders))
		for i, p := range folders {
			lines[i] = "  " + p.String()
		}
		return fmt.Errorf("the project pins a folder of the platform, not a release; it follows that checkout and cannot be updated:\n%s", strings.Join(lines, "\n"))
	}
	pinned, err := pins.release()
	if err != nil {
		return err
	}
	current, err := parseVersion(pinned)
	if err != nil {
		return fmt.Errorf("the project's pin: %w", err)
	}
	if changes, err := trackedChanges(o.Root); err != nil {
		return err
	} else if len(changes) > 0 {
		return fmt.Errorf("commit or stash the uncommitted changes first:\n  %s", strings.Join(changes, "\n  "))
	}
	releases, err := o.Releases.List()
	if err != nil {
		return err
	}
	target, err := chooseTarget(o.To, current, releases)
	if err != nil {
		return err
	}
	if target.tag == current.tag {
		fmt.Fprintf(o.Out, "already on %s\n", current.tag)
		return nil
	}
	steps, err := versionsBetween(current, target, releases, o.Snapshots.versions())
	if err != nil {
		return err
	}
	branch, err := freeBranch(o.Root)
	if err != nil {
		return err
	}
	if _, err := git(o.Root, "checkout", "-b", branch); err != nil {
		return err
	}
	fmt.Fprintf(o.Out, "updating %s to %s on branch %s\n", current.tag, target.tag, branch)
	var taken []string
	for _, v := range steps {
		if err := o.apply(v); err != nil {
			return fmt.Errorf("%s: %w", v, err)
		}
		fmt.Fprintf(o.Out, "committed %s\n", v)
		taken = append(taken, v)
		// A DeployAlone version ends the update short of the target; the install prompt and the notes still follow.
		if v != target.tag && o.Snapshots.For(v).DeployAlone {
			fmt.Fprintf(o.Out, "%s must be deployed on its own, so the update ends here, short of %s: merge %s, deploy %s by its release notes, then run update again for the rest\n", v, target.tag, branch, v)
			break
		}
	}
	if err := o.install(); err != nil {
		return err
	}
	fmt.Fprintln(o.Out, "release notes:")
	for _, v := range taken {
		fmt.Fprintf(o.Out, "  %s: https://github.com/%s/releases/tag/%s\n", v, Repository, v)
	}
	return nil
}

// chooseTarget returns the release to reach: --to when it is listed and not older than the pin, else the
// newest full release, which is the pin itself when the pin is newer.
func chooseTarget(to string, current version, releases []Release) (version, error) {
	if to == "" {
		newest, ok := newestFull(releases)
		if !ok {
			return version{}, errors.New("GitHub lists no full release of autark8s")
		}
		if newest.compare(current) < 0 {
			return current, nil
		}
		return newest, nil
	}
	target, err := parseVersion(to)
	if err != nil {
		return version{}, fmt.Errorf("--to: %w", err)
	}
	if !listed(releases, to) {
		return version{}, fmt.Errorf("--to: GitHub lists no release %s", to)
	}
	if target.compare(current) < 0 {
		return version{}, fmt.Errorf("--to: %s is older than the pinned %s; update only moves forward", to, current.tag)
	}
	return target, nil
}

// apply runs the version's snapshot and commits what it changed.
func (o Options) apply(v string) error {
	env := Env{Root: o.Root, Version: v, Digests: o.Digests, Run: o.Run}
	var changed []string
	for _, step := range o.Snapshots.For(v).Steps {
		files, err := step.Apply(env)
		changed = append(changed, files...)
		if err != nil {
			return err
		}
	}
	return commit(o.Root, "chore(deps): update autark8s to "+v, changed)
}

// install asks to run the commands that install what the new pins name, or prints them.
func (o Options) install() error {
	commands := [][]string{{"mise", "install"}, {"mise", "run", "ansible-deps"}}
	if !o.Yes {
		fmt.Fprint(o.Out, "install the new versions now, with `mise install` and `mise run ansible-deps`? [y/N] ")
		answer, _ := bufio.NewReader(o.In).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(o.Out, "\nnot installed; run them yourself:")
			for _, c := range commands {
				fmt.Fprintf(o.Out, "  %s\n", strings.Join(c, " "))
			}
			return nil
		}
	}
	for _, c := range commands {
		if err := o.Run(o.Root, c[0], c[1:]...); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(c, " "), err)
		}
	}
	return nil
}
