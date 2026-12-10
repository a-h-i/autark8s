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
	Yes bool
	// Version is the running CLI's release as stamped at build, with or without the leading v; a dev build has none and is never the target's.
	Version string
	// Marked says this run was started by another CLI as the target's, so it never starts one.
	Marked bool
	// Handoff runs a command in dir with extra environment variables, passing its exit status on in its error.
	Handoff  Handoff
	Releases Releases
	// Digests reads a mirror's digests; Verify gives the platform's, verified.
	Digests   Digests
	Verify    Verifier
	Snapshots Snapshots
	Run       Runner
	In        io.Reader
	Out       io.Writer
}

// TargetRunEnv is the environment variable that marks a run started as the target's CLI.
const TargetRunEnv = "AUTARK8S_UPDATE_TARGET_RUN"

// Handoff runs a command in dir with env added to the environment, showing its output.
type Handoff func(dir string, env []string, name string, args ...string) error

// Run updates the project: it refuses a project with a pin on a folder, pins on different releases or
// uncommitted changes to tracked files, verifies every version (verify), makes the branch from HEAD, commits
// each version, then offers to install the dependencies and prints the release-notes links. It changes files
// only. When the running CLI is not the target's, it verifies and runs the target's instead (handOff).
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
	if !o.isCLIOf(target) {
		return o.handOff(target.tag)
	}
	steps, err := versionsBetween(current, target, releases, o.Snapshots.versions())
	if err != nil {
		return err
	}
	digests, mirrors, err := o.verify(o.last(steps, target.tag), steps, pins)
	if err != nil {
		return err
	}
	warnUnverified(o.Out, mirrors)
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
		if err := o.apply(v, digests); err != nil {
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
	warnUnverified(o.Out, mirrors)
	return nil
}

// verify checks every version before a file changes: the autark8s-tools archive of the last version, which
// the branch's mise.toml ends on, by its build attestation, the platform's artifact by its signature, and the
// digest each mirror's tag names, whether or not the cluster pins one, against the verified digest. It returns
// the verified digests and the tag pin of each cluster on a mirror.
func (o Options) verify(last string, versions []string, pins *pinSet) (verified, []pin, error) {
	if err := o.Verify.Tools(last); err != nil {
		return nil, nil, fmt.Errorf("%s: autark8s-tools is not verified: %w", last, err)
	}
	digests := verified{}
	for _, v := range versions {
		d, err := o.Verify.Platform(v)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: the platform's artifact is not verified: %w", v, err)
		}
		digests[v] = d
	}
	var mirrors []pin
	for _, p := range pins.mirrors() {
		if p.digest {
			continue
		}
		mirrors = append(mirrors, p)
		for _, v := range versions {
			d, err := o.Digests.Digest(p.artifact, v, p.insecure)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %s: cannot read the mirror's digest: %w", v, p.file, err)
			}
			if d != digests[v] {
				return nil, nil, fmt.Errorf("%s: %s: the mirror %s names %s, not %s, the digest verified on %s", v, p.file, p.artifact, d, digests[v], PlatformArtifact)
			}
		}
	}
	return digests, mirrors, nil
}

// last returns the version the update ends on: the first that must be deployed on its own, or the target.
func (o Options) last(versions []string, target string) string {
	for _, v := range versions {
		if o.Snapshots.For(v).DeployAlone {
			return v
		}
	}
	return target
}

// verified is each version's digest at PlatformArtifact, verified; a mirror's digest is written only when it is the same.
type verified map[string]string

// Digest returns the tag's verified digest, for any artifact.
func (v verified) Digest(_, tag string, _ bool) (string, error) {
	if d, ok := v[tag]; ok {
		return d, nil
	}
	return "", fmt.Errorf("%s was not verified", tag)
}

// warnUnverified names each cluster on a mirror and its artifact: its Flux deploys the release without a check.
func warnUnverified(out io.Writer, mirrors []pin) {
	for _, p := range mirrors {
		fmt.Fprintf(out, "warning: cluster %s takes the platform from %s, a mirror; its Flux deploys each release unverified\n", strings.Split(p.file, "/")[1], p.artifact)
	}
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

// isCLIOf says whether the running CLI is the target's. A release is stamped without the leading v;
// a dev build has no release and is never the target's.
func (o Options) isCLIOf(target version) bool {
	running, err := parseVersion("v" + strings.TrimPrefix(o.Version, "v"))
	return err == nil && running.compare(target) == 0
}

// handOff verifies the target's CLI and runs it as `autark8s update` from the project, with --to the target, --yes
// when given and TargetRunEnv set, and returns its result. A CLI that fails the check is not run. A run already
// marked as the target's fails instead, naming both versions.
func (o Options) handOff(target string) error {
	running := o.Version
	if running == "" {
		running = "a dev build"
	}
	if o.Marked {
		return fmt.Errorf("started as the CLI of %s, but this is %s; a run does not start another", target, running)
	}
	args := []string{"update", "--to", target}
	if o.Yes {
		args = append(args, "--yes")
	}
	ran := false
	err := o.Verify.CLI(target, func(cli string) error {
		ran = true
		fmt.Fprintf(o.Out, "running the CLI of %s, verified (this is %s)\n", target, running)
		return o.Handoff(o.Root, []string{TargetRunEnv + "=1"}, cli, args...)
	})
	if err != nil && !ran {
		return fmt.Errorf("%s: the CLI is not verified, so it does not run: %w", target, err)
	}
	return err
}

// apply runs the version's snapshot with the verified digests and commits what it changed.
func (o Options) apply(v string, digests Digests) error {
	env := Env{Root: o.Root, Version: v, Digests: digests, Run: o.Run, Out: o.Out}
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
