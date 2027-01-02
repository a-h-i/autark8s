// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/base64"
	"encoding/json"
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

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// traced runs the sync with --trace, and returns the trace and what the sync printed.
func (p skewProject) traced(t *testing.T, args ...string) (trace, out string, err error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "sync.trace")
	out, err = p.sync(t, noTerminal(), append([]string{"--trace", file}, args...)...)
	raw, unread := os.ReadFile(file)
	if unread != nil {
		t.Fatal(unread)
	}
	return string(raw), out, err
}

// inOrder holds that each pattern matches a line after the one that the pattern before it matched.
func inOrder(t *testing.T, text string, patterns ...string) {
	t.Helper()
	lines := strings.Split(text, "\n")
	for _, pattern := range patterns {
		at := slices.IndexFunc(lines, regexp.MustCompile(pattern).MatchString)
		if at < 0 {
			t.Fatalf("nothing matches %q after the line before it, in:\n%s", pattern, text)
		}
		lines = lines[at+1:]
	}
}

const at = `^\d\d:\d\d:\d\d\.\d{3}  `

// Scenario 6, a sync that ends well.
func TestATraceTellsWhatASyncReadPlannedAndRan(t *testing.T) {
	p, _ := everythingProject(t)
	p.silence(cp3)
	p.write(t, "dns/main.sops.yaml", "{}\n")
	trace, out, err := p.traced(t, "--apply")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	contains(t, out, "read it before you send it\n")
	inOrder(t, trace,
		`^autark8s test, cluster sync, \d{4}-\d\d-\d\d, times in UTC$`,
		at+`cluster ci$`,
		at+`command \d+: autark8s-dns-fake version$`,
		at+`command \d+ ended: exit status 0, after [\d.]+m?s$`,
		at+`files that would change:$`,
		`^    change kubernetes/ci/cluster-vars\.yaml$`,
		at+`command \d+: autark8s-dns-fake records-list$`,
		at+`command \d+: tofu -chdir=<project>/tofu/clusters/ci plan -input=false -detailed-exitcode -out=…/plan -json-into=…/plan\.log$`,
		at+`command \d+ ended: exit status 2, after `,
		at+`command \d+: talosctl --talosconfig …/talosconfig --nodes 10\.32\.1\.\d+ get machineconfig v1alpha1 --output yaml$`,
		at+`read:$`,
		`^    the file says Kubernetes v1\.37\.4$`,
		`^    small-cp-1 runs kubelet v1\.36\.8, API server v1\.36\.8, controller manager v1\.36\.8, scheduler v1\.36\.8$`,
		`^    small-worker-1 runs kubelet v1\.36\.8$`,
		`^    small-cp-3 \(10\.32\.1\.\d+\) gave no version$`,
		`^    OpenTofu changes the config of small-cp-1, small-cp-2, small-cp-3, small-worker-1$`,
		`^    has changes: DNS, files, OpenTofu's plan$`,
		at+`plan:$`,
		`^     1\. etcd snapshot, saved encrypted in the current folder$`,
		`^     2\. Kubernetes v1\.36\.8 -> v1\.37\.4`,
		`^     5\. Machines +after 2, 3$`,
		at+`asked: upgrade ci to Kubernetes v1\.37\.4 and then make these changes\? yes, by --apply$`,
		at+`step snapshot: running$`,
		at+`command \d+: talosctl --talosconfig …/talosconfig-etcd-backup --nodes 10\.32\.1\.10 etcd snapshot …/snapshot$`,
		at+`step snapshot: done$`,
		at+`step kubernetes: running$`,
		at+`command \d+: talosctl --talosconfig …/talosconfig upgrade-k8s --nodes 127\.0\.0\.1 --to v1\.37\.4$`,
		at+`worked out after the upgrade, not read again:$`,
		`^    small-cp-1 runs kubelet v1\.37\.4, `,
		at+`step kubernetes: done$`,
		at+`step dns: running$`,
		at+`command \d+: autark8s-dns-fake records-apply$`,
		at+`step dns: done$`,
		at+`step files: done$`,
		at+`step vms: running$`,
		at+`command \d+: tofu -chdir=<project>/tofu/clusters/ci apply -input=false …/plan$`,
		at+`step vms: done$`,
		at+`sync ended well$`)
	for line := range strings.Lines(trace) {
		if strings.Contains(line, "not shown") && !strings.Contains(line, ": findmnt ") {
			t.Errorf("an argument of sync's own is not known: %s", line)
		}
	}
}

