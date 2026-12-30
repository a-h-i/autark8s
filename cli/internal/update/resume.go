// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// resume.go holds what happens to an update that stopped: the stop's message, --continue and --abort.

package update

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

// stop saves the state of an update that stopped at version v, with the files its steps changed uncommitted, and
// prints what the operator must do.
func (o Options) stop(st *state, v string, stopped []Unsettled) error {
	st.Pending.Stopped, st.Pending.Named, st.Pending.Rechecked = true, nil, nil
	st.Pending.name(stopped)
	if err := st.save(o.Root); err != nil {
		return err
	}
	committed := "none"
	if len(st.Taken) > 0 {
		committed = strings.Join(st.Taken, ", ")
	}
	fmt.Fprintf(o.Out, "stopped at %s on branch %s; committed: %s\n", v, st.Branch, committed)
	fmt.Fprintln(o.Out, "fix these files, then go on or give up:")
	printUnsettled(o.Out, stopped)
	o.printCommands(st)
	return ErrStopped
}

// printUnsettled prints each file a step could not settle with why, and the runbook when one is a conflict.
func printUnsettled(out io.Writer, stopped []Unsettled) {
	for _, u := range stopped {
		fmt.Fprintf(out, "  %s: %s\n", u.File, u.reason())
	}
	for _, u := range stopped {
		if u.Kind == Conflict {
			fmt.Fprintln(out, "how to settle a conflict: "+runbookURL)
			return
		}
	}
}

// runbookURL is the procedure that says how to settle a stop.
var runbookURL = release.DocsURL("") + "/runbooks/update-a-project/"

// printCommands prints the commands that go on and give up, naming the CLI that started the update.
func (o Options) printCommands(st *state) {
	cli := "autark8s"
	if v, err := parseVersion(st.StartedBy); err == nil {
		cli = "mise exec autark8s@" + v.tag + " -- autark8s"
	}
	fmt.Fprintf(o.Out, "go on:   %s update --continue\ngive up: %s update --abort\n", cli, cli)
}

// refuseStopped is the answer to an update started while another is stopped.
func (o Options) refuseStopped(st *state) error {
	version := st.pending().Version
	if version == "" && len(st.Todo) > 0 {
		version = st.Todo[0]
	}
	fmt.Fprintf(o.Out, "an update is stopped at %s on branch %s; go on or give up before starting another:\n", version, st.Branch)
	o.printCommands(st)
	return ErrStopped
}

// errNoUpdate is the answer to --continue and --abort when no update is stopped.
var errNoUpdate = errors.New("no update is stopped")

// inTargetsCLI runs do on the stopped update's state in the target's CLI: when the running one is not it,
// it hands args to the target's instead, without reading the state.
func (o Options) inTargetsCLI(tag string, args []string, do func(*state) error) error {
	target, err := parseVersion(tag)
	if err != nil {
		return fmt.Errorf("the stopped update's target: %w", err)
	}
	if !o.isCLIOf(target) {
		return o.handOff(tag, args)
	}
	st, err := loadState(o.Root)
	if errors.Is(err, errNoUpdate) {
		if err := removeState(o.Root); err != nil {
			return err
		}
		return errNoUpdate
	} else if err != nil {
		return err
	}
	if err := ownWrittenLocks(o.Root, st.Pending); err != nil {
		return err
	}
	return do(st)
}

// stoppedTarget returns the target of the update in progress, or an error when there is none.
func (o Options) stoppedTarget() (string, error) {
	tag, err := readTarget(o.Root)
	if err == nil && tag == "" {
		err = errNoUpdate
	}
	return tag, err
}

// Continue commits the stopped version once the files its stop named are fixed, and goes on; the target's CLI does it.
func Continue(o Options) error {
	tag, err := o.stoppedTarget()
	if err != nil {
		return err
	}
	return o.inTargetsCLI(tag, o.targetArgs("--continue"), o.continueState)
}

func (o Options) continueState(st *state) error {
	if head, err := git(o.Root, "rev-parse", "--abbrev-ref", "HEAD"); err != nil {
		return err
	} else if head != st.Branch {
		return fmt.Errorf("HEAD is %s, not the update's branch %s; check it out first", head, st.Branch)
	}
	if head, err := git(o.Root, "rev-parse", "HEAD"); err != nil {
		return err
	} else if head != st.Head {
		return fmt.Errorf("HEAD is %s, not %s, where the update stopped; undo the commits made since with `git reset --soft %s`", head, st.Head, st.Head)
	}
	pins, err := readPins(o.Root)
	if err != nil {
		return err
	}
	if err := pins.refuseFolders(); err != nil {
		return err
	}
	p := st.pending()
	if bad := unfixed(o.Root, p.Named); len(bad) > 0 {
		lines := make([]string, len(bad))
		for i, u := range bad {
			lines[i] = fmt.Sprintf("  %s: %s", u.File, u.Why)
		}
		return fmt.Errorf("fix these files first:\n%s", strings.Join(lines, "\n"))
	}
	if !p.Stopped {
		if err := refuseUnstaged(o.Root, p.Changed); err != nil {
			return err
		}
	} else {
		written, err := restoreRequirements(o.env(st, p.Version))
		st.Pending.Changed = unionOf(st.Pending.Changed, written)
		if err != nil {
			return o.failed(st, p.Version, err, nil)
		}
		if stopped, err := o.continueSteps(st, p.Version); err != nil {
			return o.failed(st, p.Version, err, stopped)
		} else if len(stopped) > 0 {
			return o.stop(st, p.Version, stopped)
		}
		if err := commitAll(o.Root, commitMessage(p.Version), st.Pending.Changed); err != nil {
			return o.failed(st, p.Version, err, nil)
		}
		end := o.committed(st, p.Version)
		if end {
			st.Todo = nil
		}
		if err := st.save(o.Root); err != nil {
			return err
		}
	}
	return o.proceed(st)
}

