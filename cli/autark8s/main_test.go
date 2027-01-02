// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "autark8s-main.")
	if err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "autark8s")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// command is the built command on root, with the stubs first on PATH and the runtime folder in memory.
func command(t *testing.T, root string, stubs map[string]string, args ...string) (cmd *exec.Cmd, runtimeDir string) {
	t.Helper()
	tools, runtimeDir := t.TempDir(), t.TempDir()

	for name, script := range tooltest.RuntimeDirStubs {
		tooltest.WriteProgram(t, filepath.Join(tools, "bin", name), script)
	}
	for name, script := range stubs {
		tooltest.WriteProgram(t, filepath.Join(tools, "bin", name), "#!/bin/sh\n"+script+"\n")
	}
	cmd = exec.Command(binary, append([]string{"--project", root}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(tools, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"), "XDG_RUNTIME_DIR="+runtimeDir)
	return cmd, runtimeDir
}

// run runs the command and returns its exit code and its stderr.
func run(t *testing.T, root string, stubs map[string]string, args ...string) (int, string) {
	t.Helper()
	cmd, _ := command(t, root, stubs, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), stderr.String()
}

// clusterFolder is the one folder of cluster c in the runtime folder.
func clusterFolder(t *testing.T, runtimeDir string) string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(runtimeDir, "autark8s", "*", "*", "c"))
	if err != nil || len(found) != 1 {
		t.Fatalf("folders of c: %v, %v", found, err)
	}
	return found[0]
}

func project(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "observability: { ingest: { cluster: ci, url: https://ingest.example.com/acme } }\nrepo: { url: \"ssh://git@github.com/o/p\" }\ndns: { infra: { zone: infra.example.com } }\ncertificates: { issuers: { letsencrypt-dns01: { acme: { server: https://acme-v02.api.letsencrypt.org/directory, email: admin@example.com, challenge: dns01 } } } }\n", 0o644)
	write(t, filepath.Join(root, "topology", "hosts", "a.yaml"), "name: a\naddress: 192.0.2.8\nregion: west\nlibvirt_uri: qemu+ssh://root@192.0.2.8/system\nreserve_mib: 0\ncpus: {exclusive: [], shared: [0]}\nhardware: {memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}}\n", 0o644)
	write(t, filepath.Join(root, "ansible", "inventory", "host_vars", "a.sops.yaml"), "{}\n", 0o644)
	write(t, filepath.Join(root, "ansible", "inventory", "group_vars", "hosts.sops.yaml"), "alloy_ingest_password: ENC[stub]\n", 0o644)
	write(t, filepath.Join(root, "topology", "clusters", "c.yaml"), "name: c\nid: 1\nrequirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\nextensions: []\nhosts: [a]\napi_hostname: api.c.infra.example.com\nnode_pools: { cp: { role: controlplane, nodes: { n: { host: a, ip_last_octet: 10, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: images, system_disk_gib: 10 } } } }\n", 0o644)
	write(t, filepath.Join(root, "talos", "c", "secrets.sops.yaml"), "{}\n", 0o644)
	write(t, filepath.Join(root, "tofu", "clusters", "c", "state.sops.yaml"), "{}\n", 0o644)
	return root
}

// clusterStubs answer as sops and talosctl do, but for talosctl's kubeconfig, which fails.
func clusterStubs(t *testing.T) map[string]string {
	return map[string]string{
		"sops":     `case "$*" in ` + tooltest.TalosCA(t) + ` *) printf eA== ;; esac`,
		"talosctl": "echo refused >&2; exit 1",
	}
}

