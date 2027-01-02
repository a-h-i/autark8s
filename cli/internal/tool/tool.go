// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package tool runs the tools a project pins, such as sops and tofu, in the project's folder and from its PATH.
package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

var running struct {
	sync.Mutex
	names []string
}

// Running says whether a tool is being waited for, and names the last one started.
func Running() (name string, ok bool) {
	running.Lock()
	defer running.Unlock()
	if len(running.names) == 0 {
		return "", false
	}
	return running.names[len(running.names)-1], true
}

// process is the context of the whole process, which a signal cancels.
var process = context.Background()

// StopWith makes ctx the context of the whole process; it is called before the first tool runs.
func StopWith(ctx context.Context) { process = ctx }

// Interrupted is the error of the process's context: not nil once a signal came.
func Interrupted() error { return process.Err() }

// Uncancelled is text without the words of a cancelled context, which say nothing to the operator.
func Uncancelled(text string) string {
	canceled := context.Canceled.Error()
	return strings.ReplaceAll(strings.ReplaceAll(text, ": "+canceled, ""), canceled, "interrupted")
}

// AwaitCancel gives ctx a moment to be cancelled: the Ctrl-C that ended a tool can reach this process a little later.
func AwaitCancel(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(50 * time.Millisecond):
	}
}

// Watch is told of each command as it starts, and ended how it ended: state is nil for one that could not start.
type Watch func(name string, args []string) (ended func(state *os.ProcessState, err error))

// run runs cmd with run, and tells w of it.
func (w Watch) run(cmd *exec.Cmd, run func() error) error {
	if w == nil {
		return run()
	}
	ended := w(filepath.Base(cmd.Args[0]), cmd.Args[1:])
	err := run()
	ended(cmd.ProcessState, err)
	return err
}

// Cmd is a tool's command: Running sees it run, and once it has failed, its context tells whether it was interrupted.
type Cmd struct {
	*exec.Cmd
	// Name is what a person is told is waited for: never an argument that may hold a secret. Empty says nothing.
	Name  string
	ctx   context.Context
	watch Watch
}

// Command builds a workstation command with exec.CommandContext's lookup and cancellation.
func Command(ctx context.Context, name string, args ...string) Cmd {
	return Cmd{exec.CommandContext(ctx, name, args...), filepath.Base(name), ctx, nil}
}

// Attached is a tool that has the terminal's signals and ends by itself; after a signal it does not start.
func Attached(name string, args ...string) Cmd {
	cmd := Command(process, name, args...)
	cmd.Cancel = func() error { return os.ErrProcessDone }
	return cmd
}

func (c Cmd) wait(run func() error) error {
	running.Lock()
	running.names = append(running.names, c.Name)
	running.Unlock()
	defer func() {
		running.Lock()
		defer running.Unlock()
		i := slices.Index(running.names, c.Name)
		running.names = slices.Delete(running.names, i, i+1)
	}()
	err := c.watch.run(c.Cmd, run)
	// exec.Cmd gives the context's error also for a tool that got its signal and still succeeded.
	if err == c.ctx.Err() && c.ProcessState != nil && c.ProcessState.Success() {
		return nil
	}
	if err != nil {
		AwaitCancel(c.ctx)
	}
	return err
}

// Run is exec.Cmd's.
func (c Cmd) Run() error { return c.wait(c.Cmd.Run) }

// Output is exec.Cmd's.
func (c Cmd) Output() (out []byte, err error) {
	err = c.wait(func() error { out, err = c.Cmd.Output(); return err })
	return out, err
}

// CombinedOutput is exec.Cmd's.
func (c Cmd) CombinedOutput() (out []byte, err error) {
	err = c.wait(func() error { out, err = c.Cmd.CombinedOutput(); return err })
	return out, err
}

// Env is a project's root and the environment its tools run in. Reading it costs a run of mise: read it once per command.
type Env struct {
	root, dir string
	vars      []string
	only      *[]string
	watch     Watch
}

// For returns the environment of the project at root: this process's, with PATH and PYTHONWARNINGS from the project's mise.toml when it has one and mise is on PATH.
func For(root string) (Env, error) { return Watched(root, nil) }

// Watched is For whose every command, the one that reads the environment included, watch is told of.
func Watched(root string, watch Watch) (Env, error) {
	e := Env{root: root, dir: root, vars: os.Environ(), watch: watch}
	if !isFile(filepath.Join(root, "mise.toml")) {
		return e, nil
	}
	mise, err := exec.LookPath("mise")
	if errors.Is(err, exec.ErrNotFound) {
		return e, nil
	}
	if err != nil {
		return Env{}, err
	}
	var stdout, stderr bytes.Buffer
	cmd := Attached(mise, "-C", root, "env", "--json")
	cmd.watch = watch
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	var vars map[string]string
	if err == nil {
		err = json.Unmarshal(stdout.Bytes(), &vars)
	}
	if err == nil && vars["PATH"] == "" {
		err = errors.New("it gave no PATH")
	}
	if err != nil {
		if said := strings.TrimSpace(stderr.String()); said != "" {
			return Env{}, fmt.Errorf("mise env in %s: %w", root, &Quoted{err.Error() + "\n" + said, err})
		}
		return Env{}, fmt.Errorf("mise env in %s: %w", root, err)
	}
	if warnings, ok := vars["PYTHONWARNINGS"]; ok {
		e = e.With("PYTHONWARNINGS", warnings)
	}
	return e.With("PATH", vars["PATH"]), nil
}