// refuseUnstaged refuses unstaged changes to tracked files that no step of the version reported.
func refuseUnstaged(root string, changed []string) error {
	unstaged, err := gitFiles(root, "diff", "--name-only", "--relative")
	if err != nil {
		return err
	}
	others := slices.DeleteFunc(unstaged, func(f string) bool { return slices.Contains(changed, f) })
	if len(others) == 0 {
		return nil
	}
	return fmt.Errorf("these tracked files have unstaged changes that no step of the update reported as its own; in %s, stage each with `git add <file>` to commit it with the update, or set it aside with `git stash push -- <file>`, then run --continue again:\n  %s", root, strings.Join(others, "\n  "))
}

// continueSteps runs the steps of the stopped version that wait for the person's answer, and raises the versions once every file is settled.
// It returns the files still not settled.
func (o Options) continueSteps(st *state, v string) (stopped []Unsettled, err error) {
	hadCRLF, err := filesWithCRLF(o.Root)
	if err != nil {
		return nil, err
	}
	defer func() { o.sayLF(hadCRLF, st.Pending.Changed) }()
	for _, step := range o.Snapshots.For(v).Steps {
		c, ok := step.(Continuer)
		if !ok {
			continue
		}
		if err := nextStep(); err != nil {
			return stopped, err
		}
		written, err := c.Continue(o.env(st, v))
		st.Pending.Changed = unionOf(st.Pending.Changed, written)
		var stop *Stop
		if errors.As(err, &stop) {
			stopped = append(stopped, stop.Files...)
		} else if err != nil {
			return stopped, err
		}
	}
	if len(stopped) > 0 || !o.raises(st, v) {
		return stopped, nil
	}
	if err := nextStep(); err != nil {
		return nil, err
	}
	_, err = raiseVersions{st}.Apply(o.env(st, v))
	return nil, err
}

// Abort checks out where the update started, removes the files its steps added and the branch; the target's CLI does it.
func Abort(o Options) error {
	tag, err := o.stoppedTarget()
	if err != nil {
		return err
	}
	return o.inTargetsCLI(tag, o.targetArgs("--abort"), o.abortState)
}

func (o Options) abortState(st *state) error {
	differing, err := gitFiles(o.Root, "diff", "--name-only", "HEAD")
	if err != nil {
		return err
	}
	p := st.pending()
	var others []string
	for _, f := range differing {
		if !slices.Contains(p.Changed, f) && !slices.Contains(p.Named, f) && !slices.Contains(p.Rechecked, f) {
			others = append(others, "  "+f)
		}
	}
	if len(others) > 0 {
		return fmt.Errorf("these tracked files differ from HEAD and no step of the stopped version changed them, so --abort would discard your changes; commit, stash or undo them first:\n%s", strings.Join(others, "\n"))
	}
	var created []string
	untracked, err := projectFiles(o.Root, p.Changed, false)
	if err != nil {
		return err
	}
	for _, f := range untracked {
		if !slices.Contains(p.UntrackedBefore, f) {
			created = append(created, f)
		}
	}
	args := []string{"checkout", "--force", st.Start}
	if st.Detached {
		args = []string{"checkout", "--force", "--detach", st.Start}
	}
	if err := gitChange(o.Root, args...); err != nil {
		return err
	}
	for _, f := range created {
		if err := os.Remove(filepath.Join(o.Root, filepath.FromSlash(f))); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	_, err = git(o.Root, "show-ref", "--verify", "--quiet", "refs/heads/"+st.Branch)
	var exit *exec.ExitError
	if err == nil {
		err = gitChange(o.Root, "branch", "-D", st.Branch)
	} else if errors.As(err, &exit) && exit.ExitCode() == 1 {
		err = nil // The branch is gone already.
	}
	if err != nil {
		return err
	}
	if err := removeState(o.Root); err != nil {
		return err
	}
	fmt.Fprintf(o.Out, "update aborted: back on %s, branch %s deleted\n", st.Start, st.Branch)
	return nil
}