// Scenario 6, a sync that fails.
func TestATraceSaysWhyAStepFailedAndWhatWasNotStarted(t *testing.T) {
	p, _ := everythingProject(t)
	p.cluster().replay(t, "upgrade", "interrupted-at-a-kubelet")
	p.cluster().unhealthyEtcd(t, "10.32.1.12")
	p.cluster().notReady(t, "small-worker-1")
	trace, _, err := p.traced(t, "--apply")
	if err == nil {
		t.Fatal("it passed")
	}
	health := []string{at + `health of etcd and the nodes:$`,
		`^    etcd on small-cp-1 \(10\.32\.1\.10\): healthy$`,
		`^    etcd on small-cp-2 \(10\.32\.1\.12\): not healthy$`,
		`^    etcd on small-cp-3 \(10\.32\.1\.13\): healthy$`,
		`^    small-cp-1 \(10\.32\.1\.10\): Ready, kubelet v1\.\d+\.\d+$`,
		`^    small-worker-1 \(10\.32\.1\.11\): not Ready, kubelet v1\.\d+\.\d+$`}
	inOrder(t, trace, slices.Concat([]string{at + `plan:$`}, health, []string{
		at + `command \d+: talosctl .* upgrade-k8s --nodes 127\.0\.0\.1 --to v1\.37\.4$`,
		at + `command \d+ ended: exit status 1, after `,
		at + `the upgrade had finished, on each node:$`,
		`^    small-cp-1 \(10\.32\.1\.10\): kube-apiserver, kube-controller-manager, kube-scheduler, kubelet$`,
		`^    small-worker-1 \(10\.32\.1\.11\): nothing$`,
	}, health)...)
	inOrder(t, trace,
		at+`step kubernetes: failed: talosctl upgrade-k8s failed with exit status 1`,
		at+`step dns: done$`, at+`step files: done$`, at+`step vms: held$`,
		at+`sync ended: talosctl upgrade-k8s failed with exit status 1`)
}

// A sync that crashes does not say that it ended well, nor what it crashed with, which can hold data.
func TestATraceSaysThatASyncCrashed(t *testing.T) {
	p, _ := everythingProject(t)
	file := filepath.Join(t.TempDir(), "sync.trace")
	cmd := NewWith("test", nil)
	cmd.SetOut(crashing{})
	cmd.SetErr(io.Discard)
	cmd.SetIn(noTerminal())
	cmd.SetArgs([]string{"--project", p.root, "cluster", "sync", "ci", "--trace", file})
	var crash any
	func() {
		defer func() { crash = recover() }()
		_ = cmd.ExecuteContext(t.Context())
	}()
	if crash != any(crashing{}) {
		t.Fatalf("the crash does not go on: %v", crash)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, string(raw), at+`cluster ci$`, at+`sync ended: the sync crashed$`)
	if strings.Contains(string(raw), "ended well") || strings.Contains(string(raw), "s3cret") {
		t.Errorf("the trace is\n%s", raw)
	}
}

// crashing is an output that panics with itself on the first write.
type crashing struct{}

func (c crashing) Write([]byte) (int, error) { panic(c) }
func (crashing) String() string              { return "s3cret" }

// A file that could not be begun is not left in the way of the next try.
func TestATraceThatCannotBeBegunLeavesNoFile(t *testing.T) {
	p := newSyncProject(t, noDisk)
	file := filepath.Join(t.TempDir(), "sync.trace")
	out, err := exec.Command("sh", "-c", "ulimit -f 0; exec \"$@\" 2>&1 | cat", "sh", builtCLI(t), "--project", p.root, "cluster", "sync", "ci", "--trace", file).Output()
	if err != nil || !strings.Contains(string(out), "--trace: write "+file+": file too large") {
		t.Errorf("%v: %s", err, out)
	}
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Errorf("it left the file: %v", err)
	}
}

