// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const (
	lgtmOfOps  = "kubernetes/ops/apps/lgtm/"
	slackOfOps = lgtmOfOps + SlackFile
	opsConfig  = "route: { receiver: mine }\nreceivers: [{ name: mine }]\n"
)

var toOps = project.Ingest{Cluster: "ops"}

// slackProject is an ingestProject whose tenants have their derived configs.
func slackProject(t *testing.T) (string, tool.Env) {
	t.Helper()
	root, env := ingestProject(t)
	write(t, root, "kubernetes/ops/controllers/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	apply(t, env, forSync(t, env, "ops"))
	return root, env
}

type slackPlanner func(context.Context, tool.Env, project.Ingest, []string) (SlackPlan, error)

// changesSlack makes the change, and holds which names it is for.
func changesSlack(t *testing.T, env tool.Env, plan slackPlanner, names []string, changed ...string) {
	t.Helper()
	p, err := plan(context.Background(), env, toOps, names)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Changed, changed) {
		t.Errorf("changes the places of %v, want %v", p.Changed, changed)
	}
	apply(t, env, p.Plan)
}

func sendsToSlack(t *testing.T, root, tenant string) bool {
	t.Helper()
	return strings.Contains(read(t, root, lgtmOfOps+"generated/alertmanager/"+tenant+".yaml"), "slack_configs")
}

func TestNoTenantGetsSlackWhereAWebhookWouldDoNothing(t *testing.T) {
	root, _ := ingestProject(t)
	addCluster(t, root, "bare", "")
	write(t, root, "kubernetes/app/apps/kustomization.yaml", "kind: Kustomization\nresources: [../../autark8s/apps/lgtm]\n")
	write(t, root, "kubernetes/app/apps/lgtm/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	write(t, root, "kubernetes/db/apps/kustomization.yaml", "kind: Kustomization\nresources: [../../autark8s/apps/lgtm]\n")
	for why, ingest := range map[string]project.Ingest{
		"states no ingest":                      {},
		"is outside the project":                {URL: "https://x.example.com"},
		"autark8s cluster add gone":             {Cluster: "gone"},
		"bare does not run LGTM yet":            {Cluster: "bare"},
		"without kubernetes/app/apps/lgtm, the": {Cluster: "app"},
		"without kubernetes/db/apps/lgtm, the":  {Cluster: "db"},
	} {
		_, err := ReadSlack(root, ingest)
		var none *NoSlackError
		if !errors.As(err, &none) || !strings.Contains(err.Error(), why) {
			t.Errorf("%+v: %v, want %q", ingest, err, why)
		}
	}
}

func TestPlacesInTheSlackFileComeAndGo(t *testing.T) {
	root, env := slackProject(t)
	changesSlack(t, env, ForSlackAdd, []string{"db", "app"}, "app", "db")
	changesSlack(t, env, ForSlackAdd, []string{"app", "hosts"}, "hosts")
	if got := decrypted(t, env, slackOfOps); !maps.Equal(got, map[string]string{"app": "", "db": "", "hosts": ""}) {
		t.Errorf("the places are %v", got)
	}
	changesSlack(t, env, ForSlackRemove, []string{"db", "ops"}, "db")
	changesSlack(t, env, ForSlackRemove, []string{"app", "hosts"}, "app", "hosts")
	if _, err := os.Stat(filepath.Join(root, slackOfOps)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file stays without a place: %v", err)
	}
	if own := read(t, root, lgtmOfOps+"kustomization.yaml"); strings.Contains(own, SlackFile) {
		t.Errorf("the file is still listed:\n%s", own)
	}
}

func TestAWebhookInEitherBlockIsTakenOut(t *testing.T) {
	root, env := slackProject(t)
	seal(t, env, slackOfOps, "kind: Secret\ndata: { app: aG9vaw==, db: aG9vaw== }\nstringData: { app: hook, hosts: hook }\n")
	apply(t, env, forSync(t, env, "ops"))
	changesSlack(t, env, ForSlackRemove, []string{"app"}, "app")
	if got := decrypted(t, env, slackOfOps); !maps.Equal(got, map[string]string{"db": "hook", "hosts": "hook"}) {
		t.Errorf("the places are %v", got)
	}
	for tenant, want := range map[string]bool{"app": false, "db": true, "hosts": true} {
		if got := sendsToSlack(t, root, tenant); got != want {
			t.Errorf("%s sends to Slack: %v", tenant, got)
		}
	}
}

func TestTakingOutANameThatIsNoTenantMakesItNoConfig(t *testing.T) {
	root, env := slackProject(t)
	seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook, old: hook }\n")
	apply(t, env, forSync(t, env, "ops"))
	changesSlack(t, env, ForSlackRemove, []string{"old"}, "old")
	if _, err := os.Stat(filepath.Join(root, lgtmOfOps+"generated/alertmanager/old.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old has a config: %v", err)
	}
}

func TestATenantWithItsOwnConfigIsLeftToItsPerson(t *testing.T) {
	root, env := slackProject(t)
	own := lgtmOfOps + "alertmanager/app.yaml"
	write(t, root, own, opsConfig)
	_, err := ForSlackAdd(context.Background(), env, toOps, []string{"app", "nobody"})
	refuses(t, err, own, "nobody is no tenant", "nothing changed")
	_, err = ForSlackRemove(context.Background(), env, toOps, []string{"app"})
	refuses(t, err, own, "no place in the Slack webhooks")
	if strings.Contains(err.Error(), "sops edit") {
		t.Errorf("sends the person to a file that is not there: %v", err)
	}
	seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook }\n")
	_, err = ForSlackRemove(context.Background(), env, toOps, []string{"app"})
	refuses(t, err, own, "receiver out of that config first", "sops edit "+slackOfOps)
}

func TestTheSlackFileStaysWhenItChangedSinceItWasRead(t *testing.T) {
	root, env := slackProject(t)
	seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook }\n")
	was := []byte(read(t, root, slackOfOps))
	seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook, db: hook }\n")
	p := newPlan(root)
	refuses(t, p.removeSlackFile(slackOfOps, was), "changed while this ran")
}

func TestAnotherKeyHolderChangesAFileThatStays(t *testing.T) {
	_, env := slackProject(t)
	sealForOthers(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook, db: hook }\n")
	_, err := ForSlackRemove(context.Background(), env, toOps, []string{"app"})
	refuses(t, err, slackOfOps, "an admin runs this")
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("more than one line: %v", err)
	}
}