func TestAPassphraseIsPrintedAsItIs(t *testing.T) {
	cmd, _ := command(t, project(t), map[string]string{"sops": `printf 'example\302\240pass'`}, "host", "passphrase", "a")
	if out, err := cmd.Output(); err != nil || string(out) != "example\u00a0pass\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestTofusColoursReachTheReaderOfAPlan(t *testing.T) {
	root, stubs := project(t), clusterStubs(t)
	write(t, filepath.Join(root, "kubernetes", "c", "controllers", "kustomization.yaml"), "kind: Kustomization\n", 0o644)
	stubs["tofu"] = `case " $* " in *" plan "*) printf '\033[32m+ made\033[0m\n'; printf '\033[31mrefused\033[0m\n' >&2; exit 1 ;; esac`
	for _, args := range [][]string{{}, {"--verbose"}} {
		cmd, _ := command(t, root, stubs, append([]string{"cluster", "sync", "c"}, args...)...)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err == nil {
			t.Errorf("%v: a failed plan passed", args)
		}
		if !strings.Contains(stdout.String(), "\x1b[32m+ made\x1b[0m\n") {
			t.Errorf("%v: stdout %q", args, stdout.String())
		}
		if !strings.Contains(stderr.String(), "\x1b[31mrefused\x1b[0m\n") {
			t.Errorf("%v: stderr %q", args, stderr.String())
		}
	}
}