// Scenario 6, a sync that fails before it has a plan: what it knew by then is there, and nobody is said to have answered.
func TestATraceHasWhatWasReadUntilASyncStopped(t *testing.T) {
	p, _ := everythingProject(t)
	p.answer(t, "init", "1")
	trace, _, err := p.traced(t, "--apply")
	if err == nil {
		t.Fatal("it passed")
	}
	inOrder(t, trace, at+`files that would change:$`, `^    change kubernetes/ci/cluster-vars\.yaml$`, at+`sync ended: tofu init: `)
}

func TestATraceSaysWhatCameOfTheQuestion(t *testing.T) {
	t.Run("without a terminal", func(t *testing.T) {
		p, _ := everythingProject(t)
		trace, _, err := p.traced(t)
		if err != nil {
			t.Fatal(err)
		}
		inOrder(t, trace, at+`asked: .*\? not asked, without a terminal or --apply$`, at+`sync ended well$`)
	})
	for answer, want := range map[string]string{"y": "yes", "n": "no"} {
		t.Run(want, func(t *testing.T) {
			p, _ := everythingProject(t)
			file := filepath.Join(t.TempDir(), "sync.trace")
			if out, err := p.sync(t, interact.AsTerminal(strings.NewReader(answer+"\n")), "--trace", file); err != nil {
				t.Fatalf("%v:\n%s", err, out)
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			inOrder(t, string(raw), at+`asked: .*\? `+want+`$`)
		})
	}
}

// Every start of a process is in the trace: each stub of a tool notes that it ran.
func TestATraceMissesNoCommand(t *testing.T) {
	p, fake := everythingProject(t)
	p.write(t, "mise.toml", "")
	ran := filepath.Join(t.TempDir(), "ran")
	tools := []string{"mise", "sops", "findmnt", "tofu", "talosctl", "kubectl", "autark8s-dns-fake"}
	for _, name := range tools {
		real, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		stubTool(t, name, "#!/bin/sh\necho "+name+" >>"+ran+"\nexec '"+real+"' \"$@\"\n")
	}
	trace, out, err := p.traced(t, "--apply")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	raw, err := os.ReadFile(ran)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields(string(raw))
	var got []string
	for _, m := range regexp.MustCompile(`(?m)  command \d+: (\S+)`).FindAllStringSubmatch(trace, -1) {
		got = append(got, m[1])
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the trace has\n%v\nand there ran\n%v", got, want)
	}
	for _, name := range tools {
		if !slices.Contains(got, name) {
			t.Errorf("no %s ran, so this test shows nothing of it", name)
		}
	}
	if len(fake.Read(t).Log) == 0 {
		t.Error("the driver did nothing")
	}
}

// Scenario 6: only its owner reads the file, and a path that can't be a new file is refused before anything is read.
func TestATraceIsItsOwnersAloneAndNeverReplacesAFile(t *testing.T) {
	p := newSyncProject(t, noDisk)
	file := filepath.Join(t.TempDir(), "sync.trace")
	if out, err := p.sync(t, noTerminal(), "--trace", file); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info, err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), link); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(file)
	for name, c := range map[string]struct{ path, want string }{
		"a file that exists": {file, "file exists"},
		"a link":             {link, "file exists"},
		"no such folder":     {filepath.Join(t.TempDir(), "none", "sync.trace"), "no such file or directory"},
		"an empty path":      {"", "no such file or directory"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := p.sync(t, noTerminal(), "--trace", c.path)
			if err == nil || !strings.HasPrefix(err.Error(), "--trace: ") || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v", err)
			}
			if calls := p.allCalls(t); len(calls) > 0 || out != "" {
				t.Errorf("it ran %v and said %q", calls, out)
			}
		})
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Error("the file that exists changed")
	}
}

