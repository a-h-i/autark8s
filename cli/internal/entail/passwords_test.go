// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

const (
	ingestList  = "kubernetes/ops/apps/lgtm/ingest-htpasswd.sops.yaml"
	kubeRule    = "  - path_regex: kubernetes/.*\\.sops\\.yaml$\n    encrypted_regex: ^(data|stringData)$\n"
	hostsRule   = "  - path_regex: ansible/.*\\.sops\\.yaml$\n"
	opsIngest   = "{ cluster: ops }"
	listsAlloy  = "kind: Kustomization\nresources: [../../../autark8s/controllers/alloy]\n"
	sendMetrics = "telemetry: { signals: [metrics] }\n"
)

func credentialOf(cluster string) string {
	return "kubernetes/" + cluster + "/controllers/" + CredentialFile
}

// line is the list's line for a user, as Envoy Gateway reads it.
func line(user, password string) string {
	sum := sha1.Sum([]byte(password))
	return user + ":{SHA}" + base64.StdEncoding.EncodeToString(sum[:]) + "\n"
}

// addCluster gives the project a cluster with its Flux entry; telemetry is its topology's line, or empty for none.
func addCluster(t *testing.T, root, name, telemetry string) {
	t.Helper()
	others, err := topology.Clusters(root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "topology/clusters/"+name+".yaml", topologytest.Cluster(t, fmt.Sprintf("name: %s\nid: %d\n%s", name, 20+len(others), telemetry)))
	write(t, root, "kubernetes/"+name+"/"+name+".autark8s.yaml", "")
	write(t, root, "kubernetes/"+name+"/controllers/kustomization.yaml", "kind: Kustomization\nresources: []\n")
}

func addLGTM(t *testing.T, root string) {
	t.Helper()
	write(t, root, "kubernetes/ops/apps/kustomization.yaml", "kind: Kustomization\nresources: [lgtm]\n")
	write(t, root, "kubernetes/ops/apps/lgtm/kustomization.yaml", "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\n")
}

// ingestProject has the ingest cluster ops with LGTM, and the clusters app and db, which send metrics to it.
func ingestProject(t *testing.T) (string, tool.Env) {
	t.Helper()
	root, env := sopsProject(t, kubeRule, hostsRule)
	if err := os.CopyFS(filepath.Join(root, "topology", "hosts"), os.DirFS(hosts)); err != nil {
		t.Fatal(err)
	}
	state(t, root, opsIngest)
	for _, name := range []string{"ops", "app", "db"} {
		addCluster(t, root, name, sendMetrics)
	}
	addLGTM(t, root)
	return root, env
}

func seal(t *testing.T, env tool.Env, rel, plain string) {
	t.Helper()
	encrypted, err := secrets.Encrypt(context.Background(), env, rel, []byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(env.Root(), rel), string(encrypted))
}

// sealForOthers encrypts the file at rel to a key nobody here holds.
func sealForOthers(t *testing.T, env tool.Env, rel, plain string) {
	t.Helper()
	_, recipient, err := secrets.AgeKey()
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(env.Root(), ".sops.yaml")
	ours := readFile(t, env.Root(), ".sops.yaml")
	writeFile(t, config, sopsConfigFor(recipient, kubeRule, hostsRule))
	seal(t, env, rel, plain)
	writeFile(t, config, ours)
}

func credentialText(user, password string) string {
	return fmt.Sprintf("kind: Secret\nstringData:\n  username: %q\n  password: %q\n", user, password)
}

func listText(lines string) string {
	return fmt.Sprintf("kind: Secret\nstringData:\n  .htpasswd: %q\n", lines)
}

// decrypted is the values of the Secret at rel as the cluster has them.
func decrypted(t *testing.T, env tool.Env, rel string) map[string]string {
	t.Helper()
	_, values, err := openSecret(context.Background(), env, rel)
	if err != nil {
		t.Fatal(err)
	}
	return values
}