func TestAToolThatHadTheTerminalGivesItsExitCode(t *testing.T) {
	code, stderr := run(t, project(t), map[string]string{"ansible-playbook": "echo its own words >&2; exit 4"}, "host", "configure", "a")
	if code != 4 || stderr != "its own words\n" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

// mirroredHost is the file of the host m, whose system is on two drives.
const mirroredHost = "name: m\naddress: 192.0.2.7\nregion: west\nlibvirt_uri: qemu+ssh://root@192.0.2.7/system\nreserve_mib: 0\ncpus: {exclusive: [], shared: [0]}\nhardware: {memory_mib: 1}\n" +
	"storage: { arrays: { system: { raid: 1, drives: [ata-A, ata-B] } }, system: { on: system, boot_gib: 1, root_gib: 20, encrypted: true, fs: xfs }, volume_groups: { vms: { on: system, encrypted: true } } }\n"

func TestAProofThatFailsGivesItsExitCodeAndAutark8sAddsNothing(t *testing.T) {
	root := project(t)
	write(t, filepath.Join(root, "topology", "hosts", "m.yaml"), mirroredHost, 0o644)
	code, stderr := run(t, root, map[string]string{"ssh": "echo refused >&2; exit 255"}, "host", "prove", "mirror", "m")
	if code != 1 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestAToolThatFailsInsideACommandIsNamed(t *testing.T) {
	code, stderr := run(t, project(t), map[string]string{"sops": "exit 3"}, "host", "passphrase", "a")
	if code != 1 || !strings.Contains(stderr, "sops: exit status 3") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

// freshCertificate is what differs between two runs: each makes a client certificate and key of its own.
var freshCertificate = regexp.MustCompile(`"(client_certificate|client_key)":"[^"]+"`)

func TestTofuAndClusterTofuRunTheSameTofu(t *testing.T) {
	root, record := project(t), filepath.Join(t.TempDir(), "record")
	write(t, filepath.Join(root, "tofu", "clusters", "c", "backend.sops.yaml"), "{}\n", 0o644)
	stubs := clusterStubs(t)
	stubs["tofu"] = `{ printf '%s\n' "$@"; env | grep -E '^(TF_|AWS_)' | sort; } >` + record + `; exit 2`
	ran := func(args ...string) string {
		t.Helper()
		cmd, runtimeDir := command(t, root, stubs, append(args, "--", "plan", "-detailed-exitcode")...)
		out, _ := cmd.CombinedOutput()
		if code := cmd.ProcessState.ExitCode(); code != 2 {
			t.Fatalf("exit %d: %s", code, out)
		}
		raw, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		return freshCertificate.ReplaceAllString(strings.ReplaceAll(string(raw), runtimeDir, "RUNTIME"), `"$1":"FRESH"`)
	}
	byRoot, byCluster := ran("tofu", "clusters/c"), ran("cluster", "tofu", "c")
	if byRoot != byCluster {
		t.Errorf("autark8s tofu ran\n%s\ncluster tofu ran\n%s", byRoot, byCluster)
	}
	for _, want := range []string{"-chdir=" + root + "/tofu/clusters/c\nplan\n-detailed-exitcode\n", "TF_ENCRYPTION=", "AWS_ACCESS_KEY_ID=eA==\n", "TF_VAR_build_dir=RUNTIME/", "TF_VAR_talos_client={"} {
		if !strings.Contains(byRoot, want) {
			t.Errorf("%q is not in what tofu got:\n%s", want, byRoot)
		}
	}
}

func TestARefusedRootNeverReachesTofu(t *testing.T) {
	root := project(t)
	write(t, filepath.Join(root, "tofu", "dns", "main.tf"), "", 0o644)
	stubs := clusterStubs(t)
	stubs["tofu"] = "echo tofu ran >&2"
	for _, name := range []string{"dns", "../topology", filepath.Join(root, "tofu", "clusters", "c")} {
		if code, stderr := run(t, root, stubs, "tofu", name, "--", "version"); code != 1 || !strings.HasPrefix(stderr, "autark8s: ") || strings.Contains(stderr, "tofu ran") {
			t.Errorf("%s: exit %d, stderr %q", name, code, stderr)
		}
	}
}

func TestClusterTofuRunsOnlyInARootOfTheProjectsClusters(t *testing.T) {
	root := project(t)
	for _, name := range []string{"dns", "hosts/a", "clusters/gone"} {
		write(t, filepath.Join(root, "tofu", name, "state.sops.yaml"), "{}\n", 0o644)
	}
	stubs := clusterStubs(t)
	stubs["tofu"] = "echo tofu ran >&2"
	for name, says := range map[string]string{"../dns": "not a cluster's name", "../hosts/a": "not a cluster's name", "gone": "the project has no cluster gone"} {
		if code, stderr := run(t, root, stubs, "cluster", "tofu", name, "--", "version"); code != 1 || !strings.Contains(stderr, says) {
			t.Errorf("%s: exit %d, stderr %q, want %q", name, code, stderr, says)
		}
	}
}

func TestASignalEndsAWaitAndLeavesNoPrivateFolder(t *testing.T) {
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(s.String(), func(t *testing.T) { signalled(t, s) })
	}
}

// signalled sends s to cluster kubeconfig while it waits for the API, and checks what it leaves.
func signalled(t *testing.T, s os.Signal) {
	t.Helper()
	cmd, runtimeDir := command(t, project(t), clusterStubs(t), "cluster", "kubeconfig", "c")
	var stdout strings.Builder
	cmd.Stdout = &stdout
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(stderr)
	if line, err := reader.ReadString('\n'); err != nil || !strings.Contains(line, "waiting for the API proxy of c") {
		t.Errorf("stderr %q, %v", line, err)
	}
	if err := cmd.Process.Signal(s); err != nil {
		t.Fatal(err)
	}
	if said, err := io.ReadAll(reader); err != nil || string(said) != "autark8s: interrupted\n" {
		t.Errorf("stderr goes on %q, %v", said, err)
	}
	cmd.Wait()
	left, err := os.ReadDir(clusterFolder(t, runtimeDir))
	if code := cmd.ProcessState.ExitCode(); code != 130 || err != nil || len(left) != 0 {
		t.Errorf("exit %d, left %v, %v", code, left, err)
	}
	if got := stdout.String(); got != "export KUBECONFIG=/dev/null\n" {
		t.Errorf("stdout %q", got)
	}
}

// interrupted runs cluster sync on a change until the file reached is there, sends Ctrl-C to the whole process group as a terminal
// does, and returns the exit code and how many interrupts tofu's apply saw.
func interrupted(t *testing.T, reached string, args ...string) (code int, seen string) {
	t.Helper()
	root, record := project(t), t.TempDir()
	write(t, filepath.Join(root, "kubernetes", "c", "controllers", "kustomization.yaml"), "kind: Kustomization\n", 0o644)
	stubs := clusterStubs(t)
	stubs["tofu"] = `case "$2" in
plan) exit 2 ;;
show) echo '{"format_version":"1.2"}' ;;
apply) trap 'echo interrupt >>` + record + `/seen' INT; touch ` + record + `/applying; i=0; while [ $i -lt 10 ]; do sleep 0.1; i=$((i+1)); done; exit 1 ;;
esac`
	cmd, runtimeDir := command(t, root, stubs, append([]string{"cluster", "sync", "c"}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(record, reached)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			t.Fatal("never reached " + reached)
		}
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	if left, err := os.ReadDir(clusterFolder(t, runtimeDir)); err != nil || len(left) != 1 || left[0].Name() != "build" {
		t.Errorf("left %v, %v", left, err)
	}
	if _, err := os.Stat(filepath.Join(root, "kubernetes", "c", "cluster-vars.yaml")); err != nil {
		t.Errorf("the files were not written: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(record, "seen"))
	return cmd.ProcessState.ExitCode(), string(raw)
}

func TestCtrlCDuringAnApplyReachesTofuOnceAndWaitsForIt(t *testing.T) {
	if code, seen := interrupted(t, "applying", "--apply"); code != 130 || seen != "interrupt\n" {
		t.Errorf("exit %d, tofu saw %q", code, seen)
	}
}

func TestCtrlCDuringAPlayWaitsForAnsibleAndLeavesNoInventory(t *testing.T) {
	record, temp := t.TempDir(), t.TempDir()
	stubs := map[string]string{"ansible-playbook": `trap 'echo interrupt >>` + record + `/seen' INT
touch ` + record + `/playing
i=0; while [ $i -lt 10 ]; do sleep 0.1; i=$((i+1)); done
echo ended >>` + record + `/seen; exit 99`}
	cmd, _ := command(t, project(t), stubs, "host", "configure", "a", "--apply")
	cmd.Env = append(cmd.Env, "TMPDIR="+temp)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(record, "playing")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			t.Fatal("the play never started")
		}
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()

	seen, _ := os.ReadFile(filepath.Join(record, "seen"))
	if code := cmd.ProcessState.ExitCode(); code != 130 || string(seen) != "interrupt\nended\n" {
		t.Errorf("exit %d, ansible-playbook saw %q before autark8s ended", code, seen)
	}
	if left, err := os.ReadDir(temp); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
}

func TestAFailedCommandPrintsAConfigThatReachesNothing(t *testing.T) {
	root := project(t)
	const kubeconfig, talosconfig = "export KUBECONFIG=/dev/null\n", "/dev/null\n"
	for _, c := range []struct {
		args         []string
		prints, says string
	}{
		{[]string{"cluster", "kubeconfig", "gone"}, kubeconfig, "the project has no cluster gone"},
		{[]string{"cluster", "kubeconfig", "gone", "--oidc"}, kubeconfig, "the project has no cluster gone"},
		{[]string{"cluster", "kubeconfig", "c", "--oicd"}, kubeconfig, "unknown flag: --oicd"},
		{[]string{"cluster", "talosconfig", "gone"}, talosconfig, "the project has no cluster gone"},
		{[]string{"cluster", "talosconfig", "c", "--hour", "1"}, talosconfig, "unknown flag: --hour"},
	} {
		cmd, _ := command(t, root, nil, c.args...)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		var exit *exec.ExitError
		if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("%v: %v, want exit 1", c.args, err)
		}
		if stdout.String() != c.prints || !strings.Contains(stderr.String(), c.says) {
			t.Errorf("%v: stdout %q, stderr %q", c.args, stdout.String(), stderr.String())
		}
	}
}

func TestAnUnknownSubcommandOfAGroupIsAnError(t *testing.T) {
	root := t.TempDir()
	for _, c := range []struct {
		args  []string
		group string // the group that refuses nope, or empty for a line that prints help
	}{
		{[]string{"cluster", "nope"}, "autark8s cluster"},
		{[]string{"cluster", "component", "nope"}, "autark8s cluster component"},
		{[]string{"hetzner", "auction", "nope"}, "autark8s hetzner auction"},
		{[]string{"cluster", "--project", root, "nope"}, "autark8s cluster"},
		{[]string{"cluster"}, ""},
		{[]string{"cluster", "nope", "--help"}, ""},
		{[]string{"cluster", "-h", "nope"}, ""},
		{[]string{"help", "cluster", "nope"}, ""},
	} {
		cmd, _ := command(t, root, nil, c.args...)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		var exit *exec.ExitError
		if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code := cmd.ProcessState.ExitCode()
		if c.group == "" {
			if code != 0 || !strings.Contains(stdout.String(), "Usage:") || stderr.String() != "" {
				t.Errorf("%v: exit %d, stdout %q, stderr %q, want help", c.args, code, stdout.String(), stderr.String())
			}
			continue
		}
		want := `autark8s: unknown command "nope" for "` + c.group + `"` + "\n"
		if code != 1 || stdout.String() != "" || stderr.String() != want {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want %q", c.args, code, stdout.String(), stderr.String(), want)
		}
	}
}

// runnable is every command under c that runs, without the program's name.
func runnable(c *cobra.Command) []string {
	var found []string
	if c.Runnable() {
		found = append(found, strings.TrimPrefix(c.CommandPath(), "autark8s "))
	}
	for _, sub := range c.Commands() {
		found = append(found, runnable(sub)...)
	}
	return found
}

func TestTabOffersTheNamesOfTheProject(t *testing.T) {
	root, other, record := t.TempDir(), project(t), filepath.Join(t.TempDir(), "mise-calls")
	write(t, filepath.Join(root, "autark8s.yaml"), "admins: {bob: {}}\n", 0o644)
	write(t, filepath.Join(root, "mise.toml"), "[tools]\ntalosctl = \"1.10.0\"\n", 0o644)
	write(t, filepath.Join(root, "topology", "vswitches", "blue.yaml"), "name: blue\nprovider_id: 1\nclusters: {}\n", 0o644)
	write(t, filepath.Join(root, "tofu", "dns", "state.sops.yaml"), "{}\n", 0o644)
	write(t, filepath.Join(root, "topology", "clusters", "ci.yaml"), "{}\n", 0o644)
	write(t, filepath.Join(root, "topology", "clusters", "production.yaml"), "{}\n", 0o644)
	write(t, filepath.Join(root, "topology", "hosts", "atlas.yaml"), "{}\n", 0o644)
	write(t, filepath.Join(root, "topology", "hosts", "borealis.yaml"), "{}\n", 0o644)
	stubs := map[string]string{"mise": `echo "$@" >>` + record}
	nested := filepath.Join(root, "topology", "clusters")
	// tab asks what a shell asks on Tab, from dir, with line as the words after autark8s and AUTARK8S_PROJECT naming the other project.
	press := func(dir, want, directive string, line ...string) {
		t.Helper()
		cmd, runtimeDir := command(t, "", stubs)
		cmd.Dir, cmd.Args = dir, append([]string{binary, "__complete"}, line...)
		cmd.Env = append(cmd.Env, "AUTARK8S_PROJECT="+other)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		if stdout.String() != want || stderr.String() != "Completion ended with directive: "+directive+"\n" {
			t.Errorf("%v: stdout %q, want %q, stderr %q", line, stdout.String(), want, stderr.String())
		}
		if made, err := os.ReadDir(runtimeDir); err != nil || len(made) != 0 {
			t.Errorf("%v: made %v in the runtime folder, %v", line, made, err)
		}
	}
	tab := func(dir string, line ...string) {
		t.Helper()
		want := ":4\n"
		switch {
		case slices.Contains(line, "--project"):
			want = "c\n" + want
		case dir == nested:
			want = "ci\nproduction\n" + want
		}
		press(dir, want, "ShellCompDirectiveNoFileComp", line...)
	}
	outside := t.TempDir()
	tree := cmd.New("test")
	// taking is every command under the groups that runs and is not excepted.
	taking := func(excepted map[string]string, groups ...[]string) []string {
		t.Helper()
		var found []string
		for _, group := range groups {
			under, _, err := tree.Find(group)
			if err != nil {
				t.Fatal(err)
			}
			for _, command := range runnable(under) {
				if _, ok := excepted[command]; !ok {
					found = append(found, command)
				}
			}
		}
		return found
	}
	// Every other command under cluster must offer the clusters.
	noCluster := map[string]string{"cluster add": "new name", "cluster snapshot decrypt": "file"}
	takingACluster := taking(noCluster, []string{"cluster"})
	for _, known := range []string{"talosconfig", "runtime-folder", "kubeconfig", "tofu", "sync", "upgrade", "bootstrap", "patch add", "prove public-reply", "component add"} {
		if !slices.Contains(takingACluster, "cluster "+known) {
			t.Errorf("cluster %s is not among the commands that take a cluster: %q", known, takingACluster)
		}
	}
	for _, command := range takingACluster {
		line := append(strings.Fields(command), "")
		tab(nested, line...)
		tab(nested, append([]string{"--project", other}, line...)...)
		tab(outside, line...)
	}
	// The argument after the cluster is a component, offered with its summary.
	components, _ := command(t, "", stubs)
	components.Dir, components.Args = nested, []string{binary, "__complete", "cluster", "component", "add", "ci", ""}
	zot, _ := component.Find("app:zot")
	if out, err := components.Output(); err != nil || !strings.Contains(string(out), "\napp:zot\t"+zot.Summary+"\n") {
		t.Errorf("app:zot is not offered with its summary: %q, %v", out, err)
	}
	// Every other command under host and hetzner host must offer the hosts.
	noHost := map[string]string{
		"host add":          "new name",
		"host capacity":     "no argument",
		"hetzner host list": "no argument",
		"hetzner host name": "no argument",
	}
	takingAHost := taking(noHost, []string{"host"}, []string{"hetzner", "host"})
	for _, known := range []string{"host install", "host configure", "host update", "host reboot", "host wipe", "host unlock", "host passphrase", "host pull", "host prove mirror", "hetzner host status", "hetzner host rescue", "hetzner host reset"} {
		if !slices.Contains(takingAHost, known) {
			t.Errorf("%s is not among the commands that take a host: %q", known, takingAHost)
		}
	}
	for _, command := range takingAHost {
		press(nested, "atlas\nborealis\n:4\n", "ShellCompDirectiveNoFileComp", append(strings.Fields(command), "")...)
	}
	press(nested, "ci\nproduction\n:4\n", "ShellCompDirectiveNoFileComp", "vswitch", "add", "ingress", "--cluster", "")
	press(nested, "atlas\nborealis\n:4\n", "ShellCompDirectiveNoFileComp", "cluster", "add", "mon", "--host", "")
	for _, command := range []string{"status", "sync", "delete"} {
		press(nested, "blue\n:4\n", "ShellCompDirectiveNoFileComp", "hetzner", "vswitch", command, "")
	}
	write(t, filepath.Join(root, "topology", "vswitches", "red.yaml"), "name: red\nclusters: {ci: {addresses: [{ip: 192.0.2.2, prefix: 32}]}}\n", 0o644)
	for _, command := range []string{"add", "remove"} {
		press(nested, "red\n:4\n", "ShellCompDirectiveNoFileComp", "vswitch", "address", command, "")
		press(nested, "ci\n:4\n", "ShellCompDirectiveNoFileComp", "vswitch", "address", command, "red", "")
	}
	press(nested, ":4\n", "ShellCompDirectiveNoFileComp", "vswitch", "address", "add", "red", "ci", "")
	press(nested, "192.0.2.2/32\n:4\n", "ShellCompDirectiveNoFileComp", "vswitch", "address", "remove", "red", "ci", "")
	press(nested, "bob\n:4\n", "ShellCompDirectiveNoFileComp", "admin", "remove", "")
	press(nested, "dns\n:4\n", "ShellCompDirectiveNoFileComp", "tofu", "")
	press(nested, ":0\n", "ShellCompDirectiveDefault", "host", "configure", "atlas", "--", "")
	press(nested, ":0\n", "ShellCompDirectiveDefault", "cluster", "tofu", "--", "")
	if calls, err := os.ReadFile(record); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("mise was run: %q, %v", calls, err)
	}
}
