// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// everythingProject is a project whose sync has an upgrade, DNS, files and VMs to do.
func everythingProject(t *testing.T) (skewProject, dnstest.Fake) {
	t.Helper()
	p := behindAMinor(t)
	fake := dnstest.Install(t, "fake")
	fake.AddZone(t, "infra.example.com")
	dnstest.Capabilities(t, "fake", "zones")
	stubTool(t, "sops", "#!/bin/sh\necho sops >>"+p.answers+"/calls\n"+
		"case \"$*\" in *json*) printf '{\"token\":\""+dnstest.Credential+"\"}' ;; "+tooltest.TalosCA(t)+" *) printf eA== ;; esac\n")
	p.write(t, "autark8s.yaml", dnsProject+snapshotAdmin)
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	p.staleFile(t)
	return p, fake
}

// transcript is what a command printed, in order, each line with its stream.
type transcript struct {
	mu   sync.Mutex
	text strings.Builder
}

type stream struct {
	to   *transcript
	name string
	part []byte
}

func (s *stream) Write(p []byte) (int, error) {
	s.to.mu.Lock()
	defer s.to.mu.Unlock()
	s.part = append(s.part, p...)
	for {
		line, rest, ended := bytes.Cut(s.part, []byte("\n"))
		if !ended {
			return len(p), nil
		}
		shown := s.name + "|"
		if len(line) > 0 {
			shown += " " + string(line)
		}
		s.to.text.WriteString(shown + "\n")
		s.part = bytes.Clone(rest)
	}
}

