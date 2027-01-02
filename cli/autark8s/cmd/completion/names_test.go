// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package completion

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/component"
)

// inProject is a command whose --project is a new project that holds the files.
func inProject(t *testing.T, files map[string]string) *cobra.Command {
	t.Helper()
	root := t.TempDir()
	if _, ok := files["autark8s.yaml"]; !ok {
		files["autark8s.yaml"] = ""
	}
	for path, text := range files {
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	flags.AddProject(cmd)
	if err := cmd.ParseFlags([]string{"--project", root}); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func wantOffers(t *testing.T, what string, cmd *cobra.Command, complete cobra.CompletionFunc, args []string, want []string) {
	t.Helper()
	offers, directive := complete(cmd, args, "")
	if !slices.Equal(offers, want) || directive != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("%s after %q: %q, %d, want %q", what, args, offers, directive, want)
	}
}

func TestTheAdminsOfTheProject(t *testing.T) {
	cmd := inProject(t, map[string]string{"autark8s.yaml": "admins: {bob@example.org: {}, Ada: {}}\n"})
	wantOffers(t, "admins", cmd, Names(Admin), nil, []string{"Ada", "bob@example.org"})
	unknown := inProject(t, map[string]string{"autark8s.yaml": "admins: {bob: {}}\nregoin: x\n"})
	wantOffers(t, "an unknown section, which admin remove goes past", unknown, Names(Admin), nil, []string{"bob"})
	broken := inProject(t, map[string]string{"autark8s.yaml": "admins: [\n"})
	wantOffers(t, "a broken project file", broken, Names(Admin), nil, nil)
}

func TestTheVSwitchesThatEachCommandTakes(t *testing.T) {
	files := map[string]string{
		"topology/vswitches/blue.yaml":    "name: blue\nprovider_id: 1\nclusters: {}\n",
		"topology/vswitches/ingress.yaml": "name: ingress\nprovider_id: 2\nclusters: {ci: {addresses: []}}\n",
		"topology/vswitches/spare.yaml":   "name: spare\nclusters: {}\n",
		"topology/vswitches/tagged.yaml":  "name: tagged\nvlan: 4001\nclusters: {}\n",
	}
	cmd := inProject(t, files)
	wantOffers(t, "status", cmd, Names(Switch), nil, []string{"blue", "ingress", "spare", "tagged"})
	wantOffers(t, "sync", cmd, Names(SyncableSwitch), nil, []string{"blue", "ingress", "tagged"})
	wantOffers(t, "delete", cmd, Names(DeletableSwitch), nil, []string{"blue"})
	files["topology/vswitches/broken.yaml"] = "name: [\n"
	cmd = inProject(t, files)
	wantOffers(t, "status with a broken file", cmd, Names(Switch), nil, []string{"blue", "ingress", "spare", "tagged"})
	wantOffers(t, "delete with a broken file", cmd, Names(DeletableSwitch), nil, nil)
}

func TestTheSignalsThatAClusterCanGainOrLose(t *testing.T) {
	cmd := inProject(t, map[string]string{
		"topology/clusters/ci.yaml":     "name: ci\ntelemetry: {signals: [logs, metrics]}\n",
		"topology/clusters/logs.yaml":   "name: logs\n",
		"topology/clusters/broken.yaml": "name: broken\ntelemetry: {signals: [nothing]}\n",
	})
	all := []string{"metrics", "logs", "audit", "traces"}
	for _, c := range []struct {
		args         []string
		add, removed []string
	}{
		{[]string{"ci"}, []string{"audit", "traces"}, []string{"metrics", "logs"}},
		{[]string{"ci", "audit", "logs"}, []string{"traces"}, []string{"metrics"}},
		{[]string{"logs"}, all, nil},
		{[]string{"broken"}, nil, nil},
		{[]string{"gone"}, nil, nil},
	} {
		wantOffers(t, "add", cmd, AddSignals, c.args, c.add)
		wantOffers(t, "remove", cmd, RemoveSignals, c.args, c.removed)
	}
	wantOffers(t, "the cluster", cmd, AddSignals, nil, []string{"broken", "ci", "logs"})
}

func TestTheIssuersThatAClusterCanGainOrLose(t *testing.T) {
	cmd := inProject(t, map[string]string{
		"autark8s.yaml":               "certificates: {issuers: {company-ca: {acme: {server: https://acme.example.com/directory, challenge: dns01}}}}\n",
		"topology/clusters/ci.yaml":   "name: ci\ncertificates: {issuers: [selfsigned, gone]}\n",
		"topology/clusters/logs.yaml": "name: logs\n",
	})
	for _, c := range []struct {
		args         []string
		add, removed []string
	}{
		{nil, []string{"ci", "logs"}, []string{"ci", "logs"}},
		{[]string{"ci"}, []string{"company-ca"}, []string{"gone", "selfsigned"}},
		{[]string{"ci", "gone"}, []string{"company-ca"}, []string{"selfsigned"}},
		{[]string{"logs", "selfsigned"}, []string{"company-ca"}, nil},
	} {
		wantOffers(t, "add", cmd, AddIssuers, c.args, c.add)
		wantOffers(t, "remove", cmd, RemoveIssuers, c.args, c.removed)
	}
}

// onSwitches is a project with the clusters and vSwitches of the vswitch cluster scenarios, but no file for production.
func onSwitches() map[string]string {
	files := map[string]string{
		"topology/vswitches/ingress.yaml": "name: ingress\nprovider_id: 42\nclusters: {ci: {addresses: []}, production: {addresses: []}}\n",
		"topology/vswitches/storage.yaml": "name: storage\nvlan: 4001\nclusters: {observability: {addresses: []}}\n",
		"topology/vswitches/spare.yaml":   "name: spare\nclusters: {}\n",
	}
	for _, c := range []string{"ci", "observability", "sandbox", "staging"} {
		files["topology/clusters/"+c+".yaml"] = ""
	}
	return files
}

func TestTheClustersThatAVSwitchCanGain(t *testing.T) {
	files := onSwitches()
	files["topology/clusters/production.yaml"] = ""
	cmd := inProject(t, files)
	wantOffers(t, "add", cmd, AddToSwitch, nil, []string{"ingress", "spare", "storage"})
	wantOffers(t, "add", cmd, AddToSwitch, []string{"ingress"}, []string{"sandbox", "staging"})
	wantOffers(t, "add", cmd, AddToSwitch, []string{"ingress", "staging"}, []string{"sandbox"})
	files["topology/vswitches/broken.yaml"] = "name: [\n"
	cmd = inProject(t, files)
	wantOffers(t, "add with a broken file", cmd, AddToSwitch, nil, []string{"ingress", "spare", "storage"})
	wantOffers(t, "add with a broken file", cmd, AddToSwitch, []string{"ingress"}, nil)
}

func TestTheClustersThatAVSwitchCanLose(t *testing.T) {
	files := onSwitches()
	files["topology/vswitches/broken.yaml"] = "name: [\n"
	cmd := inProject(t, files)
	wantOffers(t, "remove", cmd, RemoveFromSwitch, nil, []string{"ingress", "storage"})
	wantOffers(t, "remove", cmd, RemoveFromSwitch, []string{"ingress"}, []string{"ci", "production"})
	wantOffers(t, "remove", cmd, RemoveFromSwitch, []string{"ingress", "ci"}, []string{"production"})
}

// link moves the project's file aside and leaves a link to it in its place.
func link(t *testing.T, cmd *cobra.Command, path string) {
	t.Helper()
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.Rename(filepath.Join(root, path), target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, path)); err != nil {
		t.Fatal(err)
	}
}

