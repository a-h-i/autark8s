// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tool_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func script(t *testing.T, dir, name, body string) {
	t.Helper()
	tooltest.WriteProgram(t, filepath.Join(dir, name), "#!/bin/sh\n"+body+"\n")
}

func forProject(t *testing.T, root string) tool.Env {
	t.Helper()
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestToolsRunFromTheProjectsPathInItsFolder(t *testing.T) {
	root, ours, pinned := t.TempDir(), t.TempDir(), t.TempDir()
	script(t, ours, "mise", `echo '{"PATH":"`+pinned+":"+os.Getenv("PATH")+`"}'`)
	script(t, ours, "thing", "echo ours")
	script(t, pinned, "thing", "pwd -P; cat")
	t.Setenv("PATH", ours+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(root, "mise.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := forProject(t, root).Output(context.Background(), []byte("input"), "thing")
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(root)
	if string(out) != real+"\ninput" {
		t.Errorf("got %q", out)
	}
}

func TestToolsGetThePythonWarningsOfTheProject(t *testing.T) {
	for name, c := range map[string]struct{ said, want string }{
		"the project sets them": {`,"PYTHONWARNINGS":"project's"`, "project's"},
		"the project does not":  {"", "the shell's"},
	} {
		t.Run(name, func(t *testing.T) {
			root, bin := t.TempDir(), t.TempDir()
			script(t, bin, "mise", `cat <<'JSON'
{"PATH":"`+os.Getenv("PATH")+`"`+c.said+`}
JSON`)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("PYTHONWARNINGS", "the shell's")
			if err := os.WriteFile(filepath.Join(root, "mise.toml"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if got := forProject(t, root).Get("PYTHONWARNINGS"); got != c.want {
				t.Errorf("PYTHONWARNINGS %q, want %q", got, c.want)
			}
		})
	}
}

func TestOutputsErrorHoldsWhatTheToolSaid(t *testing.T) {
	dir := t.TempDir()
	script(t, dir, "thing", "echo printed; echo why >&2; exit 2")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := forProject(t, t.TempDir()).Output(context.Background(), nil, "thing")
	if err == nil || err.Error() != "thing: why" || strings.Contains(err.Error(), "printed") {
		t.Errorf("got %v", err)
	}
}

func TestWithReplacesAVariable(t *testing.T) {
	t.Setenv("AUTARK8S_TEST", "old")
	e := forProject(t, t.TempDir())
	if got := e.With("AUTARK8S_TEST", "new"); got.Get("AUTARK8S_TEST") != "new" || e.Get("AUTARK8S_TEST") != "old" {
		t.Errorf("copy %q, original %q", got.Get("AUTARK8S_TEST"), e.Get("AUTARK8S_TEST"))
	}
}

func TestForFailsWithWhatMiseSaidWhenItCannotGiveThePath(t *testing.T) {
	for name, mise := range map[string]string{
		"refused":  "echo 'mise.toml is not trusted' >&2; exit 1",
		"not JSON": "echo 'mise.toml is not trusted' >&2; echo nonsense",
		"no PATH":  "echo 'mise.toml is not trusted' >&2; echo '{}'",
	} {
		t.Run(name, func(t *testing.T) {
			root, bin := t.TempDir(), t.TempDir()
			script(t, bin, "mise", mise)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			if err := os.WriteFile(filepath.Join(root, "mise.toml"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := tool.For(root); err == nil || !strings.Contains(err.Error(), "mise.toml is not trusted") {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestForKeepsThePathWithoutAMiseTomlOrMise(t *testing.T) {
	bin := t.TempDir()
	script(t, bin, "mise", "exit 1")
	pinned := t.TempDir()
	if err := os.WriteFile(filepath.Join(pinned, "mise.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ root, path string }{
		"no mise.toml":   {t.TempDir(), bin},
		"no mise binary": {pinned, t.TempDir()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", c.path)
			if got := forProject(t, c.root).Get("PATH"); got != c.path {
				t.Errorf("PATH %q", got)
			}
		})
	}
}

func TestCancellingStopsAToolWhoseOutputIsRead(t *testing.T) {
	dir, started := t.TempDir(), filepath.Join(t.TempDir(), "started")
	script(t, dir, "thing", ": >"+started+"\nexec sleep 20")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	env := forProject(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for _, err := os.Stat(started); err != nil && ctx.Err() == nil; _, err = os.Stat(started) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	begun := time.Now()
	if _, err := env.Output(ctx, nil, "thing"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if took := time.Since(begun); took > 10*time.Second {
		t.Errorf("the tool ran on for %s", took)
	}
}

func TestAFetchThatIgnoresSIGTERMIsKilled(t *testing.T) {
	grace := *tool.FetchGrace
	*tool.FetchGrace = 200 * time.Millisecond
	t.Cleanup(func() { *tool.FetchGrace = grace })
	dir, started := t.TempDir(), filepath.Join(t.TempDir(), "started")
	script(t, dir, "thing", "trap '' TERM\n: >"+started+"\nwhile :; do sleep 0.1; done")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	env := forProject(t, t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for _, err := os.Stat(started); err != nil && ctx.Err() == nil; _, err = os.Stat(started) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	begun := time.Now()
	if _, err := env.Fetch(ctx, "thing"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if took := time.Since(begun); took > 10*time.Second {
		t.Errorf("the tool ran on for %s", took)
	}
}

func TestAWatchIsToldOfEveryCommandAsItStartsAndEnds(t *testing.T) {
	root, bin := t.TempDir(), t.TempDir()
	script(t, bin, "mise", `echo '{"PATH":"`+bin+":"+os.Getenv("PATH")+`"}'`)
	script(t, bin, "thing", `exit "$1"`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(root, "mise.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var told []string
	env, err := tool.Watched(root, func(name string, args []string) func(*os.ProcessState, error) {
		told = append(told, name+" "+strings.Join(args, " "))
		return func(state *os.ProcessState, err error) {
			if state == nil {
				told = append(told, "did not start")
				return
			}
			told = append(told, state.String())
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	_ = env.Command(ctx, "thing", "0").Run()
	_, _ = env.In(bin).With("A", "b").Output(ctx, nil, "thing", "3")
	_, _ = env.OnlyVars(nil).Command(ctx, "thing", "4").CombinedOutput()
	_ = env.Run(exec.Command(filepath.Join(bin, "thing"), "5"))
	_ = env.Command(ctx, "absent").Run()
	want := []string{"mise -C " + root + " env --json", "exit status 0", "thing 0", "exit status 0", "thing 3", "exit status 3", "thing 4", "exit status 4",
		"thing 5", "exit status 5", "absent ", "did not start"}
	if !slices.Equal(told, want) {
		t.Errorf("got  %q\nwant %q", told, want)
	}
}