// Scenario 6: a sync that is killed leaves what it had.
func TestATraceOfAKilledSyncHasWhatRan(t *testing.T) {
	p := behindAMinor(t)
	ready, file := filepath.Join(p.answers, "ready"), filepath.Join(t.TempDir(), "sync.trace")
	p.cluster().script(t, "upgrade", ": >"+ready+"\nexec sleep 60\n")
	cmd := exec.Command(builtCLI(t), "--project", p.root, "cluster", "sync", "ci", "--apply", "--trace", file)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// The group has the talosctl that the killed sync leaves.
	kill := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	defer kill()
	for begun := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Since(begun) > time.Minute {
			t.Fatal("the upgrade did not start")
		}
	}
	kill()
	_ = cmd.Wait()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	inOrder(t, string(raw), at+`plan:$`, at+`step kubernetes: running$`)
	if last := lines[len(lines)-1]; !regexp.MustCompile(at + `command \d+: talosctl .* upgrade-k8s `).MatchString(last) {
		t.Errorf("it ends in %q", last)
	}
}

func TestTraceGoesWithNeitherCheckNorFilesOnly(t *testing.T) {
	p := newSyncProject(t, noDisk)
	file := filepath.Join(t.TempDir(), "sync.trace")
	for _, flag := range []string{"--check", "--files-only"} {
		if out, err := p.sync(t, noTerminal(), flag, "--trace", file); err == nil || !strings.Contains(err.Error(), "none of the others can be") {
			t.Errorf("%s: %v:\n%s", flag, err, out)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("it made the file: %v", err)
	}
}

// secretProject is a project with every kind of change, with a known secret in each place where one can reach a sync: its files,
// its environment, the folders it runs in, and what each tool prints on both streams.
func secretProject(t *testing.T) (p skewProject, known map[string]string) {
	t.Helper()
	p, _ = everythingProject(t)
	known = map[string]string{"the DNS credential": dnstest.Credential, "the nodes' machine config": held}
	secret := func(where string) string {
		known[where] = "s3cret-" + strings.NewReplacer(" ", "-", "'", "").Replace(where) + "-4711"
		return known[where]
	}
	t.Setenv("SOPS_AGE_KEY", secret("the age key"))
	t.Setenv("HCLOUD_TOKEN", secret("a provider's token"))

	p.runtimeDir = filepath.Join(t.TempDir(), secret("the runtime folder's path"))
	root := filepath.Join(t.TempDir(), secret("the project's path"))
	if err := errors.Join(os.Mkdir(p.runtimeDir, 0o700), os.Rename(p.root, root)); err != nil {
		t.Fatal(err)
	}
	p.root = root
	t.Setenv("XDG_RUNTIME_DIR", p.runtimeDir)

	talosCA := tooltest.TalosCA(t)
	for _, file := range regexp.MustCompile(`cat '([^']+)'`).FindAllStringSubmatch(talosCA, -1) {
		raw, err := os.ReadFile(file[1])
		if err != nil {
			t.Fatal(err)
		}
		known["the Talos CA's "+filepath.Base(file[1])] = string(raw)
	}
	p.write(t, "dns/main.sops.yaml", "{}\n")
	p.write(t, "tofu/clusters/ci/backend.sops.yaml", "{}\n")
	stubTool(t, "sops", `#!/bin/sh
echo "`+secret("what sops says")+`" >&2
[ ! -e `+p.answers+`/sops-fails ] || exit 1
case "$*" in
*json*) printf '{"token":"`+dnstest.Credential+`"}' ;;
`+talosCA+`
*passphrase*) printf '`+secret("the state's passphrase")+`' ;;
*secret_access_key*) printf '`+secret("the state's secret key")+`' ;;
*access_key_id*) printf '`+secret("the state's key ID")+`' ;;
*) printf eA== ;;
esac
`)
	p.write(t, "mise.toml", "[env]\nTOKEN = '"+secret("mise.toml")+"'\n")
	stubTool(t, "mise", `#!/bin/sh
echo "`+secret("what mise says")+`" >&2
[ ! -e `+p.answers+`/mise-fails ] || exit 1
printf '{"PATH":"%s","TOKEN":"`+secret("what mise gives")+`"}' "$PATH"
`)
	driver, err := exec.LookPath("autark8s-dns-fake")
	if err != nil {
		t.Fatal(err)
	}
	stubTool(t, "autark8s-dns-fake", `#!/bin/sh
echo "`+secret("what a driver logs")+`" >&2
if [ "$1" = records-apply ] && [ -e `+p.answers+`/driver-fails ]; then
	printf '{"code":"%s","message":"`+secret("a driver's error")+`"}' "$(cat `+p.answers+`/driver-fails)"
	exit 1
fi
exec `+driver+` "$@"
`)
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatal(err)
	}
	stubTool(t, "tofu", `#!/bin/sh
[ "$2" = show ] || echo "`+secret("what tofu prints")+`"
echo "`+secret("what tofu says")+`" >&2
exec `+tofu+` "$@"
`)
	p.answer(t, "log.json", `{"diagnostic":{"severity":"warning","summary":"`+secret("a warning of tofu")+`"}}`+"\n")
	u := p.cluster()
	for _, name := range []string{"dry", "upgrade"} {
		u.script(t, name, "echo '"+secret("what talosctl prints in "+name)+"'\necho '"+secret("what talosctl says in "+name)+"' >&2\n"+p.stubbed(t, name))
	}
	services := strings.Replace(testdata(t, "talosctl-get-services.yaml"), "id: apid", "id: "+secret("a service that the health check reads"), 1)
	u.etcd(t, "10.32.1.12", u.output(t, "services.out", services, 1)+"echo '"+secret("what talosctl says of a service")+"' >&2\n")
	u.etcd(t, "10.32.1.13", "echo '"+secret("what a failing health check prints")+"' | tee /dev/stderr\nexit 1\n")
	u.nodes(t, withAnotherNode(t, secret("the name of a node that is not in the file"), secret("its address")))
	return p, known
}

