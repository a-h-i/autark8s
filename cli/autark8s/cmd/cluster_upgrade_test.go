// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// recorded is one run of talosctl in the recording.
type recorded struct {
	Exit           int
	Stdout, Stderr string
}

func recording(t *testing.T, name string) recorded {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(commandFolder, "..", "..", "internal", "upgrade", "testdata", "talosctl-upgrade-k8s.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct{ Runs map[string]recorded }
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	run, found := file.Runs[name]
	if !found {
		t.Fatalf("the recording has no run %s", name)
	}
	return run
}

// upgradeProject is a project with the cluster small, and a talosctl that runs answers/dry and answers/upgrade and records each
// upgrade-k8s in answers/calls and its process in answers/pid. Its reads of the cluster answer as a healthy one.
type upgradeProject struct {
	root, answers string
}

func newUpgradeProject(t *testing.T) upgradeProject {
	t.Helper()
	p := upgradeProject{t.TempDir(), t.TempDir()}
	tooltest.RuntimeDir(t)
	stubTool(t, "sops", "#!/bin/sh\ncase \"$*\" in "+tooltest.TalosCA(t)+" *) exit 1 ;; esac\n")
	stubTool(t, "talosctl", `#!/bin/sh
talosconfig=$2
case " $* " in
`+p.etcdCommands()+`esac
shift 2
case "$*" in
*"get services"*) . `+p.answers+`/services-$2; exit ;;
kubeconfig*) . `+p.answers+`/kubeconfig; exit ;;
esac
echo "$*" >>`+p.answers+`/calls
echo $$ >`+p.answers+`/pid
case "$*" in *--dry-run*) . `+p.answers+`/dry ;; *) . `+p.answers+`/upgrade ;; esac
`)
	stubTool(t, "kubectl", "#!/bin/sh\n. "+p.answers+"/nodes\n")
	node := func(name, host, octet string) string {
		return "      " + name + ": { host: " + host + ", storage_pool: vms, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, system_disk_gib: 10, ip_last_octet: " + octet + " }\n"
	}
	writeFile(t, filepath.Join(p.root, "topology/clusters/small.yaml"),
		"name: small\nid: 1\napi_hostname: api.small.example.com\nkubernetes_version: v1.37.4\nhosts: [a, b, c]\nrequirements: { data: internal }\ntalos_version: v1.15.0\nextensions: []\nnode_pools:\n"+
			"  controlplane:\n    role: controlplane\n    nodes:\n"+node("small-cp-1", "a", "10")+node("small-cp-2", "b", "12")+node("small-cp-3", "c", "13")+
			"  workers:\n    role: worker\n    nodes:\n"+node("small-worker-1", "a", "11"))
	writeFile(t, filepath.Join(p.root, "talos/small/secrets.sops.yaml"), "{}\n")
	writeFile(t, filepath.Join(p.root, "autark8s.yaml"), "repo: { url: \"ssh://git@github.com/o/p\" }\n"+snapshotAdmin)
	t.Cleanup(func() { upgrade.Limit, clusterhealth.AnswerLimit = 10*time.Minute, 20*time.Second })
	p.serve(t)
	p.replay(t, "dry", "dry-run")
	p.replay(t, "upgrade", "upgrade")
	return p
}

func (p upgradeProject) script(t *testing.T, which, text string) {
	t.Helper()
	writeFile(t, filepath.Join(p.answers, which), text)
}

// output is a shell command that prints text on stream 1 or 2.
func (p upgradeProject) output(t *testing.T, name, text string, stream int) string {
	t.Helper()
	path := filepath.Join(p.answers, name)
	writeFile(t, path, text)
	return "cat " + path + " >&" + strconv.Itoa(stream) + "\n"
}

// replay makes the talosctl of the run which, dry or upgrade, print the recorded run and exit as it did.
func (p upgradeProject) replay(t *testing.T, which, run string) {
	t.Helper()
	r := recording(t, run)
	p.script(t, which, p.output(t, which+".out", r.Stdout, 1)+p.output(t, which+".err", r.Stderr, 2)+"exit "+strconv.Itoa(r.Exit)+"\n")
}

// lose makes the node at address gone: an upgrade-k8s that takes its kubeconfig from it fails, as from --nodes or else the talosconfig.
func (p upgradeProject) lose(t *testing.T, address string) {
	t.Helper()
	for _, which := range []string{"dry", "upgrade"} {
		script, err := os.ReadFile(filepath.Join(p.answers, which))
		if err != nil {
			t.Fatal(err)
		}
		p.script(t, which, `node=$(grep -A1 'nodes:' "$talosconfig" | tail -n 1 | tr -d ' -')
previous=
for arg; do [ "$previous" != --nodes ] || node=$arg; previous=$arg; done
[ "$node" != `+address+` ] || { echo "rpc error: connection to `+address+` refused" >&2; exit 1; }
`+string(script))
	}
}

// cut is the recorded standard output of run up to and with its nth line that holds mark.
func cut(t *testing.T, run, mark string, nth int) string {
	t.Helper()
	var kept strings.Builder
	for _, line := range strings.SplitAfter(recording(t, run).Stdout, "\n") {
		kept.WriteString(line)
		if strings.Contains(line, mark) {
			if nth--; nth == 0 {
				return kept.String()
			}
		}
	}
	t.Fatalf("the run %s has no such line: %s", run, mark)
	return ""
}

// hang makes the talosctl of which print the recorded run up to a line and then stay, printing nothing more.
func (p upgradeProject) hang(t *testing.T, which, run, mark string, nth int) {
	t.Helper()
	text := ""
	if mark != "" {
		text = cut(t, run, mark, nth)
	}
	p.script(t, which, p.output(t, which+".out", text, 1)+"exec sleep 60\n")
}

func (p upgradeProject) upgrade(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	return p.upgradeContext(t.Context(), in, args...)
}

func (p upgradeProject) upgradeContext(ctx context.Context, in io.Reader, args ...string) (string, error) {
	os.Remove(filepath.Join(p.answers, "calls"))
	return runContext(ctx, in, append([]string{"--project", p.root, "cluster", "upgrade", "small"}, args...)...)
}

func (p upgradeProject) calls(t *testing.T) []string {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(p.answers, "calls"))
	if len(raw) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

// gone fails the test when the talosctl of the last run still runs.
func (p upgradeProject) gone(t *testing.T) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(p.answers, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("talosctl %d still runs (%v)", pid, err)
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

const (
	dryCall     = "upgrade-k8s --nodes 127.0.0.1 --to v1.37.4 --dry-run"
	upgradeCall = "upgrade-k8s --nodes 127.0.0.1 --to v1.37.4"
	unchanged   = "small's Kubernetes version is unchanged"
)

func holds(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

func TestUpgradeShowsTheDryRunAndChangesNothingWithoutAYes(t *testing.T) {
	for name, c := range map[string]struct {
		in   io.Reader
		want string
	}{
		"a no":        {interact.AsTerminal(strings.NewReader("n\n")), "upgrade small to Kubernetes v1.37.4? [y/N] " + unchanged},
		"no terminal": {noTerminal(), "dry run: " + unchanged + "; pass --apply to make the change"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newUpgradeProject(t)
			out, err := p.upgrade(t, c.in)
			if err != nil {
				t.Fatal(err)
			}
			holds(t, out, "update kubelet: 1.37.3 -> 1.37.4", c.want)
			if got := p.calls(t); !slices.Equal(got, []string{dryCall}) {
				t.Errorf("talosctl ran %q", got)
			}
		})
	}
}

func TestUpgradeRunsTheDryRunThenTheUpgradeAndNamesSync(t *testing.T) {
	for name, c := range map[string]struct {
		in   io.Reader
		args []string
	}{
		"a yes": {interact.AsTerminal(strings.NewReader("y\n")), nil},
		"apply": {noTerminal(), []string{"--apply"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newUpgradeProject(t)
			out, err := p.upgrade(t, c.in, c.args...)
			if err != nil {
				t.Fatal(err)
			}
			if got := p.calls(t); !slices.Equal(got, []string{dryCall, "snapshot", upgradeCall}) {
				t.Errorf("talosctl ran %q", got)
			}
			holds(t, out, "skipped in dry-run", `"10.32.1.11": successfully updated`)
			if last := "upgraded small to Kubernetes v1.37.4: run `autark8s cluster sync small` next\n"; !strings.HasSuffix(out, last) {
				t.Errorf("the last line is not %q in:\n%s", last, out)
			}
		})
	}
}

func TestUpgradeShowsWhyTheDryRunFailedAndUpgradesNothing(t *testing.T) {
	for name, reason := range map[string]string{
		"skipped-minor": "unsupported upgrade path 1.37->1.39",
		"lower-minor":   "unsupported upgrade path 1.37->1.36",
	} {
		for how, args := range map[string][]string{"in a terminal": nil, "with --apply": {"--apply"}} {
			t.Run(name+" "+how, func(t *testing.T) {
				p := newUpgradeProject(t)
				p.replay(t, "dry", name)
				out, err := p.upgrade(t, interact.AsTerminal(strings.NewReader("y\n")), args...)
				if err == nil || err.Error() != "talosctl upgrade-k8s failed with exit status 1: what it said was printed, and is not repeated here; no version changed" {
					t.Errorf("got %v", err)
				}
				holds(t, out, reason)
				if strings.Contains(out, "[y/N]") {
					t.Errorf("it asked:\n%s", out)
				}
				if got := p.calls(t); !slices.Equal(got, []string{dryCall}) {
					t.Errorf("talosctl ran %q", got)
				}
			})
		}
	}
}

func TestUpgradeStopsATalosctlWhoseStepsItCannotRead(t *testing.T) {
	for how, args := range map[string][]string{"in a terminal": nil, "with --apply": {"--apply"}} {
		t.Run(how, func(t *testing.T) {
			p := newUpgradeProject(t)
			p.script(t, "dry", "echo 'upgrading node 10.32.1.10 kubelet'\necho done\n")
			out, err := p.upgrade(t, interact.AsTerminal(strings.NewReader("y\n")), args...)
			if err == nil || !strings.Contains(err.Error(), "can't follow this talosctl's steps") {
				t.Errorf("got %v", err)
			}
			holds(t, out, "upgrading node 10.32.1.10 kubelet")
			if strings.Contains(out, "[y/N]") {
				t.Errorf("it asked:\n%s", out)
			}
			if got := p.calls(t); !slices.Equal(got, []string{dryCall}) {
				t.Errorf("talosctl ran %q", got)
			}
		})
	}
}

func TestUpgradeStopsAStepThatTakesTooLongAndListsWhatIsDone(t *testing.T) {
	p := newUpgradeProject(t)
	upgrade.Limit = time.Second
	p.hang(t, "upgrade", "upgrade", "waiting for kubelet restart", 2)
	out, err := p.upgrade(t, noTerminal(), "--apply")
	want := "the upgrade of small was stopped: kubelet on small-cp-2 (10.32.1.12) took more than 1s: the last talosctl said of it was \"waiting for kubelet restart\""
	if err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
	holds(t, out, "this run finished, on each node:\n"+
		"  small-cp-1 (10.32.1.10): kube-apiserver, kube-controller-manager, kube-scheduler, kubelet\n"+
		"  small-cp-2 (10.32.1.12): kube-apiserver, kube-controller-manager, kube-scheduler\n"+
		"  small-cp-3 (10.32.1.13): kube-apiserver, kube-controller-manager, kube-scheduler\n"+
		"  small-worker-1 (10.32.1.11): nothing\n"+
		"run `autark8s cluster upgrade small` again: it carries on from there once small-cp-2 (10.32.1.12) is healthy\n")
	p.gone(t)
}

func TestUpgradeLimitsEachStepAndNotTheWholeRun(t *testing.T) {
	p := newUpgradeProject(t)
	upgrade.Limit = 2 * time.Second
	writeFile(t, filepath.Join(p.answers, "upgrade.out"), recording(t, "upgrade").Stdout)
	p.script(t, "upgrade", "while IFS= read -r line; do printf '%s\\n' \"$line\"; case \"$line\" in *'starting update') sleep 0.15 ;; esac; done <"+filepath.Join(p.answers, "upgrade.out")+"\n")
	begun := time.Now()
	out, err := p.upgrade(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if took := time.Since(begun); took < upgrade.Limit {
		t.Errorf("the run took %s, under the limit of %s", took, upgrade.Limit)
	}
}

func TestUpgradeStopsAStepWhoseWaitingTalosctlRepeats(t *testing.T) {
	p := newUpgradeProject(t)
	upgrade.Limit = time.Second
	begun := p.output(t, "upgrade.out", cut(t, "upgrade", "waiting for kube-apiserver pod update", 1), 1)
	p.script(t, "upgrade", begun+"for i in $(seq 100); do echo ' > \"10.32.1.10\": kube-apiserver: pod is not ready, waiting'; sleep 0.1; done\n")
	_, err := p.upgrade(t, noTerminal(), "--apply")
	want := "the upgrade of small was stopped: kube-apiserver on small-cp-1 (10.32.1.10) took more than 1s: the last talosctl said of it was \"kube-apiserver: pod is not ready, waiting\""
	if err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
	p.gone(t)
}

func TestUpgradeLimitsTheStartEachImageAndTheManifests(t *testing.T) {
	for name, c := range map[string]struct {
		mark, stopped string
	}{
		"the start":     {"", "the start took more than 1s: talosctl showed no step"},
		"an image":      {"pre-pulling registry.k8s.io/kube-scheduler", "pulling registry.k8s.io/kube-scheduler:v1.37.4 on small-cp-1 (10.32.1.10) took more than 1s"},
		"the manifests": {"updating manifests", "updating the manifests took more than 1s"},
	} {
		for _, which := range []string{"dry", "upgrade"} {
			t.Run(name+" in "+which, func(t *testing.T) {
				p := newUpgradeProject(t)
				upgrade.Limit = time.Second
				run := "upgrade"
				if which == "dry" {
					run = "dry-run"
				}
				p.hang(t, which, run, c.mark, 1)
				_, err := p.upgrade(t, noTerminal(), "--apply")
				if err == nil || !strings.Contains(err.Error(), c.stopped) {
					t.Errorf("got %v", err)
				}
				if which == "dry" && (err == nil || !strings.Contains(err.Error(), "no version changed")) {
					t.Errorf("a stopped dry run doesn't say that no version changed: %v", err)
				}
				p.gone(t)
			})
		}
	}
}

func TestUpgradeKillsATalosctlThatDoesNotStop(t *testing.T) {
	p := newUpgradeProject(t)
	upgrade.Limit = time.Second
	p.script(t, "dry", "trap '' TERM\nexec sleep 60\n")
	begun := time.Now()
	if _, err := p.upgrade(t, noTerminal()); err == nil || !strings.Contains(err.Error(), "the start took more than 1s") {
		t.Errorf("got %v", err)
	}
	if took := time.Since(begun); took > 30*time.Second {
		t.Errorf("it took %s", took)
	}
	p.gone(t)
}

// interruptOnce returns a context that is cancelled, as an interrupt does it, once the talosctl has made the file.
func interruptOnce(t *testing.T, file string) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() {
		for {
			if _, err := os.Stat(file); err == nil {
				cancel()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	return ctx
}

func TestAnInterruptedUpgradeListsWhatIsDoneAndLeavesNoTalosctl(t *testing.T) {
	p := newUpgradeProject(t)
	ready := filepath.Join(p.answers, "ready")
	p.script(t, "upgrade", p.output(t, "upgrade.out", cut(t, "interrupted-at-the-apiserver", "waiting for kube-apiserver pod update", 2), 1)+": >"+ready+"\nexec sleep 60\n")
	out, err := p.upgradeContext(interruptOnce(t, ready), noTerminal(), "--apply")
	if err == nil || err.Error() != "the upgrade of small was cut off: context canceled" {
		t.Errorf("got %v", err)
	}
	holds(t, out, "this run finished, on each node:\n",
		"  small-cp-1 (10.32.1.10): kube-apiserver\n  small-cp-2 (10.32.1.12): nothing\n",
		"run `autark8s cluster upgrade small` again: it carries on from there once small-cp-2 (10.32.1.12) is healthy\n")
	p.gone(t)
}

func TestAFailedUpgradeListsWhatIsDone(t *testing.T) {
	p := newUpgradeProject(t)
	p.replay(t, "upgrade", "interrupted-at-a-kubelet")
	out, err := p.upgrade(t, noTerminal(), "--apply")
	if err == nil || err.Error() != "talosctl upgrade-k8s failed with exit status 1: what it said was printed, and is not repeated here" {
		t.Errorf("got %v", err)
	}
	contains(t, out,
		"failed upgrading kubelet: error updating node \"10.32.1.12\": context canceled",
		"  small-cp-1 (10.32.1.10): kube-apiserver, kube-controller-manager, kube-scheduler, kubelet\n  small-cp-2 (10.32.1.12): kube-apiserver, kube-controller-manager, kube-scheduler\n  small-cp-3 (10.32.1.13): kube-apiserver, kube-controller-manager, kube-scheduler\n  small-worker-1 (10.32.1.11): nothing\n",
		"it carries on from there once small-cp-2 (10.32.1.12) is healthy")
}

// A run that carries on and stops before any step has finished nothing itself, whatever an earlier run did.
func TestAStoppedUpgradeListsOnlyWhatThisRunFinished(t *testing.T) {
	p := newUpgradeProject(t)
	upgrade.Limit = time.Second
	p.hang(t, "upgrade", "upgrade", "pre-pulling registry.k8s.io/kube-scheduler", 1)
	out, err := p.upgrade(t, noTerminal(), "--apply")
	if err == nil {
		t.Error("the upgrade did not fail")
	}
	holds(t, out, "this run finished, on each node:\n  small-cp-1 (10.32.1.10): nothing\n  small-cp-2 (10.32.1.12): nothing\n"+
		"  small-cp-3 (10.32.1.13): nothing\n  small-worker-1 (10.32.1.11): nothing\n")
}

// The command runs in a process of its own here, so that its standard output is a real pipe whose reader goes away.
func TestUpgradeWaitsForTalosctlWhenTheReaderOfItsOutputIsGone(t *testing.T) {
	if root := os.Getenv("AUTARK8S_TEST_UPGRADE_IN"); root != "" {
		cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
		cmd.SetArgs([]string{"--project", root, "cluster", "upgrade", "small", "--apply"})
		_ = cmd.Execute()
		os.Exit(0) // before the test runner prints into the closed pipe
	}
	p := newUpgradeProject(t)
	started, closed, ended := filepath.Join(p.answers, "started"), filepath.Join(p.answers, "closed"), filepath.Join(p.answers, "ended")
	p.script(t, "upgrade", ": >"+started+"\nwhile [ ! -e "+closed+" ]; do sleep 0.05; done\necho 'updating manifests'\nsleep 1\n: >"+ended+"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	child.Env = append(os.Environ(), "AUTARK8S_TEST_UPGRADE_IN="+p.root)
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, out) }()
	for _, err := os.Stat(started); err != nil && ctx.Err() == nil; _, err = os.Stat(started) {
		time.Sleep(10 * time.Millisecond)
	}
	out.Close()
	writeFile(t, closed, "")
	if err := child.Wait(); err != nil {
		t.Errorf("the command ended with %v", err)
	}
	if _, err := os.Stat(ended); err != nil {
		t.Error("the command ended before talosctl did")
	}
}

func TestUpgradeRefusesAFileWithoutAKubernetesVersionOrItsV(t *testing.T) {
	for line, want := range map[string]string{
		"":                             "topology/clusters/small.yaml:\n  - at '': missing property 'kubernetes_version'",
		"kubernetes_version: 1.37.4\n": "topology/clusters/small.yaml:\n  - at '/kubernetes_version': must be a version that starts with v, for example kubernetes_version: v1.37.4",
	} {
		p := newUpgradeProject(t)
		file := filepath.Join(p.root, "topology/clusters/small.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, file, strings.Replace(string(raw), "kubernetes_version: v1.37.4\n", line, 1))
		if _, err = p.upgrade(t, noTerminal()); err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
		if got := p.calls(t); got != nil {
			t.Errorf("talosctl ran %q", got)
		}
	}
}

func TestAnUpgradeStartsWithTheFirstControlPlaneLost(t *testing.T) {
	p := newUpgradeProject(t)
	p.lose(t, "10.32.1.10")
	if out, err := p.upgrade(t, noTerminal(), "--apply"); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
}
