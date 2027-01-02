// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

const (
	etcdLine     = "etcd is not healthy on small-cp-2 (10.32.1.12)\n"
	workerLine   = "small-worker-1 (10.32.1.11) is not Ready\n"
	goneLine     = "if the host of a node that is not Ready is gone for good, never to come back, the way on is https://autark8s.org/docs/latest/runbooks/remove-a-host-that-is-gone-for-good/\n"
	workerGone   = workerLine + goneLine
	halfwayLine  = "an upgrade can stop halfway while this lasts\n"
	nodesUnread  = "could not read whether the nodes of small are Ready: "
	etcdUnread   = "could not read whether etcd is healthy on small-cp-3 (10.32.1.13): "
	questionLine = "upgrade small to Kubernetes v1.37.4? [y/N] "
	dryOnly      = "dry run: " + unchanged + "; pass --apply to make the change\n"
	upgradedLine = "upgraded small to Kubernetes v1.37.4: run `autark8s cluster sync small` next\n"
	againFixed   = "run `autark8s cluster upgrade small` again once that is fixed: it carries on from there\n"
	talosFailed  = "talosctl upgrade-k8s failed with exit status 1: what it said was printed, and is not repeated here"
)

func testdata(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(commandFolder, "..", "..", "internal", "upgrade", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// kubeNodes is the recorded answer of `kubectl get nodes` with the Ready condition of the named nodes set to status.
func kubeNodes(t *testing.T, status string, names ...string) string {
	t.Helper()
	var list map[string]any
	if err := json.Unmarshal([]byte(testdata(t, "kubectl-get-nodes.json")), &list); err != nil {
		t.Fatal(err)
	}
	for _, item := range list["items"].([]any) {
		node := item.(map[string]any)
		if !slices.Contains(names, node["metadata"].(map[string]any)["name"].(string)) {
			continue
		}
		for _, c := range node["status"].(map[string]any)["conditions"].([]any) {
			if condition := c.(map[string]any); condition["type"] == "Ready" {
				condition["status"] = status
			}
		}
	}
	out, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// reversed is the list of nodes in the opposite order, which is not the file's.
func reversed(t *testing.T, list string) string {
	t.Helper()
	var all map[string]any
	if err := json.Unmarshal([]byte(list), &all); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(all["items"].([]any))
	out, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// serve makes the reads answer as a healthy cluster: each address serves answers/services-<address>, or the recording.
func (p upgradeProject) serve(t *testing.T) {
	t.Helper()
	p.members(t, cp1, cp2, cp3)
	t.Chdir(t.TempDir())
	p.snapshotAnswer(t)
	for address, name := range map[string]string{
		"10.32.1.10": "talosctl-get-services.yaml", "10.32.1.12": "talosctl-get-services.yaml", "10.32.1.13": "talosctl-get-services.yaml",
	} {
		p.script(t, "services-"+address, p.output(t, "services-"+address+".out", testdata(t, name), 1))
	}
	p.script(t, "kubeconfig", "for last; do :; done\necho kubeconfig >\"$last\"\n")
	p.nodes(t, testdata(t, "kubectl-get-nodes.json"))
}

func (p upgradeProject) etcd(t *testing.T, address, script string) {
	t.Helper()
	p.script(t, "services-"+address, script)
}

// afterDry changes an etcd answer only after the initial quorum check.
func (p upgradeProject) afterDry(t *testing.T, address, script string) {
	t.Helper()
	p.etcd(t, address, "if [ -s "+p.answers+"/calls ]; then\n"+script+"else\ncat "+p.answers+"/services-"+address+".out\nfi\n")
}

func (p upgradeProject) unhealthyEtcd(t *testing.T, address string) {
	t.Helper()
	p.etcd(t, address, p.output(t, "unhealthy.out", testdata(t, "talosctl-get-services-unhealthy.yaml"), 1))
}

// nodes makes kubectl print the list.
func (p upgradeProject) nodes(t *testing.T, list string) {
	t.Helper()
	p.script(t, "nodes", p.output(t, "nodes.out", list, 1))
}

func (p upgradeProject) notReady(t *testing.T, names ...string) {
	t.Helper()
	p.nodes(t, kubeNodes(t, "False", names...))
}

// said is what the recorded run of talosctl prints, its standard output and then its standard error.
func said(t *testing.T, run string) string {
	t.Helper()
	r := recording(t, run)
	return r.Stdout + r.Stderr
}

func TestAHealthyClusterHasNoFindingAndItsUpgradeIsConfirmed(t *testing.T) {
	for name, c := range map[string]struct {
		in    io.Reader
		args  []string
		after func(t *testing.T) string
	}{
		"a no": {interact.AsTerminal(strings.NewReader("n\n")), nil, func(*testing.T) string { return questionLine + unchanged + "\n" }},
		"a yes": {interact.AsTerminal(strings.NewReader("y\n")), nil, func(t *testing.T) string {
			return questionLine + savedLine(t) + said(t, "upgrade") + confirmedLine + upgradedLine
		}},
		"apply":       {noTerminal(), []string{"--apply"}, func(t *testing.T) string { return savedLine(t) + said(t, "upgrade") + confirmedLine + upgradedLine }},
		"no terminal": {noTerminal(), nil, func(*testing.T) string { return dryOnly }},
	} {
		t.Run(name, func(t *testing.T) {
			p := newUpgradeProject(t)
			out, err := p.upgrade(t, c.in, c.args...)
			if err != nil {
				t.Fatal(err)
			}
			if want := upgradePlan + said(t, "dry-run") + c.after(t); out != want {
				t.Errorf("got:\n%s\nwant:\n%s", out, want)
			}
		})
	}
}

func TestUpgradeReportsAFaultBeforeTheQuestionAndRefusesNothing(t *testing.T) {
	faults := map[string]struct {
		make  func(t *testing.T, p upgradeProject)
		lines string
		// confirmed is the line after an upgrade: the nodes are fine where only etcd is not.
		confirmed string
	}{
		"an unhealthy etcd": {func(t *testing.T, p upgradeProject) { p.unhealthyEtcd(t, "10.32.1.12") }, etcdLine, confirmedLine},
		"an etcd that does not run": {func(t *testing.T, p upgradeProject) {
			p.etcd(t, "10.32.1.12", p.output(t, "absent.out", testdata(t, "talosctl-get-services-without-etcd.yaml"), 1))
		}, etcdLine, confirmedLine},
		"a node that is not Ready": {func(t *testing.T, p upgradeProject) { p.notReady(t, "small-worker-1") }, workerLine, ""},
		"a node whose Ready is unknown": {func(t *testing.T, p upgradeProject) {
			p.nodes(t, kubeNodes(t, "Unknown", "small-worker-1"))
		}, workerLine, ""},
		"both, etcd first and nodes in the file's order": {func(t *testing.T, p upgradeProject) {
			p.unhealthyEtcd(t, "10.32.1.12")
			p.nodes(t, reversed(t, kubeNodes(t, "False", "small-worker-1", "small-cp-2")))
		}, etcdLine + "small-cp-2 (10.32.1.12) is not Ready\n" + workerLine, ""},
	}
	answer := func(text string) func() io.Reader {
		return func() io.Reader { return interact.AsTerminal(strings.NewReader(text)) }
	}
	modes := map[string]struct {
		in    func() io.Reader
		args  []string
		calls []string
		after func(t *testing.T, lines, confirmed string) string
	}{
		"a no": {answer("n\n"), nil, []string{dryCall}, func(*testing.T, string, string) string { return questionLine + unchanged + "\n" }},
		"a yes": {answer("y\n"), nil, []string{dryCall, "snapshot", upgradeCall}, func(t *testing.T, lines, confirmed string) string {
			return questionLine + savedLine(t) + said(t, "upgrade") + lines + confirmed + upgradedLine
		}},
		"apply": {noTerminal, []string{"--apply"}, []string{dryCall, "snapshot", upgradeCall}, func(t *testing.T, lines, confirmed string) string {
			return savedLine(t) + said(t, "upgrade") + lines + confirmed + upgradedLine
		}},
		"no terminal": {noTerminal, nil, []string{dryCall}, func(*testing.T, string, string) string { return dryOnly }},
	}
	for fault, f := range faults {
		for mode, m := range modes {
			t.Run(fault+", "+mode, func(t *testing.T) {
				p := newUpgradeProject(t)
				f.make(t, p)
				out, err := p.upgrade(t, m.in(), m.args...)
				if err != nil {
					t.Fatal(err)
				}
				if want := upgradePlan + said(t, "dry-run") + f.lines + halfwayLine + m.after(t, f.lines, f.confirmed); out != want {
					t.Errorf("got:\n%s\nwant:\n%s", out, want)
				}
				if got := p.calls(t); !slices.Equal(got, m.calls) {
					t.Errorf("talosctl ran %q", got)
				}
			})
		}
	}
}

func TestUpgradeNamesNodesAsTheFileDoesAndByKubernetesWhereItDoesNot(t *testing.T) {
	p := newUpgradeProject(t)
	list := strings.NewReplacer("10.32.1.11", "10.32.1.99", `"small-worker-1"`, `"joined-by-hand"`).Replace(kubeNodes(t, "False", "small-worker-1"))
	p.nodes(t, list)
	out, err := p.upgrade(t, noTerminal())
	if err != nil {
		t.Fatal(err)
	}
	// small-worker-1 is in the file and Kubernetes does not list it, which is no finding.
	if want := upgradePlan + said(t, "dry-run") + "joined-by-hand (10.32.1.99) is not Ready\n" + halfwayLine + dryOnly; out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestAFaultThatAppearsAfterTheYesIsNamedWhenTheUpgradeFails(t *testing.T) {
	for name, c := range map[string]struct {
		make  func(t *testing.T, p upgradeProject) string
		lines string
	}{
		"a node": {func(t *testing.T, p upgradeProject) string {
			path := filepath.Join(p.answers, "later.json")
			writeFile(t, path, kubeNodes(t, "False", "small-worker-1"))
			return "cp " + path + " " + filepath.Join(p.answers, "nodes.out") + "\n"
		}, workerGone},
		"etcd": {func(t *testing.T, p upgradeProject) string {
			path := filepath.Join(p.answers, "later.yaml")
			writeFile(t, path, testdata(t, "talosctl-get-services-unhealthy.yaml"))
			return "cp " + path + " " + filepath.Join(p.answers, "services-10.32.1.12.out") + "\n"
		}, etcdLine},
	} {
		run := recording(t, "interrupted-at-a-kubelet")
		t.Run(name+" after a failure", func(t *testing.T) {
			p := newUpgradeProject(t)
			appears := c.make(t, p)
			p.script(t, "upgrade", appears+p.output(t, "upgrade.out", run.Stdout, 1)+"exit 1\n")
			out, err := p.upgrade(t, interact.AsTerminal(strings.NewReader("y\n")))
			if err == nil || err.Error() != talosFailed {
				t.Errorf("got %v", err)
			}
			want := "  small-worker-1 (10.32.1.11): nothing\n" + c.lines + againFixed + upgradeFailure(t, talosFailed)
			if !strings.HasSuffix(out, want) || strings.Contains(out, halfwayLine) {
				t.Errorf("the output does not end %q:\n%s", want, out)
			}
		})
		t.Run(name+" at the time limit", func(t *testing.T) {
			p := newUpgradeProject(t)
			upgrade.Limit = time.Second
			appears := c.make(t, p)
			p.script(t, "upgrade", appears+p.output(t, "upgrade.out", cut(t, "upgrade", "waiting for kubelet restart", 2), 1)+"exec sleep 60\n")
			out, err := p.upgrade(t, noTerminal(), "--apply")
			if err == nil || !strings.HasPrefix(err.Error(), "the upgrade of small was stopped: kubelet on small-cp-2") {
				t.Fatalf("got %v", err)
			}
			want := "  small-worker-1 (10.32.1.11): nothing\n" + c.lines + againFixed + upgradeFailure(t, err.Error())
			if !strings.HasSuffix(out, want) {
				t.Errorf("the output does not end %q:\n%s", want, out)
			}
		})
	}
}

func TestAFailedUpgradeTheCheckFindsNothingForReadsAsItDid(t *testing.T) {
	p := newUpgradeProject(t)
	p.replay(t, "upgrade", "interrupted-at-a-kubelet")
	out, err := p.upgrade(t, noTerminal(), "--apply")
	if err == nil || err.Error() != talosFailed {
		t.Errorf("got %v", err)
	}
	want := "  small-worker-1 (10.32.1.11): nothing\nrun `autark8s cluster upgrade small` again: it carries on from there once small-cp-2 (10.32.1.12) is healthy\n" + upgradeFailure(t, talosFailed)
	if !strings.HasSuffix(out, want) {
		t.Errorf("the output does not end %q:\n%s", want, out)
	}
}

func TestAFailedDryRunIsFollowedByWhatTheCheckFinds(t *testing.T) {
	for how, args := range map[string][]string{"in a terminal": nil, "with --apply": {"--apply"}} {
		for name, c := range map[string]struct {
			notReady []string
			lines    string
		}{
			"a fault":         {[]string{"small-worker-1"}, workerGone},
			"two faults":      {[]string{"small-cp-2", "small-worker-1"}, "small-cp-2 (10.32.1.12) is not Ready\n" + workerGone},
			"nothing to find": {nil, ""},
		} {
			t.Run(name+" "+how, func(t *testing.T) {
				p := newUpgradeProject(t)
				p.replay(t, "dry", "skipped-minor")
				p.notReady(t, c.notReady...)
				out, err := p.upgrade(t, interact.AsTerminal(strings.NewReader("y\n")), args...)
				if err == nil || err.Error() != talosFailed+"; no version changed" {
					t.Errorf("got %v", err)
				}
				if want := upgradePlan + said(t, "skipped-minor") + c.lines + "No planned changes were applied.\n"; out != want {
					t.Errorf("got:\n%s\nwant:\n%s", out, want)
				}
				if got := p.calls(t); !slices.Equal(got, []string{dryCall}) {
					t.Errorf("talosctl ran %q", got)
				}
			})
		}
	}
}

// A reason is our own words: none repeats what talosctl or kubectl printed.
func TestAReadThatFailsIsSaidAndChangesNothingElse(t *testing.T) {
	const theirs = "their-own-words"
	fail := "echo " + theirs + " >&2\nexit 1\n"
	emptyList := `echo '{"apiVersion":"v1","items":[],"kind":"List"}'` + "\n"
	for name, c := range map[string]struct {
		make func(t *testing.T, p upgradeProject)
		line string
	}{
		"etcd fails": {func(t *testing.T, p upgradeProject) { p.etcd(t, "10.32.1.13", fail) }, etcdUnread + "talosctl failed"},
		"etcd hangs": {func(t *testing.T, p upgradeProject) {
			clusterhealth.AnswerLimit = time.Second
			p.etcd(t, "10.32.1.13", "exec sleep 60\n")
		}, etcdUnread + "no answer within 1s"},
		"etcd's answer is not understood": {func(t *testing.T, p upgradeProject) {
			p.etcd(t, "10.32.1.13", "echo '"+theirs+"'\n")
		}, etcdUnread + "talosctl's answer is not a list of services"},
		"etcd answers nothing": {func(t *testing.T, p upgradeProject) { p.etcd(t, "10.32.1.13", "true\n") }, etcdUnread + "talosctl's answer is not a list of services"},
		"etcd states no health": {func(t *testing.T, p upgradeProject) {
			p.etcd(t, "10.32.1.13", "printf 'metadata:\\n  id: etcd\\nspec: {}\\n'\n")
		}, etcdUnread + "talosctl's answer is not a list of services"},
		"no kubeconfig": {func(t *testing.T, p upgradeProject) { p.script(t, "kubeconfig", fail) }, nodesUnread + "no kubeconfig could be fetched"},
		"kubectl fails and prints an empty list": {func(t *testing.T, p upgradeProject) {
			p.script(t, "nodes", emptyList+fail)
		}, nodesUnread + "kubectl failed"},
		"kubectl hangs": {func(t *testing.T, p upgradeProject) {
			clusterhealth.AnswerLimit = time.Second
			p.script(t, "nodes", "exec sleep 60\n")
		}, nodesUnread + "no answer within 1s"},
		"kubectl prints no list":              {func(t *testing.T, p upgradeProject) { p.nodes(t, theirs) }, nodesUnread + "kubectl's answer is not a list of nodes"},
		"kubectl prints another object":       {func(t *testing.T, p upgradeProject) { p.nodes(t, "{}") }, nodesUnread + "kubectl's answer is not a list of nodes"},
		"an empty list is no healthy cluster": {func(t *testing.T, p upgradeProject) { p.script(t, "nodes", emptyList) }, nodesUnread + "kubectl listed no node"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newUpgradeProject(t)
			c.make(t, p)
			out, err := p.upgrade(t, noTerminal(), "--apply")
			if err != nil {
				t.Fatal(err)
			}
			confirmed := confirmedLine
			if strings.HasPrefix(c.line, nodesUnread) {
				confirmed = ""
			}
			if want := upgradePlan + said(t, "dry-run") + c.line + "\n" + savedLine(t) + said(t, "upgrade") + c.line + "\n" + confirmed + upgradedLine; out != want {
				t.Errorf("got:\n%s\nwant:\n%s", out, want)
			}
		})
	}
}

func TestAReadThatFailsStandsBesideTheOtherFindings(t *testing.T) {
	p := newUpgradeProject(t)
	p.unhealthyEtcd(t, "10.32.1.12")
	p.afterDry(t, "10.32.1.13", "exit 1\n")
	p.notReady(t, "small-worker-1")
	out, err := p.upgrade(t, noTerminal())
	if err != nil {
		t.Fatal(err)
	}
	if want := upgradePlan + said(t, "dry-run") + etcdLine + etcdUnread + "talosctl failed\n" + workerLine + halfwayLine + dryOnly; out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestAReadThatFailsNeverHidesTheFailureOfTalosctl(t *testing.T) {
	p := newUpgradeProject(t)
	p.replay(t, "dry", "skipped-minor")
	p.etcd(t, "10.32.1.13", "exit 1\n")
	p.script(t, "kubeconfig", "exit 1\n")
	out, err := p.upgrade(t, noTerminal())
	if err == nil || err.Error() != talosFailed+"; no version changed" {
		t.Errorf("got %v", err)
	}
	if want := upgradePlan + said(t, "skipped-minor") + etcdUnread + "talosctl failed\n" + nodesUnread + "no kubeconfig could be fetched\nNo planned changes were applied.\n"; out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

// Each read waits for all the others to have started, so reads made one after another would each run out of time.
func TestTheReadsRunAtOnce(t *testing.T) {
	p := newUpgradeProject(t)
	clusterhealth.AnswerLimit = 5 * time.Second
	meet := func(name string) string {
		return ": >" + p.answers + "/at-" + name + "\nwhile [ $(ls " + p.answers + "/at-* | wc -l) -lt 4 ]; do sleep 0.05; done\n"
	}
	for _, address := range []string{"10.32.1.10", "10.32.1.12", "10.32.1.13"} {
		p.afterDry(t, address, meet(address)+p.output(t, address+".out", testdata(t, "talosctl-get-services.yaml"), 1))
	}
	p.script(t, "kubeconfig", meet("nodes")+"for last; do :; done\necho kubeconfig >\"$last\"\n")
	out, err := p.upgrade(t, noTerminal())
	if err != nil {
		t.Fatal(err)
	}
	if want := upgradePlan + said(t, "dry-run") + dryOnly; out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestAnInterruptDuringTheCheckEndsItAtOnceAndSaysNoReadFailed(t *testing.T) {
	apply := []string{"--apply"}
	for name, c := range map[string]struct {
		dry, wantErr, ends string
		args, calls        []string
	}{
		"before the question":    {"dry-run", "context canceled; no version changed", "", nil, []string{dryCall}},
		"after a failed dry run": {"skipped-minor", talosFailed + "; no version changed", "", apply, []string{dryCall}},
		"after a failed upgrade": {"upgrade-fails", talosFailed, "  small-worker-1 (10.32.1.11): nothing\n" +
			"run `autark8s cluster upgrade small` again: it carries on from there once small-cp-2 (10.32.1.12) is healthy\n", apply, []string{dryCall, "snapshot", upgradeCall}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newUpgradeProject(t)
			ready := filepath.Join(p.answers, "ready")
			hang := ": >" + ready + "\nexec sleep 60\n"
			switch c.dry {
			case "upgrade-fails":
				run := recording(t, "interrupted-at-a-kubelet")
				later := filepath.Join(p.answers, "hang")
				writeFile(t, later, hang)
				p.script(t, "upgrade", "cp "+later+" "+filepath.Join(p.answers, "nodes")+"\n"+p.output(t, "upgrade.out", run.Stdout, 1)+"exit 1\n")
			default:
				p.replay(t, "dry", c.dry)
				p.script(t, "nodes", hang)
			}
			ctx := interruptOnce(t, ready)
			begun := time.Now()
			out, err := p.upgradeContext(ctx, interact.AsTerminal(strings.NewReader("y\n")), c.args...)
			if err == nil || err.Error() != c.wantErr {
				t.Errorf("got %v", err)
			}
			if took := time.Since(begun); took > 10*time.Second {
				t.Errorf("it took %s", took)
			}
			if strings.Contains(out, "could not read") || strings.Contains(out, "[y/N]") {
				t.Errorf("got:\n%s", out)
			}
			if c.ends != "" {
				c.ends += upgradeFailure(t, c.wantErr)
			}
			if !strings.HasSuffix(out, c.ends) {
				t.Errorf("the output does not end %q:\n%s", c.ends, out)
			}
			if got := p.calls(t); !slices.Equal(got, c.calls) {
				t.Errorf("talosctl ran %q", got)
			}
		})
	}
}

// upgradeInto runs cluster upgrade small with no terminal, its standard output and error apart.
func (p upgradeProject) upgradeInto(ctx context.Context, out, errOut io.Writer, args ...string) error {
	cmd := NewWith("v0.3.1", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(out)
	cmd.SetErr(errOut)
	cmd.SetIn(noTerminal())
	cmd.SetArgs(append([]string{"--project", p.root, "cluster", "upgrade", "small"}, args...))
	return cmd.ExecuteContext(ctx)
}

// alternating makes the dry run print numbered lines on standard output and standard error in turn, and fail.
func (p upgradeProject) alternating(t *testing.T) (all, out, errOut string) {
	t.Helper()
	var script, both, one, two strings.Builder
	for i := range 100 {
		first, second := "out "+strconv.Itoa(i)+"\n", "err "+strconv.Itoa(i)+"\n"
		script.WriteString("echo out " + strconv.Itoa(i) + "\necho err " + strconv.Itoa(i) + " >&2\n")
		both.WriteString(first + second)
		one.WriteString(first)
		two.WriteString(second)
	}
	p.script(t, "dry", script.String()+"exit 1\n")
	return both.String(), one.String(), two.String()
}

// The two are apart as values and one place to write to, as standard output and error are in a terminal.
func TestTalosctlsLinesKeepTheirOrderWhereBothStreamsAreOneFile(t *testing.T) {
	p := newUpgradeProject(t)
	all, _, _ := p.alternating(t)
	out, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	fd, err := syscall.Dup(int(out.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	errOut := os.NewFile(uintptr(fd), out.Name())
	defer errOut.Close()
	if err := p.upgradeInto(t.Context(), out, errOut); err == nil {
		t.Error("the dry run did not fail")
	}
	raw, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), upgradePlan+all) {
		t.Errorf("got:\n%s", raw)
	}
}

func TestTalosctlsStreamsStayApartWhereTheyGoToTwoPlaces(t *testing.T) {
	p := newUpgradeProject(t)
	_, wantOut, wantErr := p.alternating(t)
	var out, errOut bytes.Buffer
	if err := p.upgradeInto(t.Context(), &out, &errOut); err == nil {
		t.Error("the dry run did not fail")
	}
	if out.String() != upgradePlan+wantOut || !strings.HasPrefix(errOut.String(), wantErr) {
		t.Errorf("standard output:\n%s\nstandard error:\n%s", &out, &errOut)
	}
}

func TestTheCheckPrintsOnStandardError(t *testing.T) {
	p := newUpgradeProject(t)
	p.unhealthyEtcd(t, "10.32.1.12")
	var out, errOut bytes.Buffer
	if err := p.upgradeInto(t.Context(), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if want := etcdLine + halfwayLine + dryOnly; !strings.HasSuffix(errOut.String(), want) || out.String() != upgradePlan+recording(t, "dry-run").Stdout {
		t.Errorf("standard error:\n%s\nstandard output:\n%s", &errOut, &out)
	}
}

func TestADryRunStoppedAtTheLimitIsFollowedByWhatTheCheckFinds(t *testing.T) {
	p := newUpgradeProject(t)
	upgrade.Limit = time.Second
	p.hang(t, "dry", "dry-run", "", 1)
	p.notReady(t, "small-worker-1")
	var stdout, errOut bytes.Buffer
	err := p.upgradeInto(t.Context(), &stdout, &errOut)
	want := "the dry run of small was stopped: the start took more than 1s: talosctl showed no step; no version changed"
	if err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
	// upgradeInto is a release's build, which links its own line of the docs.
	if want := strings.Replace(workerGone, "/latest/", "/v0.3/", 1) + "No planned changes were applied.\n"; errOut.String() != want || stdout.String() != upgradePlan {
		t.Errorf("standard error:\n%s\nstandard output:\n%s", &errOut, &stdout)
	}
}

// listWriter notes whether the file there was made before the list of what is done was written.
type listWriter struct {
	file         string
	listed, late bool
}

func (w *listWriter) Write(p []byte) (int, error) {
	if !w.listed && strings.Contains(string(p), "this run finished") {
		_, err := os.Stat(w.file)
		w.listed, w.late = true, err == nil
	}
	return len(p), nil
}

// An interrupt during the check must not lose the list.
func TestAFailedUpgradeListsWhatIsDoneBeforeTheCheckStarts(t *testing.T) {
	p := newUpgradeProject(t)
	ready := filepath.Join(p.answers, "ready")
	later := filepath.Join(p.answers, "hang")
	writeFile(t, later, ": >"+ready+"\nexec sleep 60\n")
	p.script(t, "upgrade", "cp "+later+" "+filepath.Join(p.answers, "nodes")+"\nexit 1\n")
	w := &listWriter{file: ready}
	if err := p.upgradeInto(interruptOnce(t, ready), io.Discard, w, "--apply"); err == nil {
		t.Error("the upgrade did not fail")
	}
	if !w.listed || w.late {
		t.Errorf("listed %v, after the check started %v", w.listed, w.late)
	}
}

func TestAClusterWithOneControlPlaneIsCheckedTheSameWay(t *testing.T) {
	p := newUpgradeProject(t)
	node := func(name, octet string) string {
		return "      " + name + ": { host: a, storage_pool: vms, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, system_disk_gib: 10, ip_last_octet: " + octet + " }\n"
	}
	writeFile(t, filepath.Join(p.root, "topology/clusters/small.yaml"),
		"name: small\nid: 1\napi_hostname: api.small.example.com\nkubernetes_version: v1.37.4\nhosts: [a]\nrequirements: { data: internal }\ntalos_version: v1.15.0\nextensions: []\nnode_pools:\n"+
			"  controlplane:\n    role: controlplane\n    nodes:\n"+node("small-cp-1", "10")+
			"  workers:\n    role: worker\n    nodes:\n"+node("small-worker-1", "11"))
	p.members(t, cp1)
	p.afterDry(t, "10.32.1.10", p.output(t, "unhealthy.out", testdata(t, "talosctl-get-services-unhealthy.yaml"), 1))
	p.script(t, "nodes", "exit 1\n")
	out, err := p.upgrade(t, interact.AsTerminal(strings.NewReader("n\n")))
	if err != nil {
		t.Fatal(err)
	}
	want := upgradePlan + said(t, "dry-run") + "etcd is not healthy on small-cp-1 (10.32.1.10)\n" + nodesUnread + "kubectl failed\n" + halfwayLine + questionLine + unchanged + "\n"
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestWhatANodeOrTalosctlSaysReachesNoTerminalControl(t *testing.T) {
	p := newUpgradeProject(t)
	var list map[string]any
	if err := json.Unmarshal([]byte(testdata(t, "kubectl-get-nodes.json")), &list); err != nil {
		t.Fatal(err)
	}
	for _, item := range list["items"].([]any) {
		node := item.(map[string]any)
		if node["metadata"].(map[string]any)["name"] != "small-worker-1" {
			continue
		}
		node["metadata"].(map[string]any)["name"] = "worker\x07"
		status := node["status"].(map[string]any)
		status["addresses"] = []any{map[string]any{"type": "InternalIP", "address": "10.9.9.9\x1b]52;c;aGk=\x07\u009b\u202e\n"}}
		status["nodeInfo"].(map[string]any)["kubeletVersion"] = "v1.37.3\x1b[2K\r"
		for _, c := range status["conditions"].([]any) {
			if condition := c.(map[string]any); condition["type"] == "Ready" {
				condition["status"] = "False"
			}
		}
	}
	hostile, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	p.nodes(t, string(hostile))
	for which, name := range map[string]string{"dry": "dry-run", "upgrade": "upgrade"} {
		run := recording(t, name)
		p.script(t, which, p.output(t, which+".out", run.Stdout+"\tkept\x1b[1A\x9b\n", 1)+p.output(t, which+".err", "partial\x1b[2J", 2))
	}

	out, err := p.upgrade(t, noTerminal(), "--apply")
	if err == nil {
		t.Fatal("a kubelet behind did not fail the command")
	}
	for _, r := range out {
		if r != '\n' && r != '\t' && !unicode.IsPrint(r) {
			t.Errorf("the output holds %q", r)
		}
	}
	for _, want := range []string{
		"worker? (10.9.9.9?]52;c;aGk=????) is not Ready\n",
		"worker? (10.9.9.9?]52;c;aGk=????) runs Kubernetes v1.37.3?[2K?\n",
		"\tkept?[1A\ufffd\n",
		"partial?[2J",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q", want)
		}
	}
}
