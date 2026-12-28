// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// fakeRobot sends every request to the server at the address.
type fakeRobot string

func (f fakeRobot) RoundTrip(req *http.Request) (*http.Response, error) {
	to := req.Clone(req.Context())
	to.URL = &url.URL{Scheme: "http", Host: string(f), Path: req.URL.Path, RawQuery: req.URL.RawQuery}
	return new(http.Transport).RoundTrip(to)
}

// The child is the command itself, with Robot replaced.
func init() {
	if address := os.Getenv("AUTARK8S_TEST_ROBOT"); address != "" {
		http.DefaultTransport = fakeRobot(address)
		main()
		os.Exit(0)
	}
}

// started is a command that runs in a process group of its own, as a shell in a terminal gives it.
type started struct {
	cmd            *exec.Cmd
	stdout, stderr strings.Builder
	ended          chan struct{}
}

// start starts the command; it goes with the test, and so does what it started.
func start(t *testing.T, cmd *exec.Cmd) *started {
	t.Helper()
	s := &started{cmd: cmd, ended: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = &s.stdout, &s.stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// What outlives the command holds its output open.
	cmd.WaitDelay = 100 * time.Millisecond
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = cmd.Wait()
		close(s.ended)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-s.ended
	})
	return s
}

// await waits until the command, or a tool it runs, has made the file.
func (s *started) await(t *testing.T, path string) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		select {
		case <-s.ended:
			t.Fatalf("it ended before %s: %s, stdout %q, stderr %q", path, s.cmd.ProcessState, &s.stdout, &s.stderr)
		case <-deadline:
			t.Fatal("never reached " + path)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// ctrlC interrupts the whole process group, as a terminal does.
func (s *started) ctrlC(t *testing.T) {
	t.Helper()
	if err := syscall.Kill(-s.cmd.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
}

// code waits for the command and returns its exit code, -1 when a signal ended it.
func (s *started) code() int {
	<-s.ended
	return s.cmd.ProcessState.ExitCode()
}

// ends checks that the command exits 130 and what it said on stderr.
func (s *started) ends(t *testing.T, want string) {
	t.Helper()
	if code := s.code(); code != 130 || s.stderr.String() != want {
		t.Errorf("exit %d (%s), stderr %q, want 130 and %q", code, s.cmd.ProcessState, &s.stderr, want)
	}
}

func TestAnInterruptedCommandSaysSo(t *testing.T) {
	const hang = `: >"$REACHED"; exec sleep 60`
	const writeAndHang = `for file; do :; done; echo "sops: { age: [{ recipient: age1new }] }" >"$file"; ` + hang
	for name, c := range map[string]struct {
		stubs        map[string]string
		args         []string
		says, prints string
	}{
		"a read over SSH": {
			map[string]string{"ssh": hang}, []string{"host", "pull", "a"},
			"interrupted: cannot read the hardware of root@192.0.2.8 over SSH: signal: ", ""},
		"the workstation's checks": {
			map[string]string{"mise": hang}, []string{"doctor"},
			"interrupted\n", ""},
		"secrets, one by one": {
			map[string]string{"sops": writeAndHang}, []string{"secret", "sync"},
			"interrupted: 0 of 1 secrets re-encrypted, and talos/c/secrets.sops.yaml may be too; run the command again to finish\n", ""},
		"the secrets after an admin's removal": {
			map[string]string{"sops": writeAndHang}, []string{"admin", "remove", "bob"},
			"interrupted: autark8s.yaml changed, but the secrets may not be in line with it: 0 of 1 secrets re-encrypted, and talos/c/secrets.sops.yaml may be too; run `autark8s secret sync`\n",
			"removed admins.bob from autark8s.yaml\nnext: run `autark8s host configure` on each host, which takes the admin's SSH key off it\nwrote .sops.yaml\n"},
		"a passphrase that was sent": {
			map[string]string{"sops": "printf secret", "ssh": `case "$*" in *--query) printf 'Passphrase: '; read -r _ ;; *) ` + hang + ` ;; esac`}, []string{"host", "unlock", "a"},
			"interrupted after the passphrase was sent to 192.0.2.8: whether it was accepted is not known\n", ""},
		"a dry run of a play": {
			map[string]string{"ansible-playbook": hang}, []string{"host", "configure", "a"},
			"interrupted\n", ""},
		"a play that changes the host": {
			map[string]string{"ansible-playbook": hang}, []string{"host", "configure", "a", "--apply"},
			"interrupted: the change may be half made; run the command again without --apply to see what it would still do\n", ""},
		"the project's git remote": {
			map[string]string{"git": hang}, []string{"repo", "set"},
			"interrupted\n", ""},
		"the folder for decrypted files": {
			map[string]string{"findmnt": hang}, []string{"cluster", "upgrade", "c"},
			"interrupted\n", ""},
		"a proof, whose script has the terminal": {
			map[string]string{"ssh": hang}, []string{"host", "prove", "mirror", "m"},
			"interrupted\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, reached := project(t), filepath.Join(t.TempDir(), "reached")
			if name == "a proof, whose script has the terminal" {
				write(t, filepath.Join(root, "topology", "hosts", "m.yaml"), "address: 192.0.2.7\nstorage: { arrays: { system: { drives: [ata-A, ata-B] } }, system: { on: system } }\n", 0o644)
			}
			if c.stubs["sops"] == writeAndHang {
				secretOutOfLine(t, root)
			}
			cmd, _ := command(t, root, c.stubs, c.args...)
			cmd.Env = append(cmd.Env, "REACHED="+reached)
			run := start(t, cmd)
			run.await(t, reached)
			run.ctrlC(t)
			code, said, exact := run.code(), run.stderr.String(), strings.HasSuffix(c.says, "\n")
			if code != 130 || !strings.HasPrefix(said, "autark8s: "+c.says) || exact && said != "autark8s: "+c.says || strings.Count(said, "\n") != 1 || run.stdout.String() != c.prints {
				t.Errorf("exit %d (%s), stdout %q, stderr %q", code, cmd.ProcessState, run.stdout.String(), said)
			}
		})
	}
}

func TestACommandThatFinishedItsWorkSaysNothingOfTheSignal(t *testing.T) {
	const finish = `trap '' INT TERM; : >"$REACHED"; sleep 1`
	for name, c := range map[string]struct {
		tool, prints string
		args         []string
	}{
		"a play":          {"ansible-playbook", "", []string{"host", "configure", "a", "--apply"}},
		"the last secret": {"sops", "re-encrypted talos/c/secrets.sops.yaml\n", []string{"secret", "sync"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, reached := project(t), filepath.Join(t.TempDir(), "reached")
			if c.tool == "sops" {
				secretOutOfLine(t, root)
			}
			cmd, _ := command(t, root, map[string]string{c.tool: finish}, c.args...)
			cmd.Env = append(cmd.Env, "REACHED="+reached)
			run := start(t, cmd)
			run.await(t, reached)
			run.ctrlC(t)
			if code := run.code(); code != 0 || run.stderr.String() != "" || !strings.HasSuffix(run.stdout.String(), c.prints) {
				t.Errorf("exit %d (%s), stdout %q, stderr %q", code, cmd.ProcessState, &run.stdout, &run.stderr)
			}
		})
	}
}

// secretOutOfLine gives the project two admins, one with an age key, and one secret that is not encrypted to it.
func secretOutOfLine(t *testing.T, root string) {
	t.Helper()
	const key = "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kudx3aylqxqq9wc"
	raw, err := os.ReadFile(filepath.Join(root, "autark8s.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "autark8s.yaml"), string(raw)+"admins: { ada: { age_key: "+key+" }, bob: { ssh_key: ssh-ed25519 AAAA } }\n", 0o644)
	for _, rel := range []string{"ansible/inventory/group_vars/hosts.sops.yaml", "ansible/inventory/host_vars/a.sops.yaml", "tofu/clusters/c/state.sops.yaml"} {
		if err := os.Remove(filepath.Join(root, rel)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(root, "talos", "c", "secrets.sops.yaml"), "sops: { age: [{ recipient: age1gone }] }\n", 0o644)
	if out, err := exec.Command("git", "init", "--quiet", root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestAnInterruptedRobotWriteSaysToCheckRobot(t *testing.T) {
	t.Parallel()
	root, reached := project(t), filepath.Join(t.TempDir(), "reached")
	write(t, filepath.Join(root, "accounts", "hetzner-robot.sops.yaml"), "{}\n", 0o644)
	gone := make(chan struct{})
	robot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /server":
			fmt.Fprint(w, `[{"server":{"server_number":7,"server_ip":"192.0.2.9","cancelled":false}}]`)
		case "GET /boot/7":
			fmt.Fprint(w, `{"boot":{"rescue":{"server_number":7,"server_ip":"192.0.2.9","active":false},"linux":null,"vnc":null,"windows":null}}`)
		case "POST /reset/7":
			_, _ = io.Copy(io.Discard, r.Body)
			_ = os.WriteFile(reached, nil, 0o600)
			<-gone
		default:
			t.Errorf("Robot was asked for %s %s", r.Method, r.URL.Path)
		}
	}))
	defer robot.Close()
	defer close(gone)
	cmd, _ := command(t, root, map[string]string{"sops": `echo '{"username":"u","password":"p"}'`}, "hetzner", "host", "reset", "192.0.2.9", "--apply")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Path = self
	cmd.Env = append(cmd.Env, "AUTARK8S_TEST_ROBOT="+robot.Listener.Addr().String())
	run := start(t, cmd)
	run.await(t, reached)
	run.ctrlC(t)
	run.ends(t, "autark8s: interrupted: Hardware reset uncertain: Robot POST /reset/7 failed: interrupted. Check Robot before acting again\n")
}

func TestCtrlCAtAPromptEndsTheCommand(t *testing.T) {
	t.Parallel()
	cmd, _ := command(t, project(t), nil, "host", "add", "b")
	terminal, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	var said strings.Builder
	buf := make([]byte, 1024)
	for asked := false; ; {
		n, err := terminal.Read(buf)
		said.Write(buf[:n])
		if err != nil {
			break
		}
		if !asked && strings.HasSuffix(said.String(), ": ") {
			asked = true
			if _, err := terminal.Write([]byte{3}); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 130 || !strings.HasSuffix(said.String(), "autark8s: interrupted: no answer for --address\r\n") {
		t.Errorf("exit %d (%s), said %q", code, cmd.ProcessState, said.String())
	}
}

// init runs git without the command's context.
func TestCtrlCEndsACommandThatIgnoresIt(t *testing.T) {
	t.Parallel()
	reached := filepath.Join(t.TempDir(), "reached")
	cmd, _ := command(t, "", map[string]string{"git": `case "$*" in init*) trap '' INT; : >` + reached + `; exec sleep 60 ;; esac; exit 1`})
	cmd.Args = []string{binary, "init", "--checkout", "../..", filepath.Join(t.TempDir(), "infra")}
	run := start(t, cmd)
	run.await(t, reached)
	began := time.Now()
	run.ctrlC(t)
	time.Sleep(200 * time.Millisecond)
	run.ctrlC(t)
	run.ends(t, "autark8s: interrupted: the command did not stop by itself, so a change it was making may be half made. What it started may still be running\n")
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
}

// The tool goes on for longer than a command that ignores Ctrl-C may.
func TestASecondCtrlCStillWaitsForTheTool(t *testing.T) {
	for _, tool := range []string{"ansible-playbook", "mise"} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			root, record, temp := project(t), t.TempDir(), t.TempDir()
			if tool == "mise" {
				write(t, filepath.Join(root, "mise.toml"), "", 0o644)
			}
			reached, seen := filepath.Join(record, "reached"), filepath.Join(record, "seen")
			cmd, _ := command(t, root, map[string]string{tool: `trap 'echo interrupt >>` + seen + `' INT
: >` + reached + `
until [ "$(cat ` + seen + ` 2>/dev/null | wc -l)" -ge 2 ]; do sleep 0.1; done
sleep 4
echo ended >>` + seen + `; exit 99`}, "host", "configure", "a", "--apply")
			cmd.Env = append(cmd.Env, "TMPDIR="+temp)
			run := start(t, cmd)
			run.await(t, reached)
			run.ctrlC(t)
			run.await(t, seen)
			time.Sleep(200 * time.Millisecond)
			run.ctrlC(t)
			code := run.code()
			got, _ := os.ReadFile(seen)
			if code != 130 || string(got) != "interrupt\ninterrupt\nended\n" || strings.Count(run.stderr.String(), "interrupted") != 1 {
				t.Errorf("exit %d (%s), the tool saw %q before autark8s ended, stderr %q", code, cmd.ProcessState, got, run.stderr.String())
			}
			if left, err := os.ReadDir(temp); err != nil || len(left) != 0 {
				t.Errorf("left %v, %v", left, err)
			}
		})
	}
}

// Ctrl-C on `autark8s ... 2>&1 | tee log` ends tee too.
func TestACommandWhoseReaderIsGoneStillCleansUp(t *testing.T) {
	t.Parallel()
	cmd, runtimeDir := command(t, project(t), clusterStubs(t), "cluster", "kubeconfig", "c")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := stderr.Read(make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	stderr.Close()
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	left, err := os.ReadDir(clusterFolder(t, runtimeDir))
	if code := cmd.ProcessState.ExitCode(); code != 130 || err != nil || len(left) != 0 {
		t.Errorf("exit %d (%s), left %v, %v", code, cmd.ProcessState, left, err)
	}
}

func TestInterruption(t *testing.T) {
	cut := context.Canceled
	toldByTheTool := exec.Command("sh", "-c", "exit 130").Run()
	for _, c := range []struct {
		err      error
		changing bool
		want     string
	}{
		{cut, false, "interrupted"},
		{exec.Command("false").Run(), false, "interrupted"},
		{toldByTheTool, false, ""},
		{cut, true, "interrupted: the change may be half made; run the command again without --apply to see what it would still do"},
		{errors.New("reset uncertain. Check Robot"), true, "interrupted: reset uncertain. Check Robot"},
		{fmt.Errorf("get the releases: %w", cut), false, "interrupted: get the releases"},
		{fmt.Errorf("the file changed, but its secrets did not: %w; run it again", cut), false, "interrupted: the file changed, but its secrets did not; run it again"},
		{fmt.Errorf("%w; no version changed", cut), false, "interrupted; no version changed"},
		{errors.New("the driver says context canceled"), false, "interrupted: the driver says interrupted"},
	} {
		if got := interruption(c.err, c.changing); got != c.want {
			t.Errorf("%v, %v: got %q, want %q", c.err, c.changing, got, c.want)
		}
	}
}
