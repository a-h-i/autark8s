// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/sha256"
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

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

// fakeRobot sends every request to the server at the address.
type fakeRobot string

func (f fakeRobot) RoundTrip(req *http.Request) (*http.Response, error) {
	to := req.Clone(req.Context())
	to.URL = &url.URL{Scheme: "http", Host: string(f), Path: req.URL.Path, RawQuery: req.URL.RawQuery}
	return new(http.Transport).RoundTrip(to)
}

// The child is the command itself, with Robot replaced or as the CLI of a release, or only its handoff to another one.
func init() {
	if release := os.Getenv("AUTARK8S_TEST_RELEASE"); release != "" {
		version = release
		main()
		os.Exit(0)
	}
	if script := os.Getenv("AUTARK8S_TEST_HANDOFF"); script != "" {
		interruptible(context.Background())
		var exit *exec.ExitError
		if errors.As(update.ExecEnv(".", nil, "sh", "-c", script), &exit) {
			os.Exit(exit.ExitCode())
		}
		os.Exit(0)
	}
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
			// Linux asks findmnt about the folder, and macOS asks df.
			map[string]string{"findmnt": hang, "df": hang}, []string{"cluster", "upgrade", "c"},
			"interrupted\n", ""},
		"a proof, whose script has the terminal": {
			map[string]string{"ssh": hang}, []string{"host", "prove", "mirror", "m"},
			"interrupted\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, reached := project(t), filepath.Join(t.TempDir(), "reached")
			if name == "a proof, whose script has the terminal" {
				write(t, filepath.Join(root, "topology", "hosts", "m.yaml"), mirroredHost, 0o644)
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

// upgradeStubs gives c one healthy voter and a checksummed snapshot for its admin.
func upgradeStubs(t *testing.T) (string, map[string]string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(project(t))
	if err != nil {
		t.Fatal(err)
	}
	stubs := clusterStubs(t)
	path := filepath.Join(root, "autark8s.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(raw)+"admins: { test: { age_key: age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p } }\n", 0o644)
	page := make([]byte, 4096)
	sum := sha256.Sum256(page)
	db := filepath.Join(root, "db")
	write(t, db, string(append(page, sum[:]...)), 0o600)
	upgraded := filepath.Join(root, "upgraded")
	stubs["talosctl"] = `case "$*" in
*upgrade-k8s*) printf 'updating "kubelet" to version "1.33.0"\n > "10.32.1.10": starting update\n'
	case "$*" in *--dry-run*) ;; *) : >` + upgraded + ` ;; esac ;;
*"etcd members"*) printf 'NODE         ID                 LEARNER\n10.32.1.10   5d0d12a43b2d2c28   false\n' ;;
*"etcd status"*) printf 'NODE         MEMBER             LEADER             LEARNER\n10.32.1.10   5d0d12a43b2d2c28   5d0d12a43b2d2c28   false\n' ;;
*"etcd snapshot"*) cp "` + db + `" "$7" ;;
*"get services"*) printf 'metadata: { id: etcd }\nspec: { running: true, healthy: true, unknown: false }\n' ;;
*kubeconfig*) for file; do :; done; echo kubeconfig >"$file" ;;
esac`
	stubs["kubectl"] = `echo '{"items":[{"metadata":{"name":"n"},"status":{"conditions":[{"type":"Ready","status":"True"}]}}]}'`
	return root, stubs
}

func savedSnapshot(t *testing.T, root string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(root, "c-*.snap.zst.age"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("snapshots %v, %v", paths, err)
	}
	return paths[0]
}

func TestCtrlCDuringASnapshotLeavesNoFileAndStartsNoUpgrade(t *testing.T) {
	t.Parallel()
	root, stubs := upgradeStubs(t)
	reached, upgraded := filepath.Join(root, "reached"), filepath.Join(root, "upgraded")
	stubs["talosctl"] = `case "$*" in
*"etcd snapshot"*) echo partial >"$7.part"; : >` + reached + `; exec sleep 60 ;;
esac
` + stubs["talosctl"]
	cmd, _ := command(t, root, stubs, "cluster", "upgrade", "c", "--apply")
	cmd.Dir = root
	run := start(t, cmd)
	run.await(t, reached)
	run.ctrlC(t)
	if code := run.code(); code != interruptedCode || !strings.Contains(run.stderr.String(), "not started   Kubernetes") {
		t.Errorf("exit %d, stderr %q", code, &run.stderr)
	}
	if _, err := os.Stat(upgraded); !os.IsNotExist(err) {
		t.Errorf("unexpected upgrade: %v", err)
	}
	if left, err := filepath.Glob(filepath.Join(root, "*.snap.zst.age")); err != nil || len(left) != 0 {
		t.Errorf("left behind: %q, %v", left, err)
	}
}

// The upgrade is done when Ctrl-C comes: the check after it has read a fault of etcd and waits for the nodes.
func TestCtrlCDuringTheCheckAfterAnUpgradeStillSucceeds(t *testing.T) {
	t.Parallel()
	root, stubs := upgradeStubs(t)
	reached, upgraded := filepath.Join(root, "reached"), filepath.Join(root, "upgraded")
	stubs["talosctl"] = `case "$*" in
*"get services"*) [ ! -e ` + upgraded + ` ] || exit 1 ;;
esac
` + stubs["talosctl"]
	stubs["kubectl"] = `if [ -e ` + upgraded + ` ]; then sleep 1; : >` + reached + `; exec sleep 60; fi; ` + stubs["kubectl"]
	cmd, _ := command(t, root, stubs, "cluster", "upgrade", "c", "--apply")
	cmd.Dir = root
	run := start(t, cmd)
	run.await(t, reached)
	run.ctrlC(t)
	const shown = "updating \"kubelet\" to version \"1.33.0\"\n > \"10.32.1.10\": starting update\n"
	want := "\nc: 2 changes\n\n 1. etcd snapshot, saved encrypted in the current folder\n      create c-<time>.snap.zst.age\n" +
		" 2. Kubernetes v1.33.0, one component and one node at a time    after 1\n\nWhat needs a step that fails is held, and the rest goes on.\n\n" +
		shown + "saved an etcd snapshot from n in " + savedSnapshot(t, root) + "\n" + shown + "upgraded c to Kubernetes v1.33.0: run `autark8s cluster sync c` next\n"
	if code := run.code(); code != 0 || run.stderr.String() != "" || run.stdout.String() != want {
		t.Errorf("exit %d (%s), stdout %q, stderr %q", code, cmd.ProcessState, &run.stdout, &run.stderr)
	}
}

// The node w was not Ready before the upgrade and still is not when Ctrl-C comes.
func TestCtrlCDuringAnUpgradeListsWhatIsDoneAndReadsNothingMore(t *testing.T) {
	t.Parallel()
	record := t.TempDir()
	reached, reads := filepath.Join(record, "reached"), filepath.Join(record, "reads")
	root, stubs := upgradeStubs(t)
	stubs["talosctl"] = `case "$*" in
*upgrade-k8s*) printf 'updating "kube-apiserver" to version "1.33.0"\n > "10.32.1.10": starting update\n'
	case "$*" in *--dry-run*) exit ;; esac
	printf ' < "10.32.1.10": successfully updated\nupdating "kubelet" to version "1.33.0"\n > "10.32.1.10": starting update\n'
	: >` + reads + `; : >` + reached + `; exec sleep 60 ;;
*) echo "talosctl $*" >>` + reads + ` ;;
esac
` + stubs["talosctl"]
	stubs["kubectl"] = `echo "kubectl $*" >>` + reads + `
echo '{"items":[{"metadata":{"name":"w"},"status":{"conditions":[{"type":"Ready","status":"False"}]}}]}'`
	cmd, runtimeDir := command(t, root, stubs, "cluster", "upgrade", "c", "--apply")
	cmd.Dir = root
	run := start(t, cmd)
	run.await(t, reached)
	run.ctrlC(t)
	run.ends(t, "w is not Ready\nan upgrade can stop halfway while this lasts\n"+
		"this run finished, on each node:\n  n (10.32.1.10): kube-apiserver\n"+
		"run `autark8s cluster upgrade c` again: it carries on from there once n (10.32.1.10) is healthy\n"+
		"\nc: 1 of 2 changes done\n\n 1. done     etcd snapshot, saved encrypted in the current folder\n"+
		" 2. FAILED   Kubernetes v1.33.0, one component and one node at a time\n               the upgrade of c was cut off\n\n"+
		"etcd snapshot saved in "+savedSnapshot(t, root)+"\nautark8s: interrupted\n")
	if raw, err := os.ReadFile(reads); err != nil || len(raw) != 0 {
		t.Errorf("the cluster was read after Ctrl-C: %q, %v", raw, err)
	}
	if left, err := filepath.Glob(filepath.Join(clusterFolder(t, runtimeDir), ".private.*")); err != nil || left != nil {
		t.Errorf("left behind: %q, %v", left, err)
	}
}

// The upgrade is all there is to do, and it is done when Ctrl-C comes: the check after it waits for the nodes.
func TestCtrlCDuringTheCheckAfterASyncsUpgradeIsAStop(t *testing.T) {
	t.Parallel()
	root, stubs := upgradeStubs(t)
	reached, upgraded := filepath.Join(root, "reached"), filepath.Join(root, "upgraded")
	stubs["tofu"] = ":"
	stubs["talosctl"] = `case "$*" in
*"get machineconfig"*) printf 'spec: |\n'
	for image in Kubelet:kubelet KubeAPIServer:kube-apiserver KubeControllerManager:kube-controller-manager KubeScheduler:kube-scheduler; do
		printf '  ---\n  kind: %sConfig\n  image: example.com/%s:v1.32.9\n' "${image%:*}" "${image#*:}"
	done ;;
esac
` + stubs["talosctl"]
	stubs["kubectl"] = `if [ -e ` + upgraded + ` ]; then : >` + reached + `; exec sleep 60; fi; ` + stubs["kubectl"]
	write(t, filepath.Join(root, "kubernetes", "c", "controllers", "kustomization.yaml"), "kind: Kustomization\nresources: [ours]\n", 0o644)
	write(t, filepath.Join(root, "talos", "c", "kubernetes-ca.crt"), "x", 0o644)
	files, _ := command(t, root, stubs, "cluster", "sync", "c", "--files-only")
	if out, err := files.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	cmd, _ := command(t, root, stubs, "cluster", "sync", "c", "--apply")
	cmd.Dir = root
	run := start(t, cmd)
	run.await(t, reached)
	run.ctrlC(t)
	run.ends(t, "waiting for OpenTofu's plan of c\nwaiting for talosctl's dry run, which pulls the images of Kubernetes v1.33.0 to every node of c\n"+
		"\nc: 1 of 2 changes done\n\n 1. done     etcd snapshot, saved encrypted in the current folder\n"+
		" 2. FAILED   Kubernetes v1.32.9 -> v1.33.0, one component and one node at a time\n               interrupted: c is upgraded to Kubernetes v1.33.0\n\n"+
		"etcd snapshot saved in "+savedSnapshot(t, root)+"\n"+
		"To go on: run `autark8s cluster upgrade c`, then `autark8s cluster sync c`. The sync lists only what is left.\nautark8s: interrupted\n")
}

// syncOfTwo is a sync of c with files to write and a change of the machines, whose apply runs the script.
func syncOfTwo(t *testing.T, apply string) *exec.Cmd {
	t.Helper()
	root, stubs := project(t), clusterStubs(t)
	write(t, filepath.Join(root, "kubernetes", "c", "controllers", "kustomization.yaml"), "kind: Kustomization\n", 0o644)
	stubs["tofu"] = `case "$2" in
plan) exit 2 ;;
show) echo '{"format_version":"1.2"}' ;;
apply) ` + apply + ` ;;
esac`
	cmd, _ := command(t, root, stubs, "cluster", "sync", "c", "--apply")
	return cmd
}

func TestAFailedSyncOfSeveralChangesGivesItsReasonOnceAndOnStandardError(t *testing.T) {
	t.Parallel()
	cmd := syncOfTwo(t, "exit 4")
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run()
	if code := cmd.ProcessState.ExitCode(); code != 1 {
		t.Errorf("exit %d", code)
	}
	want := "\nc: 1 of 2 changes done\n\n 1. done     Files: 8 written\n 2. FAILED   Machines\n               tofu apply: exit status 4\n\n" +
		"To go on: fix what failed, then run `autark8s cluster sync c` again. It lists only what is left.\n"
	if !strings.HasSuffix(stderr.String(), want) {
		t.Errorf("stderr:\n%s\nwant it to end:\n%s", &stderr, want)
	}
	if out := stdout.String(); !strings.HasSuffix(out, "\nCommit the files, and push them once the machines are made: Flux applies what is pushed.\n") || strings.Contains(out, "FAILED") {
		t.Errorf("stdout:\n%s", out)
	}
}

func TestCtrlCDuringASyncOfSeveralChangesSaysHowEachEnded(t *testing.T) {
	t.Parallel()
	reached := filepath.Join(t.TempDir(), "reached")
	run := start(t, syncOfTwo(t, ": >"+reached+"; exec sleep 60"))
	run.await(t, reached)
	run.ctrlC(t)
	if code := run.code(); code != interruptedCode {
		t.Errorf("exit %d", code)
	}
	want := " 2. FAILED   Machines\n               interrupted\n\nTo go on: run `autark8s cluster sync c` again. It lists only what is left.\nautark8s: interrupted\n"
	if !strings.HasSuffix(run.stderr.String(), want) {
		t.Errorf("stderr:\n%s\nwant it to end:\n%s", &run.stderr, want)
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
	asChild(t, cmd, "AUTARK8S_TEST_ROBOT="+robot.Listener.Addr().String())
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

// asChild makes cmd run this test's own binary, with the variable that says as what.
func asChild(t *testing.T, cmd *exec.Cmd, variable string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Path = self
	cmd.Env = append(cmd.Env, variable)
}

// The update has another release to take after the one that it commits.
func TestAnInterruptedUpdateWaitsForItsCommitAndTakesNoOtherRelease(t *testing.T) {
	for name, c := range map[string]struct {
		// slow is what the stub git does, by the pattern of its arguments.
		slow        string
		send        func(*started) error
		says, calls string
	}{
		"SIGTERM to autark8s alone during the commit": {
			`*" commit "*) : >"$REACHED"; sleep 5; echo ended >>"$CALLS" ;;`,
			func(s *started) error { return s.cmd.Process.Signal(syscall.SIGTERM) },
			"autark8s: waiting for `git commit` to end\n", "ended\n"},
		"Ctrl-C while the state is saved after the commit": {
			`*" commit "*) : >"$SLOW.made" ;; *" rev-parse HEAD "*) if [ -e "$SLOW.made" ]; then : >"$REACHED"; sleep 1; fi ;;`,
			func(s *started) error { return syscall.Kill(-s.cmd.Process.Pid, syscall.SIGINT) },
			"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			interruptedUpdate(t, c.slow, c.send, c.says, c.calls)
		})
	}
}

// interruptedUpdate interrupts an update where the stub git is slow, checks what it did, and goes on with it.
func interruptedUpdate(t *testing.T, slowly string, send func(*started) error, says, called string) {
	t.Helper()
	record := t.TempDir()
	reached, slow, calls := filepath.Join(record, "reached"), filepath.Join(record, "slow"), filepath.Join(record, "calls")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "infra")
	stubs := map[string]string{
		"git": `REACHED=` + reached + ` SLOW=` + slow + ` CALLS=` + calls + `
if [ -e "$SLOW" ]; then case " $* " in ` + slowly + ` esac; fi
exec ` + real + ` -c user.name=ada -c user.email=ada@example.com "$@"`,
		"mise": `echo "mise $*" >>` + calls + `; echo "# locked" >mise.lock`,
	}
	autark8s := func(args ...string) *exec.Cmd {
		cmd, _ := command(t, root, stubs, args...)
		asChild(t, cmd, "AUTARK8S_TEST_RELEASE=v99.0.1")
		return cmd
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(real, append([]string{"-C", root, "-c", "user.name=ada", "-c", "user.email=ada@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	made := autark8s()
	made.Args = []string{binary, "init", root}
	if out, err := made.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	git("add", "-A")
	git("commit", "--quiet", "-m", "start")
	git("checkout", "--quiet", "-b", "deps/autark8s")
	write(t, filepath.Join(root, "README.md"), "changed by v99.0.2\n", 0o644)
	digest := "sha256:" + strings.Repeat("a", 64)
	state := fmt.Sprintf(`{"Start": "main", "Branch": "deps/autark8s", "StartedBy": "v99.0.3", "From": "v99.0.1", "Target": "v99.0.3", "Head": %q, "Todo": ["v99.0.3"],
"Digests": {"v99.0.3": %q}, "ModuleDigests": {"v99.0.3": %q}, "Pending": {"Version": "v99.0.2", "Stopped": true, "Changed": ["README.md"]}}`, git("rev-parse", "HEAD"), digest, digest)
	write(t, filepath.Join(root, ".git", "autark8s-update", "state.json"), state, 0o600)
	write(t, filepath.Join(root, ".git", "autark8s-update", "target"), "v99.0.3", 0o600)

	goOn := func() *exec.Cmd {
		cmd := autark8s("update", "--continue")
		cmd.Env = append(cmd.Env, "AUTARK8S_TEST_RELEASE=v99.0.3")
		return cmd
	}
	write(t, slow, "", 0o600)
	run := start(t, goOn())
	run.await(t, reached)
	if err := send(run); err != nil {
		t.Fatal(err)
	}
	run.ends(t, says+"autark8s: interrupted: v99.0.3 before its next step\n")
	if got, _ := os.ReadFile(calls); string(got) != called {
		t.Errorf("it ended after %q, want %q", got, called)
	}
	if got := git("log", "--format=%s"); got != "chore(deps): update autark8s to v99.0.2\nstart" {
		t.Errorf("commits:\n%s", got)
	}
	if got := git("status", "--porcelain"); got != "" {
		t.Errorf("it changed\n%s", got)
	}
	if !strings.Contains(run.stdout.String(), "update --continue\n") {
		t.Errorf("it does not say how to go on:\n%s", &run.stdout)
	}

	if err := os.Remove(slow); err != nil {
		t.Fatal(err)
	}
	if out, err := goOn().CombinedOutput(); err != nil || !strings.HasPrefix(git("log", "--format=%s"), "chore(deps): update autark8s to v99.0.3\n") {
		t.Errorf("going on: %v\n%s", err, out)
	}
}

// An update mostly runs in the CLI of its target, which autark8s started.
func TestASignalReachesTheCLIThatUpdateHandedOffTo(t *testing.T) {
	t.Parallel()
	record := t.TempDir()
	reached := filepath.Join(record, "reached")
	cmd, _ := command(t, "", nil)
	asChild(t, cmd, "AUTARK8S_TEST_HANDOFF=trap 'echo told >&2; exit 130' TERM; : >"+reached+"; for i in $(seq 100); do sleep 0.1; done")
	run := start(t, cmd)
	run.await(t, reached)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	run.ends(t, "told\n")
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
			if code != 130 || string(got) != "interrupt\ninterrupt\nended\n" || strings.Count(run.stderr.String(), "interrupted") != 1 || strings.Count(run.stderr.String(), "autark8s: waiting for `"+tool+"` to end\n") != 1 {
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
		{&planrun.Shown{Err: fmt.Errorf("the upgrade was cut off: %w", cut)}, true, "interrupted"},
		{errors.New("the driver says context canceled"), false, "interrupted: the driver says interrupted"},
	} {
		if got := interruption(c.err, c.changing); got != c.want {
			t.Errorf("%v, %v: got %q, want %q", c.err, c.changing, got, c.want)
		}
	}
}
