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

type slackChanger func(context.Context, tool.Env, project.Ingest, []string) (SlackChange, error)

// changesSlack makes the change, and holds which names it is for.
func changesSlack(t *testing.T, env tool.Env, change slackChanger, names []string, changed ...string) SlackChange {
	t.Helper()
	c, err := change(context.Background(), env, toOps, names)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Changed, changed) {
		t.Errorf("changes the places of %v, want %v", c.Changed, changed)
	}
	if _, err := c.Files.Save(); err != nil {
		t.Fatal(err)
	}
	return c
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
	changesSlack(t, env, AddSlack, []string{"db", "app"}, "app", "db")
	changesSlack(t, env, AddSlack, []string{"app", "hosts"}, "hosts")
	if got := decrypted(t, env, slackOfOps); !maps.Equal(got, map[string]string{"app": "", "db": "", "hosts": ""}) {
		t.Errorf("the places are %v", got)
	}
	changesSlack(t, env, RemoveSlack, []string{"db", "ops"}, "db")
	changesSlack(t, env, RemoveSlack, []string{"app", "hosts"}, "app", "hosts")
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
	if c := changesSlack(t, env, RemoveSlack, []string{"app"}, "app"); !slices.Equal(c.Cut, []string{"app"}) || !sendsToSlack(t, root, "app") {
		t.Errorf("names %v as cut off until the sync, and app still sends to Slack: %v", c.Cut, sendsToSlack(t, root, "app"))
	}
	if got := decrypted(t, env, slackOfOps); !maps.Equal(got, map[string]string{"db": "hook", "hosts": "hook"}) {
		t.Errorf("the places are %v", got)
	}
	apply(t, env, forSync(t, env, "ops"))
	for tenant, want := range map[string]bool{"app": false, "db": true, "hosts": true} {
		if got := sendsToSlack(t, root, tenant); got != want {
			t.Errorf("%s sends to Slack: %v", tenant, got)
		}
	}
}

func TestTakingOutANameThatIsNoTenantMakesItNoConfig(t *testing.T) {
	root, env := slackProject(t)
	seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook, old: hook }\n")
	changesSlack(t, env, RemoveSlack, []string{"old"}, "old")
	if _, err := os.Stat(filepath.Join(root, lgtmOfOps+"generated/alertmanager/old.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old has a config: %v", err)
	}
}

func TestATenantWithItsOwnConfigIsLeftToItsPerson(t *testing.T) {
	root, env := slackProject(t)
	own := lgtmOfOps + "alertmanager/app.yaml"
	write(t, root, own, opsConfig)
	_, err := AddSlack(context.Background(), env, toOps, []string{"app", "nobody"})
	refuses(t, err, own, "nobody is no tenant", "nothing changed")
	_, err = RemoveSlack(context.Background(), env, toOps, []string{"app"})
	refuses(t, err, own, "no place in the Slack webhooks")
	if strings.Contains(err.Error(), "sops edit") {
		t.Errorf("sends the person to a file that is not there: %v", err)
	}
	seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook }\n")
	_, err = RemoveSlack(context.Background(), env, toOps, []string{"app"})
	refuses(t, err, own, "receiver out of that config first", "sops edit "+slackOfOps)
}

func TestTheSlackFileStaysWhenItChangedSinceItWasRead(t *testing.T) {
	_, env := slackProject(t)
	for name, c := range map[string]struct {
		has    string
		change slackChanger
	}{
		"the last webhook goes": {"{ app: hook }", RemoveSlack},
		"another place":         {"{ db: hook }", AddSlack},
	} {
		seal(t, env, slackOfOps, "kind: Secret\nstringData: "+c.has+"\n")
		change, err := c.change(context.Background(), env, toOps, []string{"app"})
		if err != nil {
			t.Fatal(err)
		}
		seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook, hosts: hook }\n")
		_, err = change.Files.Save()
		refuses(t, err, SlackFile+" changed during operation")
		if got := decrypted(t, env, slackOfOps); !maps.Equal(got, map[string]string{"app": "hook", "hosts": "hook"}) {
			t.Errorf("%s: the places are %v", name, got)
		}
	}
}

func TestAWebhookThatNoConfigReadsYetCutsNobodyOff(t *testing.T) {
	_, env := slackProject(t)
	seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook, db: '', old: hook }\n")
	if c := changesSlack(t, env, RemoveSlack, []string{"app", "db", "old"}, "app", "db", "old"); len(c.Cut) > 0 {
		t.Errorf("names %v", c.Cut)
	}
}

func TestAnotherKeyHolderChangesAFileThatStays(t *testing.T) {
	_, env := slackProject(t)
	sealForOthers(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook, db: hook }\n")
	_, err := RemoveSlack(context.Background(), env, toOps, []string{"app"})
	refuses(t, err, slackOfOps, "an admin runs this")
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("more than one line: %v", err)
	}
}

func TestOnlyASlackFileThatCantBeOpenedIsToBeRestored(t *testing.T) {
	root, env := slackProject(t)
	seal(t, env, slackOfOps, "kind: Secret\nstringData: { app: hook, db: hook }\n")
	good := read(t, root, slackOfOps)
	changes := map[string]func() error{
		"add":    func() error { _, err := AddSlack(context.Background(), env, toOps, []string{"hosts"}); return err },
		"remove": func() error { _, err := RemoveSlack(context.Background(), env, toOps, []string{"app"}); return err },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			write(t, root, slackOfOps, strings.Replace(good, "data:", "data:AAAA", 1))
			refuses(t, change(), slackOfOps+" can't be read", "restore it from git")
			write(t, root, slackOfOps, good)
			t.Setenv("TMPDIR", filepath.Join(root, "missing"))
			err := change()
			refuses(t, err, slackOfOps+" is not changed", "missing")
			if strings.Contains(err.Error(), "restore") {
				t.Errorf("sends the person to restore a file that is good: %v", err)
			}
		})
	}
}