// withAnotherNode is the list of nodes that kubectl prints with one more, like the first but for its name and address.
func withAnotherNode(t *testing.T, name, address string) string {
	t.Helper()
	var list map[string]any
	if err := json.Unmarshal([]byte(testdata(t, "kubectl-get-nodes.json")), &list); err != nil {
		t.Fatal(err)
	}
	items := list["items"].([]any)
	raw, err := json.Marshal(items[0])
	if err != nil {
		t.Fatal(err)
	}
	var another map[string]any
	if err := json.Unmarshal(raw, &another); err != nil {
		t.Fatal(err)
	}
	another["metadata"].(map[string]any)["name"] = name
	status := another["status"].(map[string]any)
	status["addresses"] = []any{map[string]any{"type": "InternalIP", "address": address}}
	for _, c := range status["conditions"].([]any) {
		if condition := c.(map[string]any); condition["type"] == "Ready" {
			condition["status"] = "False"
		}
	}
	list["items"] = append(items, another)
	out, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// holdsNone holds that the text has none of the secrets, as they are or in base64.
func holdsNone(t *testing.T, text string, known map[string]string) {
	t.Helper()
	for where, value := range known {
		for how, form := range map[string]string{"": value, " in base64": base64.StdEncoding.EncodeToString([]byte(value))} {
			if strings.Contains(text, form) {
				t.Errorf("the trace holds %s%s:\n%s", where, how, text)
			}
		}
	}
}

// Scenario 7, of an upgrade that stops: what it finished is read from what talosctl prints.
func TestATraceHoldsNoSecretOfWhatAnUpgradeFinished(t *testing.T) {
	p, known := secretProject(t)
	known["a component"], known["a node's address"], known["a kubelet's version"] = "scret-component", "s3cret-address", "v1.37.4-s3cret"
	u := p.cluster()
	u.script(t, "upgrade", `echo 'updating "kubelet" to version "1.37.4"'
echo ' < "10.32.1.11": successfully updated'
echo ' < "s3cret-address": successfully updated'
echo 'updating "scret-component" to version "1.37.4"'
echo ' < "10.32.1.11": successfully updated'
exit 1
`)
	u.nodes(t, strings.Replace(testdata(t, "kubectl-get-nodes.json"), `"v1.37.4"`, `"v1.37.4-s3cret"`, 1))
	trace, out, err := p.traced(t, "--apply")
	if err == nil {
		t.Fatal("it passed")
	}
	contains(t, out, "small-worker-1 (10.32.1.11): kubelet, scret-component\n", "  s3cret-address: kubelet\n")
	inOrder(t, trace, `^    small-cp-1 \(10\.32\.1\.10\): .*Ready, kubelet \(not shown\)$`,
		at+`the upgrade had finished, on each node:$`,
		`^    small-worker-1 \(10\.32\.1\.11\): kubelet, \(not shown\)$`,
		`^    a node that is not in the cluster's file \(not shown\): kubelet$`)
	holdsNone(t, trace, known)
}

// Scenario 7.
func TestATraceHoldsNoSecret(t *testing.T) {
	t.Run("of a sync that ends well", func(t *testing.T) {
		p, known := secretProject(t)
		trace, out, err := p.traced(t, "--apply", "--verbose")
		if err != nil {
			t.Fatalf("%v:\n%s", err, out)
		}
		contains(t, out, known["what tofu prints"], known["what talosctl prints in upgrade"], known["the name of a node that is not in the file"])
		inOrder(t, trace, at+`plan:$`, at+`health of etcd and the nodes:$`, `^    etcd on small-cp-2 .*: healthy$`, `^    etcd on small-cp-3 .*: not read: talosctl failed$`,
			`^    a node that is not in the cluster's file \(not shown\): not Ready, kubelet v1\.`)
		inOrder(t, trace, at+`step vms: done$`, at+`sync ended well$`)
		holdsNone(t, trace, known)
	})
	for name, c := range map[string]struct {
		fails, how string
		// quotes is the secret that the error shown holds, and says what the trace has in its place.
		quotes, says string
	}{
		"of a mise that fails":      {"mise-fails", "", "what mise says", `sync ended: mise env in <project>: exit status 1 \(what it quotes is left out\)$`},
		"of a sops that fails":      {"sops-fails", "", "what sops says", `sync ended: decrypt dns/main\.sops\.yaml: sops: exit status 1 \(what it quotes is left out\)$`},
		"of a tofu init that fails": {"init", "1", "what tofu says", `sync ended: tofu init: exit status 1 \(what it quotes is left out\)$`},
		"of a tofu show that fails": {"show", "1", "what tofu says", `sync ended: reading the plan: tofu: exit status 1 \(what it quotes is left out\)$`},
		"of a driver that fails": {"driver-fails", "permission-denied", "a driver's error",
			`step dns: failed: autark8s-dns-fake records-apply .* at main: permission-denied \(what it quotes is left out\)$`},
		"of a driver whose error code is a secret": {"driver-fails", "s3cret-as-a-code", "a driver's error",
			`step dns: failed: autark8s-dns-fake records-apply .* at main: an unknown error \(what it quotes is left out\)$`},
		"of a talosctl that takes too long": {"upgrade", "echo 'updating \"kubelet\" to version \"1.37.4\"'\necho ' > \"10.32.1.11\": starting update'\n" +
			"echo ' > \"10.32.1.11\": s3cret-of-a-wait'\nexec sleep 60\n", "a wait",
			`step kubernetes: failed: the upgrade of ci was stopped: kubelet on small-worker-1 \(10\.32\.1\.11\) took more than 1s \(what it quotes is left out\)$`},
	} {
		t.Run(name, func(t *testing.T) {
			p, known := secretProject(t)
			known["an error code"], known["a wait"] = "s3cret-as-a-code", "s3cret-of-a-wait"
			upgrade.Limit = time.Second
			p.answer(t, c.fails, c.how)
			trace, out, err := p.traced(t, "--apply")
			if err == nil || !strings.Contains(err.Error(), known[c.quotes]) {
				t.Fatalf("the error shown does not quote the secret, so this shows nothing: %v:\n%s", err, out)
			}
			inOrder(t, trace, at+c.says)
			holdsNone(t, trace, known)
		})
	}
}