func TestASyncWithEveryKindOfChangePrintsTheSameOnEachStream(t *testing.T) {
	for name, args := range map[string][]string{"sync-dry-run.txt": nil, "sync-apply.txt": {"--apply"}, "sync-verbose.txt": {"--verbose"}} {
		t.Run(name, func(t *testing.T) {
			p, _ := everythingProject(t)
			p.plans(t, append(patchedAll(), volumeMade(wk1, "delete", "create"))...)
			p.answer(t, "stderr", "a warning of tofu\n")
			p.answer(t, "warning", "Warning: Check block assertion failed\n")
			p.answer(t, "log.json", `{"type":"version"}
{"type":"diagnostic","diagnostic":{"severity":"warning","summary":"Check block assertion failed","detail":"the check says so\nin two lines","address":"terraform_data.a","range":{"filename":"main.tf","start":{"line":7}}}}
`)
			p.answer(t, "lock", "")
			p.silence(cp3)
			p.cluster().unhealthyEtcd(t, "10.32.1.12")
			var shown transcript
			cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
			cmd.SetOut(&stream{to: &shown, name: "out"})
			cmd.SetErr(&stream{to: &shown, name: "err"})
			cmd.SetIn(noTerminal())
			cmd.SetArgs(append([]string{"--project", p.root, "cluster", "sync", "ci"}, args...))
			if err := cmd.ExecuteContext(t.Context()); err != nil {
				t.Fatalf("%v:\n%s", err, shown.text.String())
			}
			path := filepath.Join(commandFolder, "testdata", name)
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if name == "sync-apply.txt" {
				want = bytes.Replace(want, []byte("<snapshot>"), []byte(savedSnapshot(t, "ci")), 1)
			}
			if got := shown.text.String(); got != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestDNSThatCannotBeReadEndsTheSyncAfterTheFilesAreNamed(t *testing.T) {
	for how, args := range map[string][]string{"in a terminal": nil, "--apply": {"--apply"}} {
		t.Run(how, func(t *testing.T) {
			p, fake := everythingProject(t)
			state := fake.Read(t)
			state.Refuse = []string{"records-list infra.example.com"}
			fake.Write(t, state)
			files, held := p.files(t), zones(t, fake)
			out, err := p.sync(t, interact.AsTerminal(strings.NewReader("y\n")), args...)
			if err == nil || !strings.Contains(err.Error(), "the fake refuses to list infra.example.com") {
				t.Errorf("got %v", err)
			}
			contains(t, out, "would change kubernetes/ci/cluster-vars.yaml\n", filesOnlyHint)
			if calls := p.calls(t); len(calls) != 0 || strings.Contains(out, "[y/N]") {
				t.Errorf("ran %v:\n%s", calls, out)
			}
			if p.files(t) != files || !reflect.DeepEqual(zones(t, fake), held) {
				t.Error("it changed a file or DNS")
			}
		})
	}
}

func TestDNSThatCannotBeChangedHoldsOnlyTheMachines(t *testing.T) {
	p, fake := everythingProject(t)
	p.runs(t, "v1.37.4", cp1, cp2, cp3, wk1)
	state := fake.Read(t)
	state.Refuse = []string{"api.ci.infra.example.com A"}
	fake.Write(t, state)
	out, err := p.asTerminal(t, "y")
	if err == nil || !strings.Contains(err.Error(), "the fake refuses api.ci.infra.example.com A") {
		t.Errorf("got %v", err)
	}
	contains(t, out, "make these changes to ci? [y/N] ", "dns: made the zone ci.infra.example.com at main\n",
		"ci: 1 of 3 changes done\n", " 1. FAILED   DNS\n", " 2. done     Files: 1 written\n 3. held     Machines, by 1\n",
		"Commit the files, and push them once the machines are made: Flux applies what is pushed.\nTo go on: fix what failed, then run `autark8s cluster sync ci` again.")
	if calls := p.calls(t); slices.Contains(calls, "tofu:apply") || strings.Contains(p.read(t, "kubernetes/ci/cluster-vars.yaml"), "stale") {
		t.Errorf("ran %v:\n%s", calls, out)
	}
}

// Scenario 3 of the steps that go on.
func TestAnUpgradeThatFailsHoldsOnlyTheMachines(t *testing.T) {
	p, fake := everythingProject(t)
	fake.AddZone(t, "example.com")
	p.write(t, "topology/clusters/ci.yaml", p.read(t, "topology/clusters/ci.yaml")+"dns: { app_zones: [dev.example.com] }\n")
	p.cluster().replay(t, "upgrade", "interrupted-at-a-kubelet")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || !strings.HasPrefix(err.Error(), "talosctl upgrade-k8s failed") {
		t.Errorf("got %v", err)
	}
	contains(t, out, "      app zone dev.example.com made and delegated\n", "ci: 3 of 5 changes done\n\n 1. done     etcd snapshot, saved encrypted in the current folder\n 2. FAILED   Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time\n               talosctl upgrade-k8s failed",
		" 3. done     DNS\n 4. done     Files: 1 written\n 5. held     Machines, by 2\n\n"+
			"etcd snapshot saved in "+savedSnapshot(t, "ci")+"\nCommit the files, and push them once the machines are made: Flux applies what is pushed.\n"+wayOnCI)
	if strings.Contains(out, "none of the plan") || strings.Count(out, "autark8s cluster upgrade ci") != 1 {
		t.Errorf("got:\n%s", out)
	}
	calls := p.calls(t)
	if !slices.Contains(calls, "upgrade:run") || slices.Contains(calls, "tofu:apply") || strings.Contains(p.read(t, "kubernetes/ci/cluster-vars.yaml"), "stale") {
		t.Errorf("ran %v:\n%s", calls, out)
	}
	if _, made := zones(t, fake)["dev.example.com"]; !made {
		t.Errorf("the app zone is not made: %v", zones(t, fake))
	}
}

func TestTheVMsGetACertificateMadeAfterTheUpgrade(t *testing.T) {
	p := behindAMinor(t)
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatal(err)
	}
	stubTool(t, "tofu", "#!/bin/sh\nprintf '%s' \"$TF_VAR_talos_client\" >"+p.answers+"/client-$2\nexec "+tofu+" \"$@\"\n")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	planned, applied := p.stubbed(t, "client-plan"), p.stubbed(t, "client-apply")
	if !strings.Contains(applied, "client_certificate") || applied == planned {
		t.Error("the apply has no certificate of its own")
	}
	calls := p.allCalls(t)
	upgraded, apply := slices.Index(calls, "upgrade:run"), slices.Index(calls, "tofu:apply")
	if upgraded < 0 || apply < upgraded || !slices.Contains(calls[upgraded:apply], "sops") {
		t.Errorf("no certificate is made between the upgrade and the apply: %v", calls)
	}
}

// editing is a terminal where the person edits the project and then says yes.
type editing struct {
	edit  func()
	after io.Reader
}

func (e *editing) Read(p []byte) (int, error) {
	if e.edit != nil {
		e.edit()
		e.edit = nil
	}
	return e.after.Read(p)
}

func TestAFileToCreateThatAppearsDuringTheSyncIsRefusedBeforeTheDNS(t *testing.T) {
	const created = "kubernetes/ci/lb-pools.yaml"
	for name, c := range map[string]struct{ upgrades, during bool }{
		"while it asks":                 {false, false},
		"while it asks, an upgrade due": {true, false},
		"during the upgrade":            {true, true},
	} {
		t.Run(name, func(t *testing.T) {
			p, fake := everythingProject(t)
			if err := os.Remove(filepath.Join(p.root, created)); err != nil {
				t.Fatal(err)
			}
			yes := &editing{nil, strings.NewReader("y\n")}
			if !c.upgrades {
				p.runs(t, "v1.37.4", cp1, cp2, cp3, wk1)
			}
			if c.during {
				p.cluster().duringTheUpgrade(t, "echo mine >"+filepath.Join(p.root, created)+"\n")
			} else {
				yes.edit = func() { p.write(t, created, "mine\n") }
			}
			held := zones(t, fake)
			out, err := p.sync(t, interact.AsTerminal(yes))
			if !errors.Is(err, project.ErrExists) || !strings.Contains(err.Error(), created) {
				t.Errorf("got %v:\n%s", err, out)
			}
			if p.read(t, created) != "mine\n" || !reflect.DeepEqual(zones(t, fake), held) || slices.Contains(p.calls(t), "tofu:apply") {
				t.Errorf("it went on:\n%s", out)
			}
			if slices.Contains(p.calls(t), "upgrade:run") != c.during {
				t.Errorf("ran %v", p.calls(t))
			}
			if said := strings.Contains(out, " 2. done     Kubernetes v"); said != c.during {
				t.Errorf("says that the upgrade is done: %t:\n%s", said, out)
			}
			contains(t, out, "To go on: fix what failed, then run `autark8s cluster sync ci` again. It lists only what is left.\n")
		})
	}
}

func TestAnEncryptedFileToCreateThatAppearsIsRefusedBeforeTheDNS(t *testing.T) {
	const tsig = "kubernetes/ci/configs/adi-bridge-tsig.sops.yaml"
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	p.write(t, "kubernetes/ci/controllers/dns-main.sops.yaml", "apiVersion: v1\nkind: Secret\n")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	p.answer(t, "plan", "2")
	held := zones(t, fake)
	out, err := p.sync(t, interact.AsTerminal(&editing{func() { p.write(t, tsig, "typed by hand\n") }, strings.NewReader("y\n")}))
	if !errors.Is(err, project.ErrExists) || !strings.Contains(err.Error(), tsig) {
		t.Errorf("got %v:\n%s", err, out)
	}
	if p.read(t, tsig) != "typed by hand\n" || !reflect.DeepEqual(zones(t, fake), held) || slices.Contains(p.calls(t), "tofu:apply") {
		t.Errorf("it went on, ran %v:\n%s", p.calls(t), out)
	}
}

func TestAnEditDuringTheSyncDoesNotStopItAndIsNotApplied(t *testing.T) {
	const written, stated = "kubernetes/ci/cluster-vars.yaml", "topology/clusters/ci.yaml"
	for name, upgrades := range map[string]bool{"with an upgrade": true, "without one": false} {
		t.Run(name, func(t *testing.T) {
			p, fake := everythingProject(t)
			if !upgrades {
				p.runs(t, "v1.37.4", cp1, cp2, cp3, wk1)
			}
			clean := p.read(t, stated)
			edit := func() {
				p.write(t, stated, clean+"# mine\n")
				p.write(t, written, "mine\n")
			}
			out, err := p.sync(t, interact.AsTerminal(&editing{edit, strings.NewReader("y\n")}))
			if err != nil {
				t.Fatalf("%v:\n%s", err, out)
			}
			if p.read(t, stated) != clean+"# mine\n" {
				t.Error("the edit of the topology is gone")
			}
			if got := p.read(t, written); got == "mine\n" || !strings.Contains(got, "kind: ConfigMap") {
				t.Errorf("%s is not as shown:\n%s", written, got)
			}
			if !slices.Contains(p.calls(t), "tofu:apply") || len(zones(t, fake)) == 0 {
				t.Errorf("it did not go on:\n%s", out)
			}
			if out, err := p.sync(t, noTerminal(), "--check"); err != nil {
				t.Errorf("the files are not as shown: %v:\n%s", err, out)
			}
		})
	}
}
