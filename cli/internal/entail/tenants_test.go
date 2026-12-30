// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const lgtm = "kubernetes/t/apps/lgtm/"

// receiver is a project whose cluster t is its ingest and runs LGTM, synced.
func receiver(t *testing.T) string {
	t.Helper()
	root := withIngest(t, "{ cluster: t }")
	runsLGTM(t, root)
	sync(t, root)
	return root
}

// tenantsOf are the tenants that have a config in the derived folder.
func tenantsOf(t *testing.T, root string) []string {
	t.Helper()
	names, err := configsIn(root, lgtm+"generated/alertmanager")
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestAFileThatIsNoConfigMakesNoTenant(t *testing.T) {
	root := receiver(t)
	for _, name := range []string{".#ci.yaml", ".ci.yaml", "README.md", "ci.yaml.bak", "old/ci.yaml"} {
		write(t, root, lgtm+"alertmanager/"+name, "x")
	}
	if p := sync(t, root); len(p.Changes) > 0 {
		t.Errorf("changes %v", changes(p))
	}
	if got := tenantsOf(t, root); !slices.Equal(got, []string{"hosts", "t"}) {
		t.Errorf("the tenants are %v", got)
	}
}

func TestAConfigWhoseNameCantBeATenantIsRefused(t *testing.T) {
	for _, name := range []string{"a b", "a|b", "a$b"} {
		root := receiver(t)
		write(t, root, lgtm+"alertmanager/"+name+".yaml", "route: { receiver: a }\n")
		if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), "alertmanager/"+name+".yaml") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheHostsOwnConfigMakesThemNoCluster(t *testing.T) {
	root := receiver(t)
	write(t, root, lgtm+"alertmanager/hosts.yaml", "route: { receiver: mine }\nreceivers: [{ name: mine }]\n")
	sync(t, root)
	patch := read(t, root, lgtm+"generated/"+GrafanaPatch)
	if !strings.Contains(patch, TenantListEnv+": t\n") || strings.Contains(patch, "mimir-rules-hosts") || !strings.Contains(patch, "alertmanager-hosts") {
		t.Errorf("Grafana gets:\n%s", patch)
	}
	if got := read(t, root, lgtm+"generated/alertmanager/hosts.yaml"); got != "route: { receiver: mine }\nreceivers: [{ name: mine }]\n" {
		t.Errorf("the config is\n%s", got)
	}
}

func TestWhatTheSlackFileLeavesToDo(t *testing.T) {
	root := receiver(t)
	write(t, root, lgtm+"alertmanager/own.yaml", "route: { receiver: mine }\nreceivers: [{ name: mine }]\n")
	write(t, root, lgtm+SlackFile, "kind: Secret\nstringData: { t: \"ENC[x]\", hosts: \"\", own: \"\", gone: \"ENC[x]\" }\n")
	p := sync(t, root)
	if !slices.Equal(p.Tenants.Unfilled, []string{"hosts"}) || !slices.Equal(p.Tenants.Unknown, []string{"gone"}) {
		t.Errorf("unfilled %v, unknown %v", p.Tenants.Unfilled, p.Tenants.Unknown)
	}
	for tenant, slack := range map[string]bool{"t": true, "hosts": false} {
		if got := strings.Contains(read(t, root, lgtm+"generated/alertmanager/"+tenant+".yaml"), "slack_configs"); got != slack {
			t.Errorf("%s sends to Slack: %v", tenant, got)
		}
	}
}

func TestAWebhookInBase64Counts(t *testing.T) {
	root := receiver(t)
	write(t, root, lgtm+SlackFile, "kind: Secret\ndata: { t: \"ENC[x]\", hosts: \"\" }\n")
	if p := sync(t, root); !slices.Equal(p.Tenants.Unfilled, []string{"hosts"}) {
		t.Errorf("unfilled %v", p.Tenants.Unfilled)
	}
}

func TestAnEmptyKeyWinsOverTheOneInBase64(t *testing.T) {
	root := receiver(t)
	write(t, root, lgtm+SlackFile, "kind: Secret\ndata: { t: \"ENC[x]\" }\nstringData: { t: \"\" }\n")
	keys, err := SlackKeys(root, "obs")
	if err != nil || keys["t"] {
		t.Errorf("the key counts as filled: %v, %v", keys, err)
	}
}

func TestATenantsConfigThatChangesReachesTheIngestWithAnyClustersSync(t *testing.T) {
	root := receiver(t)
	own := lgtm + "alertmanager/partner.yaml"
	write(t, root, own, "route: { receiver: a }\n")
	sync(t, root)
	write(t, root, own, "route: { receiver: b }\n")
	p, err := forCluster(root, "t", nil)
	if err != nil || !slices.Equal(p.Paths(), []string{lgtm + "generated/alertmanager/partner.yaml"}) {
		t.Errorf("%v, changes %v", err, changes(p))
	}
}

func TestATenantThatLeavesTakesItsDerivedConfigAlong(t *testing.T) {
	root := receiver(t)
	own := lgtm + "alertmanager/partner.yaml"
	write(t, root, own, "route: { receiver: a }\n")
	sync(t, root)
	if err := os.Remove(filepath.Join(root, own)); err != nil {
		t.Fatal(err)
	}
	if p := sync(t, root); !slices.Equal(p.Tenants.Leaving, []string{"partner"}) {
		t.Errorf("leaving %v", p.Tenants.Leaving)
	}
	if got := tenantsOf(t, root); !slices.Equal(got, []string{"hosts", "t"}) {
		t.Errorf("the tenants are %v", got)
	}
}

func TestAKustomizationThatStillMakesTheConfigsIsRefused(t *testing.T) {
	root := receiver(t)
	own := lgtm + "kustomization.yaml"
	write(t, root, own, read(t, root, own)+"configMapGenerator:\n  - { name: "+ConfigsMap+", namespace: lgtm }\n")
	if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), own) || !strings.Contains(err.Error(), "autark8s update") {
		t.Error(err)
	}
}

func TestAnotherSpellingOfTheKustomizationIsTheOneEdited(t *testing.T) {
	root := withIngest(t, "{ cluster: t }")
	write(t, root, "kubernetes/t/apps/kustomization.yaml", "kind: Kustomization\nresources: [lgtm]\n")
	write(t, root, lgtm+"kustomization.yml", "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm] # mine\n")
	sync(t, root)
	if got := read(t, root, lgtm+"kustomization.yml"); !strings.Contains(got, "- "+Folder) || !strings.Contains(got, "# mine") {
		t.Errorf("the kustomization is\n%s", got)
	}
	if exists(path.Join(root, lgtm, "kustomization.yaml")) {
		t.Error("a second kustomization is made")
	}
}