// Plain returns this process's environment for the project at root, with PATH as it is: the workstation's own tools.
func Plain(root string) Env {
	return Env{root: root, dir: root, vars: os.Environ()}
}

// Root is the project's root.
func (e Env) Root() string { return e.root }

// In returns a copy of e whose tools run in dir.
func (e Env) In(dir string) Env {
	e.dir = dir
	return e
}

// Over is e on the tree at root, with e's tools: the files a command reads and the folder it runs in are root's.
func (e Env) Over(root string) Env {
	e.root, e.dir = root, root
	return e
}

// Vars are the variables as KEY=value, each key once.
func (e Env) Vars() []string { return slices.Clone(e.vars) }

// With returns a copy of e with key set to value.
func (e Env) With(key, value string) Env {
	vars := slices.DeleteFunc(slices.Clone(e.vars), func(v string) bool { return strings.HasPrefix(v, key+"=") })
	e.vars = append(vars, key+"="+value)
	return e
}

// OnlyVars returns a copy of e whose tools see only vars, as KEY=value; a tool is still found on e's PATH.
func (e Env) OnlyVars(vars []string) Env {
	e.only = &vars
	return e
}

// Get returns the value of key, or "" when it is unset.
func (e Env) Get(key string) string {
	for _, kv := range e.vars {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}
	return ""
}

// Path finds name on the environment's PATH; name itself when it is not there, which running it then reports.
func (e Env) Path(name string) string {
	for _, dir := range filepath.SplitList(e.Get("PATH")) {
		if path := filepath.Join(dir, name); isExecutable(path) {
			return path
		}
	}
	return name
}

// Command is name with args, to run in the environment. Cancelling ctx leaves this command's tool to end by itself: Ctrl-C reaches it
// from the terminal, and a second interrupt would make tofu quit without saving its state. A deadline on ctx kills the tool.
func (e Env) Command(ctx context.Context, name string, args ...string) Cmd {
	cmd := Cmd{exec.CommandContext(ctx, e.Path(name), args...), name, ctx, e.watch}
	cmd.Dir, cmd.Env = e.dir, e.Vars()
	if e.only != nil {
		cmd.Env = append([]string{}, *e.only...)
	}
	cmd.Cancel = func() error {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return cmd.Process.Kill()
		}
		return os.ErrProcessDone
	}
	if _, limited := ctx.Deadline(); limited {
		cmd.WaitDelay = time.Second
	}
	return cmd
}

// Run runs a command that another package made, as it is; only what watches the environment is told of it.
func (e Env) Run(cmd *exec.Cmd) error { return e.watch.run(cmd, cmd.Run) }

// Output runs name with stdin and returns what it printed; an error holds what the tool wrote to stderr. Cancelling ctx stops the tool with SIGTERM.
func (e Env) Output(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
	return output(ctx, e.OutputCommand(ctx, name, args...), stdin)
}

// OutputCommand builds the command for Output, with SIGTERM on cancellation and a kill on deadline.
func (e Env) OutputCommand(ctx context.Context, name string, args ...string) Cmd {
	cmd := e.Command(ctx, name, args...)
	kill := cmd.Cancel
	cmd.Cancel = func() error {
		if errors.Is(ctx.Err(), context.Canceled) {
			return cmd.Process.Signal(syscall.SIGTERM)
		}
		return kill()
	}
	return cmd
}

// fetchGrace is how long a tool of Fetch has to stop after SIGTERM before it is killed.
var fetchGrace = 5 * time.Second

// Fetch is Output for a tool that only downloads, which can be killed without harm: one that ignores the SIGTERM is.
func (e Env) Fetch(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := e.Command(ctx, name, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = fetchGrace
	return output(ctx, cmd, nil)
}

func output(ctx context.Context, cmd Cmd, stdin []byte) ([]byte, error) {
	name := cmd.Name
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s did not answer in time", name)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if text := strings.TrimSpace(stderr.String()); text != "" {
			return nil, &Quoted{name + ": " + text, fmt.Errorf("%s: %w", name, err)}
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return stdout.Bytes(), nil
}

// Quoted is an error whose text holds what a tool printed or a decrypted file holds. It wraps the same error in words of ours alone.
type Quoted struct {
	Text string
	Err  error
}

func (e *Quoted) Error() string { return e.Text }
func (e *Quoted) Unwrap() error { return e.Err }

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

// bash5 stops a script on a bash older than 5, such as macOS's own; it parses in bash 3.2.
const bash5 = `if [ -z "${BASH_VERSINFO-}" ] || [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
printf 'autark8s runs its scripts with bash 5 or later, and this is bash %s: install it (brew install bash), and put it first on PATH\n' "${BASH_VERSION-?}" >&2
exit 1
fi
`

// Bash is a command that runs script with the bash on the environment's PATH, which must be bash 5 or later; args are its
// positional parameters.
func (e Env) Bash(ctx context.Context, script string, args ...string) Cmd {
	return e.Command(ctx, "bash", append([]string{"-c", bash5 + script, "bash"}, args...)...)
}