func TestTabReadsNoLinkedFile(t *testing.T) {
	cmd := inProject(t, map[string]string{
		"autark8s.yaml":                "admins: {bob: {}}\n",
		"topology/clusters/ci.yaml":    "name: ci\ntelemetry: {signals: [logs]}\nnode_pools: {w: {nodes: {n1: {host: atlas}}}}\n",
		"topology/vswitches/blue.yaml": "name: blue\nprovider_id: 1\nclusters: {}\n",
		"topology/vswitches/red.yaml":  "name: red\nprovider_id: 2\nclusters: {}\n",
	})
	link(t, cmd, "topology/vswitches/red.yaml")
	wantOffers(t, "status with a linked file", cmd, Names(Switch), nil, []string{"blue"})
	wantOffers(t, "delete with a linked peer", cmd, Names(DeletableSwitch), nil, nil)
	wantOffers(t, "add with a linked vSwitch", cmd, AddToSwitch, []string{"blue"}, nil)
	link(t, cmd, "topology/clusters/ci.yaml")
	for what, complete := range map[string]cobra.CompletionFunc{"pools": Pool, "nodes": Node, "add": AddSignals, "remove": RemoveSignals} {
		wantOffers(t, what, cmd, complete, []string{"ci"}, nil)
	}
	wantOffers(t, "VMs", cmd, VM, []string{"atlas"}, nil)
	link(t, cmd, "autark8s.yaml")
	wantOffers(t, "admins", cmd, Names(Admin), nil, nil)
}

func TestOnlyAComponentsOwnTextPassesTheFilter(t *testing.T) {
	c := component.List()[0]
	copied := cobra.CompletionWithDesc(c.Name, c.Summary)
	cmd := inProject(t, map[string]string{"autark8s.yaml": fmt.Sprintf("admins: {%q: {}, bob: {}}\n", copied)})
	wantOffers(t, "admins", cmd, Names(Admin), nil, []string{"bob"})
}