func hostsPasswordOf(t *testing.T, env tool.Env) string {
	t.Helper()
	value, err := secrets.Value(context.Background(), env, project.HostsSecrets, project.HostsPasswordKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(value)
}

// syncFails is the error of planning a sync of the cluster.
func syncFails(t *testing.T, env tool.Env, cluster string) error {
	t.Helper()
	c, err := model.Open(env.Root()).Cluster(cluster)
	if err != nil {
		t.Fatal(err)
	}
	used, err := c.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	_, err = ForSync(t.Context(), env, used, nil)
	return err
}

// synced syncs the clusters one after the other, and returns the passwords that their plans made.
func synced(t *testing.T, env tool.Env, clusters ...string) (made []string) {
	t.Helper()
	for _, cluster := range clusters {
		p := forSync(t, env, cluster)
		made = append(made, p.Passwords.Made...)
		apply(t, env, p)
	}
	return made
}

// secretChanges are the encrypted files that the plan makes or changes.
func secretChanges(p Plan) []string {
	p.Changes = slices.DeleteFunc(slices.Clone(p.Changes), func(c Change) bool { return !c.secret })
	return changes(p)
}

func apply(t *testing.T, env tool.Env, p Plan) {
	t.Helper()
	if err := p.Write(context.Background(), env); err != nil {
		t.Fatal(err)
	}
}

func refuses(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("not refused, want %q", parts)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("got %q, want it to say %q", err, part)
		}
	}
}