func TestTheBlocksThatAClusterCanLose(t *testing.T) {
	files := onSwitches()
	files["topology/vswitches/ingress.yaml"] = "name: ingress\nclusters: {ci: {addresses: [{ip: 192.0.2.2, prefix: 32}, {ip: 192.0.2.8, prefix: 30}]}}\n"
	cmd := inProject(t, files)
	wantOffers(t, "remove", cmd, RemoveBlocks, []string{"ingress"}, []string{"ci"})
	wantOffers(t, "remove", cmd, RemoveBlocks, []string{"ingress", "ci"}, []string{"192.0.2.2/32", "192.0.2.8/30"})
	wantOffers(t, "remove", cmd, RemoveBlocks, []string{"ingress", "ci", "192.0.2.2/32"}, []string{"192.0.2.8/30"})
	wantOffers(t, "remove after a bare address", cmd, RemoveBlocks, []string{"ingress", "ci", "192.0.2.2"}, []string{"192.0.2.8/30"})
	wantOffers(t, "add", cmd, AddBlocks, []string{"ingress", "ci"}, nil)
}

func TestTheDNSProvidersOfTheProject(t *testing.T) {
	cmd := inProject(t, map[string]string{"autark8s.yaml": "dns: {providers: {main: {}, aws: {}}}\n"})
	wantOffers(t, "providers", cmd, Value(DNSProvider), nil, []string{"aws", "main"})
	broken := inProject(t, map[string]string{"autark8s.yaml": "dns: [\n"})
	wantOffers(t, "a broken project file", broken, Value(DNSProvider), nil, nil)
}

func TestTheTenantsThatCanGainOrLoseSlack(t *testing.T) {
	const lgtm = "kubernetes/mon/apps/lgtm/"
	files := map[string]string{
		"autark8s.yaml":                          "observability: {ingest: {cluster: mon}}\n",
		"topology/clusters/mon.yaml":             "name: mon\n",
		"topology/clusters/prod.yaml":            "name: prod\ntelemetry: {signals: [logs]}\n",
		"kubernetes/mon/mon.autark8s.yaml":       "",
		"kubernetes/prod/prod.autark8s.yaml":     "",
		"kubernetes/mon/apps/kustomization.yaml": "kind: Kustomization\nresources: [lgtm]\n",
		lgtm + "kustomization.yaml":              "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\n",
		lgtm + "alertmanager/partner.yaml":       "route: {receiver: a}\n",
		lgtm + "alertmanager-slack.sops.yaml":    "kind: Secret\nstringData: {mon: \"ENC[x]\", gone: \"ENC[x]\", partner: \"ENC[x]\"}\n",
	}
	cmd := inProject(t, files)
	wantOffers(t, "add", cmd, Repeated(SlackAddable), nil, []string{"hosts", "prod"})
	wantOffers(t, "add", cmd, Repeated(SlackAddable), []string{"prod"}, []string{"hosts"})
	wantOffers(t, "remove", cmd, Repeated(SlackRemovable), nil, []string{"gone", "mon"})
	wantOffers(t, "list", cmd, Names(SlackListed), nil, []string{"gone", "hosts", "mon", "partner", "prod"})
	link(t, cmd, lgtm+"alertmanager-slack.sops.yaml")
	wantOffers(t, "remove with a linked file", cmd, Repeated(SlackRemovable), nil, nil)
}

func TestTheScopesAndSignalsOfRetention(t *testing.T) {
	cmd := inProject(t, map[string]string{
		"autark8s.yaml":               "observability: {retention: {clusters: {logs: 60d}, hosts: {audit: 2y, logs: 2y}}}\n",
		"topology/clusters/mon.yaml":  "name: mon\n",
		"topology/clusters/prod.yaml": "name: prod\ntelemetry: {retention: {traces: 3d}}\n",
	})
	scopes := []string{"clusters", "hosts", "mon", "prod"}
	wantOffers(t, "list", cmd, Names(RetentionScope), nil, scopes)
	wantOffers(t, "unset", cmd, UnsetRetention, nil, scopes)
	wantOffers(t, "unset for the hosts", cmd, UnsetRetention, []string{"hosts", "logs"}, []string{"audit"})
	wantOffers(t, "unset for a cluster", cmd, UnsetRetention, []string{"prod"}, []string{"traces"})
	wantOffers(t, "unset for a cluster without periods", cmd, UnsetRetention, []string{"mon"}, nil)
	wantOffers(t, "set", cmd, SetRetention, nil, scopes)
	for scope, want := range map[string][]string{"mon": {"metrics=", "audit=", "traces="}, "hosts": {"metrics=", "audit="}} {
		got, directive := SetRetention(cmd, []string{scope, "logs=7d"}, "")
		if !slices.Equal(got, want) || directive != cobra.ShellCompDirectiveNoFileComp|cobra.ShellCompDirectiveNoSpace {
			t.Errorf("set offers %v for %s with directive %d, want %v", got, scope, directive, want)
		}
	}
}