func TestTheListGetsOneLinePerUserAndKeepsEveryOtherLine(t *testing.T) {
	for name, c := range map[string]struct {
		list  string
		users map[string]string
		want  string
	}{
		"new users, by name":             {"", map[string]string{"db": "2", "app": "1"}, line("app", "1") + line("db", "2")},
		"a changed password in place":    {"# mine\n" + line("app", "old") + "me:x\n", map[string]string{"app": "1"}, "# mine\n" + line("app", "1") + "me:x\n"},
		"a line that is right is as was": {strings.TrimSuffix(line("app", "1"), "\n"), map[string]string{"app": "1"}, strings.TrimSuffix(line("app", "1"), "\n")},
		"a second line of a user goes":   {line("app", "old") + line("app", "older"), map[string]string{"app": "1"}, line("app", "1")},
		"a list without a last newline":  {"me:x", map[string]string{"app": "1"}, "me:x\n" + line("app", "1")},
		"no users":                       {"me:x\n", nil, "me:x\n"},
		"a user that only starts alike":  {"app2:x\n", map[string]string{"app": "1"}, "app2:x\n" + line("app", "1")},
	} {
		if got := withUsers(c.list, c.users); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestAUserHasALineOnlyUnderItsWholeName(t *testing.T) {
	for _, c := range []struct {
		list string
		want bool
	}{
		{"app:x\n", true},
		{"me:x\napp:y\n", true},
		{"myapp:x\n", false},
		{"app2:x\n", false},
		{"", false},
	} {
		if got := hasLine(c.list, "app"); got != c.want {
			t.Errorf("%q: got %v", c.list, got)
		}
	}
}

func TestAKeyIsReadAsKubernetesReadsItAndWrittenBackWhereItIs(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("new"))
	for name, c := range map[string]struct {
		file  secretFile
		value string
		field string
	}{
		"stringData":              {secretFile{StringData: map[string]string{"k": "plain"}}, "plain", "stringData.k=new"},
		"data":                    {secretFile{Data: map[string]string{"k": "b2xk"}}, "b2xk", "data.k=" + encoded},
		"both: stringData wins":   {secretFile{StringData: map[string]string{"k": "plain"}, Data: map[string]string{"k": "b2xk"}}, "plain", "stringData.k=new"},
		"an empty stringData too": {secretFile{StringData: map[string]string{"k": ""}, Data: map[string]string{"k": "b2xk"}}, "", "stringData.k=new"},
		"neither":                 {secretFile{}, "", "stringData.k=new"},
	} {
		f := c.file.field("k", "new")
		if got := c.file.value("k"); got != c.value || strings.Join(f.Key, ".")+"="+f.Value != c.field {
			t.Errorf("%s: value %q, field %v=%s", name, got, f.Key, f.Value)
		}
	}
}

func TestOnlyABrokenFileIsToldToBeRestored(t *testing.T) {
	for name, err := range map[string]error{"none": nil, "no key": secrets.ErrNoKey, "no sops": exec.ErrNotFound, "stopped": context.Canceled} {
		if got := unreadable("a.yaml", err); got != err {
			t.Errorf("%s: got %v", name, got)
		}
	}
	broken := errors.New("broken")
	got := unreadable("a.yaml", broken)
	refuses(t, got, "a.yaml can't be read", "restore it from git", "broken")
	if !errors.Is(got, broken) {
		t.Error("the cause is lost")
	}
}

func TestEveryWriterGetsItsOwnPasswordAndALineInTheIngestsList(t *testing.T) {
	root, env := ingestProject(t)
	addCluster(t, root, "quiet", "")
	addCluster(t, root, "own", sendMetrics)
	write(t, root, "kubernetes/own/controllers/kustomization.yaml", listsAlloy)

	everyone := []string{"app", "quiet", "own", "ops", "db"}
	if made, want := synced(t, env, everyone...), []string{"app", "hosts", "db"}; !slices.Equal(made, want) {
		t.Fatalf("made %v, want %v", made, want)
	}

	app, db := decrypted(t, env, credentialOf("app")), decrypted(t, env, credentialOf("db"))
	hosts := hostsPasswordOf(t, env)
	if app["username"] != "app" || db["username"] != "db" || len(app["password"]) < 64 || app["password"] == db["password"] || app["password"] == hosts || db["password"] == hosts {
		t.Fatal("the credentials don't each have their cluster's name and a password of their own")
	}
	if got, want := decrypted(t, env, ingestList)[".htpasswd"], line("app", app["password"])+line("hosts", hosts)+line("db", db["password"]); got != want {
		t.Fatalf("list %q, want %q", got, want)
	}
	for _, rel := range []string{credentialOf("app"), credentialOf("db"), project.HostsSecrets, ingestList} {
		raw := readFile(t, root, rel)
		for _, plain := range []string{app["password"], db["password"], hosts, line("app", app["password"])} {
			if !strings.Contains(raw, "ENC[") || strings.Contains(raw, plain) {
				t.Errorf("%s is not encrypted", rel)
			}
		}
	}
	for _, cluster := range everyone {
		if again := forSync(t, env, cluster); len(again.Changes) != 0 || len(again.Passwords.Made) != 0 {
			t.Errorf("a second sync of %s plans %v", cluster, changes(again))
		}
	}
}

func TestAnIngestOutsideTheProjectHasNoWritersToPlan(t *testing.T) {
	root, env := ingestProject(t)
	state(t, root, "{ url: https://x.example.com }")
	for _, cluster := range []string{"ops", "app"} {
		if p := forSync(t, env, cluster); len(secretChanges(p)) != 0 || p.Passwords.Ingest != "" {
			t.Errorf("%s: changes %v, %+v", cluster, changes(p), p.Passwords)
		}
	}
}

func TestAnIngestWithoutLGTMGetsNoList(t *testing.T) {
	root, env := ingestProject(t)
	if err := os.RemoveAll(filepath.Join(root, "kubernetes/ops/apps")); err != nil {
		t.Fatal(err)
	}
	p := forSync(t, env, "ops")
	if !p.Passwords.NoReceiver || p.Passwords.List != "" || slices.ContainsFunc(p.Changes, func(c Change) bool { return c.Path == ingestList }) {
		t.Fatalf("%+v, %v", p.Passwords, changes(p))
	}
}

func TestAListKeepsAPersonsLinesAndGainsOnlyTheMissingWriters(t *testing.T) {
	_, env := ingestProject(t)
	seal(t, env, credentialOf("app"), credentialText("app", "one"))
	seal(t, env, credentialOf("db"), credentialText("db", "two"))
	seal(t, env, project.HostsSecrets, "alloy_ingest_password: three\n")
	seal(t, env, ingestList, listText("me:x\n"+line("app", "one")))

	p := forSync(t, env, "ops")
	if got := secretChanges(p); !slices.Equal(got, []string{"change " + strings.TrimPrefix(ingestList, "kubernetes/")}) {
		t.Fatalf("changes %v", got)
	}
	seal(t, env, ingestList, listText("me:x\n"+line("app", "one")+"late:y\n"))
	apply(t, env, p)
	want := "me:x\n" + line("app", "one") + "late:y\n" + line("db", "two") + line("hosts", "three")
	if got := decrypted(t, env, ingestList)[".htpasswd"]; got != want {
		t.Fatalf("list %q, want %q", got, want)
	}
	if again := forSync(t, env, "ops"); len(again.Changes) != 0 {
		t.Fatalf("a list that is right is planned again: %v", changes(again))
	}
}

func TestAnEmptyPasswordIsFilledInTheBlockThatHasIt(t *testing.T) {
	_, env := ingestProject(t)
	seal(t, env, credentialOf("app"), "kind: Secret\ndata:\n  username: \""+base64.StdEncoding.EncodeToString([]byte("app"))+"\"\n  password: \"\"\n")
	seal(t, env, credentialOf("db"), credentialText("", ""))
	seal(t, env, project.HostsSecrets, "other: kept\nalloy_ingest_password: \"\"\n")
	synced(t, env, "app", "db", "ops")

	s, app, err := openSecret(context.Background(), env, credentialOf("app"))
	if err != nil {
		t.Fatal(err)
	}
	if app["username"] != "app" || app["password"] == "" || len(s.StringData) != 0 {
		t.Fatal("app's password is not in data, where the file had it")
	}
	db := decrypted(t, env, credentialOf("db"))
	if db["username"] != "db" || db["password"] == "" {
		t.Fatal("db has no username and password")
	}
	var hosts map[string]string
	raw, err := secrets.Open(context.Background(), env, project.HostsSecrets)
	if err == nil {
		err = yaml.Unmarshal(raw, &hosts)
	}
	if err != nil || hosts["other"] != "kept" || hosts["alloy_ingest_password"] == "" {
		t.Fatalf("the hosts' other secret is gone, or they have no password: %v", err)
	}
	want := line("app", app["password"]) + line("db", db["password"]) + line("hosts", hosts["alloy_ingest_password"])
	if got := decrypted(t, env, ingestList)[".htpasswd"]; got != want {
		t.Fatalf("list %q, want %q", got, want)
	}
}

func TestAFileThatMayNotBeFilledRefusesThePlan(t *testing.T) {
	for name, c := range map[string]struct {
		cluster string
		arrange func(t *testing.T, env tool.Env)
		says    []string
	}{
		"another user": {"app", func(t *testing.T, env tool.Env) { seal(t, env, credentialOf("app"), credentialText("someone", "")) },
			[]string{credentialOf("app") + " has the user someone, not app, and no password"}},
		"a credential no key opens": {"app", func(t *testing.T, env tool.Env) {
			sealForOthers(t, env, credentialOf("app"), credentialText("app", ""))
		},
			[]string{credentialOf("app") + " holds no password", "admin's key"}},
		"the hosts' file no key opens": {"ops", func(t *testing.T, env tool.Env) {
			sealForOthers(t, env, project.HostsSecrets, "other: x\nalloy_ingest_password: \"\"\n")
		}, []string{project.HostsSecrets + " holds no password", "admin's key"}},
		"a file that is not sops'": {"app", func(t *testing.T, env tool.Env) {
			writeFile(t, filepath.Join(env.Root(), credentialOf("app")), credentialText("app", ""))
		}, []string{credentialOf("app") + " can't be read", "restore it from git"}},
		"a value that is not base64": {"app", func(t *testing.T, env tool.Env) {
			seal(t, env, credentialOf("app"), "data:\n  password: \"!!!\"\n")
		}, []string{credentialOf("app") + ": data.password is not base64"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, env := ingestProject(t)
			c.arrange(t, env)
			refuses(t, syncFails(t, env, c.cluster), c.says...)
		})
	}
}

func TestWhatNoKeyOpensIsNamedAndLeftAsItIs(t *testing.T) {
	t.Run("the list", func(t *testing.T) {
		root, env := ingestProject(t)
		sealForOthers(t, env, ingestList, listText("me:x\n"))
		before := readFile(t, root, ingestList)
		p := forSync(t, env, "ops")
		if !slices.Equal(p.Passwords.Unopened, []string{ingestList}) {
			t.Fatalf("unopened %v", p.Passwords.Unopened)
		}
		apply(t, env, p)
		if readFile(t, root, ingestList) != before {
			t.Error("the list changed")
		}
	})
	t.Run("a credential, before there is a list", func(t *testing.T) {
		root, env := ingestProject(t)
		sealForOthers(t, env, credentialOf("app"), credentialText("app", "one"))
		p := forSync(t, env, "ops")
		if !p.Passwords.NoList || !slices.Equal(p.Passwords.Unopened, []string{credentialOf("app")}) {
			t.Fatalf("%+v", p.Passwords)
		}
		apply(t, env, p)
		if exists(filepath.Join(root, ingestList)) || !exists(filepath.Join(root, project.HostsSecrets)) {
			t.Error("want the hosts' password made and no list, which would lack app")
		}
	})
	t.Run("a credential that may share the user of a line to replace", func(t *testing.T) {
		_, env := ingestProject(t)
		seal(t, env, credentialOf("app"), credentialText("app", "one"))
		sealForOthers(t, env, credentialOf("db"), credentialText("app", "two"))
		seal(t, env, ingestList, listText(line("app", "two")))
		p := forSync(t, env, "ops")
		if !p.Passwords.NoList || !slices.Equal(p.Passwords.Unopened, []string{credentialOf("db")}) {
			t.Fatalf("%+v", p.Passwords)
		}
		if slices.ContainsFunc(p.Changes, func(c Change) bool { return c.Path == ingestList }) {
			t.Error("the list would lose the line db may send with")
		}
	})
}

func TestACredentialMadeByHandWithAnotherUserIsNamedAndNotTouched(t *testing.T) {
	root, env := ingestProject(t)
	write(t, root, "kubernetes/ops/apps/lgtm/alertmanager/team.yaml", "")
	seal(t, env, credentialOf("app"), credentialText("team", "one"))
	seal(t, env, credentialOf("db"), credentialText("other", "two"))
	p := forSync(t, env, "ops")
	want := []ByHand{{"app", "team", true}, {"db", "other", false}}
	if !slices.Equal(p.Passwords.ByHand, want) {
		t.Fatalf("by hand %+v", p.Passwords.ByHand)
	}
	apply(t, env, p)
	if got := decrypted(t, env, ingestList)[".htpasswd"]; got != line("hosts", hostsPasswordOf(t, env)) {
		t.Fatalf("list %q", got)
	}
}

func TestTwoWritersSendingAsOneUserAreRefused(t *testing.T) {
	_, env := ingestProject(t)
	seal(t, env, credentialOf("app"), credentialText("app", "one"))
	seal(t, env, credentialOf("db"), credentialText("app", "two"))
	seal(t, env, ingestList, listText(line("app", "two")))
	refuses(t, syncFails(t, env, "ops"), "two writers send as the user app", credentialOf("db")+" and "+credentialOf("app"))
}

func TestAPasswordMadeAnewDoesNotTakeTheLineAnotherClusterSendsWith(t *testing.T) {
	for name, c := range map[string]struct {
		sync, user, telemetry string
		listsAlloy            bool
		says                  []string
	}{
		"a cluster with signals":          {"app", "app", sendMetrics, false, []string{"two writers send as the user app", credentialOf("old") + " and " + credentialOf("app")}},
		"a cluster with its own Alloy":    {"app", "app", "", true, []string{"two writers send as the user app"}},
		"a cluster under the hosts' name": {"ops", "hosts", sendMetrics, false, []string{"two writers send as the user hosts", credentialOf("old") + " and " + project.HostsSecrets}},
		"a cluster that no longer sends":  {"app", "app", "", false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			root, env := ingestProject(t)
			addCluster(t, root, "old", c.telemetry)
			if c.listsAlloy {
				write(t, root, "kubernetes/old/controllers/kustomization.yaml", listsAlloy)
			}
			seal(t, env, credentialOf("old"), credentialText(c.user, "theirs"))
			seal(t, env, ingestList, listText(line(c.user, "theirs")))
			err := syncFails(t, env, c.sync)
			if c.says != nil {
				refuses(t, err, c.says...)
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func forHosts(t *testing.T, env tool.Env) (Plan, string, error) {
	t.Helper()
	settings, err := model.Open(env.Root()).Settings()
	if err != nil {
		t.Fatal(err)
	}
	ingest, address, err := settings.HostIngest()
	if err != nil {
		t.Fatal(err)
	}
	return ForHosts(t.Context(), env, ingest, address)
}

func TestTheHostsMissingPasswordIsMadeWithAListThatIsWhole(t *testing.T) {
	_, env := ingestProject(t)
	seal(t, env, credentialOf("app"), credentialText("app", "one"))
	p, byHand, err := forHosts(t, env)
	if err != nil || byHand != "" || !slices.Equal(p.Passwords.Made, []string{"hosts"}) {
		t.Fatalf("made %v, by hand %q, %v", p.Passwords.Made, byHand, err)
	}
	apply(t, env, p)
	if got, want := decrypted(t, env, ingestList)[".htpasswd"], line("app", "one")+line("hosts", hostsPasswordOf(t, env)); got != want {
		t.Fatalf("list %q, want %q", got, want)
	}
	again, byHand, err := forHosts(t, env)
	if err != nil || byHand != "" || len(again.Changes) != 0 {
		t.Fatalf("with a password: %v, %q, %v", changes(again), byHand, err)
	}
}

func TestTheHostsPasswordIsNotMadeForAnIngestOutsideTheProjectOrForNone(t *testing.T) {
	root, env := ingestProject(t)
	state(t, root, "{ url: https://x.example.com }")
	p, byHand, err := forHosts(t, env)
	if err != nil || len(p.Changes) != 0 || !strings.Contains(byHand, "autark8s secret new "+project.HostsSecrets) {
		t.Fatalf("outside: %v, %q, %v", changes(p), byHand, err)
	}
	state(t, root, "")
	p, byHand, err = forHosts(t, env)
	if err != nil || len(p.Changes) != 0 || byHand != "" {
		t.Fatalf("no ingest: %v, %q, %v", changes(p), byHand, err)
	}
}

func TestAPasswordThatAppearedSinceThePlanIsKeptAndNothingIsWritten(t *testing.T) {
	root, env := ingestProject(t)
	p := forSync(t, env, "db")
	seal(t, env, credentialOf("db"), credentialText("db", "theirs"))
	err := p.Write(context.Background(), env)
	refuses(t, err, credentialOf("db")+" got a password while this ran")
	if decrypted(t, env, credentialOf("db"))["password"] != "theirs" || exists(filepath.Join(root, ingestList)) {
		t.Fatal("the run wrote something")
	}
}

func TestOverwriteFillsAPasswordThatWasEditedSinceThePlan(t *testing.T) {
	_, env := ingestProject(t)
	seal(t, env, credentialOf("db"), credentialText("", ""))
	p := forSync(t, env, "db")
	seal(t, env, credentialOf("db"), credentialText("db", "theirs"))
	if _, err := p.Overwrite(t.Context(), env); err != nil {
		t.Fatal(err)
	}
	db := decrypted(t, env, credentialOf("db"))
	if db["username"] != "db" || db["password"] == "" || db["password"] == "theirs" {
		t.Error("db's password is not the one that was made")
	}
	if got := decrypted(t, env, ingestList)[".htpasswd"]; !strings.Contains(got, line("db", db["password"])) {
		t.Error("the list does not have db's password")
	}
}

func TestOverwriteRefusesASecretToCreateThatIsThere(t *testing.T) {
	root, env := ingestProject(t)
	p := forSync(t, env, "db")
	seal(t, env, credentialOf("db"), credentialText("db", "theirs"))
	if _, err := p.Overwrite(t.Context(), env); !errors.Is(err, project.ErrExists) || !strings.Contains(err.Error(), credentialOf("db")) {
		t.Errorf("got %v", err)
	}
	if decrypted(t, env, credentialOf("db"))["password"] != "theirs" || exists(filepath.Join(root, ingestList)) {
		t.Error("the run wrote something")
	}
}

func TestOverwriteRefusesTwoSecretsThatAreOneFile(t *testing.T) {
	root, env := ingestProject(t)
	seal(t, env, credentialOf("db"), credentialText("", ""))
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, ingestList)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, credentialOf("db")), filepath.Join(root, ingestList)); err != nil {
		t.Fatal(err)
	}
	p := forSync(t, env, "db")
	before := tree(t, root)
	_, err := p.Overwrite(t.Context(), env)
	refuses(t, err, credentialOf("db"), ingestList, "are the same file")
	if !maps.Equal(before, tree(t, root)) {
		t.Error("a refused plan wrote a file")
	}
}

func TestPasswordsAreNotMadeWhileAnotherCommandMakesThem(t *testing.T) {
	root, env := ingestProject(t)
	p := forSync(t, env, "db")
	unlock, err := lock(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := p.Write(ctx, env); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if exists(filepath.Join(root, ingestList)) {
		t.Fatal("written under another's lock")
	}
	unlock()
	apply(t, env, p)
}

func TestAClustersPlanBringsItsOwnUserIntoTheList(t *testing.T) {
	_, env := sopsProject(t, kubeRule, hostsRule)
	root := env.Root()
	if err := os.CopyFS(filepath.Join(root, "topology", "hosts"), os.DirFS(hosts)); err != nil {
		t.Fatal(err)
	}
	state(t, root, opsIngest)
	setNodes(t, root, "w1: { host: h1, storage_pool: vms }")
	write(t, root, "kubernetes/t/t.autark8s.yaml", "")
	write(t, root, ownFile, "kind: Kustomization\nresources: []\n")
	addCluster(t, root, "ops", sendMetrics)
	addCluster(t, root, "db", sendMetrics)
	addLGTM(t, root)
	seal(t, env, credentialOf("t"), credentialText("t", "one"))
	seal(t, env, credentialOf("db"), credentialText("db", "two"))
	seal(t, env, ingestList, listText("me:x\n"))

	p := forSync(t, env, "t")
	if len(p.Passwords.Made) != 0 {
		t.Fatalf("made %v", p.Passwords.Made)
	}
	apply(t, env, p)
	want := "me:x\n" + line("t", "one")
	if got := decrypted(t, env, ingestList)[".htpasswd"]; got != want {
		t.Fatalf("list %q, want %q", got, want)
	}
}
