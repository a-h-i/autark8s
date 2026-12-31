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

func forWriters(t *testing.T, env tool.Env) Plan {
	t.Helper()
	p, err := ForWriters(context.Background(), env, project.Ingest{Cluster: "ops"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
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

	p := forWriters(t, env)
	if want := []string{"app", "db", "hosts"}; !slices.Equal(p.Passwords.Made, want) || p.Passwords.List != ingestList {
		t.Fatalf("made %v, list %q", p.Passwords.Made, p.Passwords.List)
	}
	want := []string{"create app/controllers/" + CredentialFile, "create db/controllers/" + CredentialFile,
		"create " + project.HostsSecrets, "create " + strings.TrimPrefix(ingestList, "kubernetes/")}
	if got := changes(p); !slices.Equal(got, want) {
		t.Fatalf("changes %v", got)
	}
	apply(t, env, p)

	app, db := decrypted(t, env, credentialOf("app")), decrypted(t, env, credentialOf("db"))
	hosts := hostsPasswordOf(t, env)
	if app["username"] != "app" || db["username"] != "db" || len(app["password"]) < 64 || app["password"] == db["password"] || app["password"] == hosts || db["password"] == hosts {
		t.Fatal("the credentials don't each have their cluster's name and a password of their own")
	}
	if got, want := decrypted(t, env, ingestList)[".htpasswd"], line("app", app["password"])+line("db", db["password"])+line("hosts", hosts); got != want {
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
	if again := forWriters(t, env); len(again.Changes) != 0 || len(again.Passwords.Made) != 0 {
		t.Fatalf("a second run plans %v", changes(again))
	}
}

func TestAnIngestOutsideTheProjectHasNoWritersToPlan(t *testing.T) {
	_, env := ingestProject(t)
	p, err := ForWriters(context.Background(), env, project.Ingest{URL: "https://x.example.com"}, nil)
	if err != nil || len(p.Changes) != 0 || p.Passwords.Ingest != "" {
		t.Fatalf("changes %v, %+v, %v", changes(p), p.Passwords, err)
	}
}

func TestAnIngestWithoutLGTMGetsNoList(t *testing.T) {
	root, env := ingestProject(t)
	if err := os.RemoveAll(filepath.Join(root, "kubernetes/ops/apps")); err != nil {
		t.Fatal(err)
	}
	p := forWriters(t, env)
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

	p := forWriters(t, env)
	if got := changes(p); !slices.Equal(got, []string{"change " + strings.TrimPrefix(ingestList, "kubernetes/")}) {
		t.Fatalf("changes %v", got)
	}
	seal(t, env, ingestList, listText("me:x\n"+line("app", "one")+"late:y\n"))
	apply(t, env, p)
	want := "me:x\n" + line("app", "one") + "late:y\n" + line("db", "two") + line("hosts", "three")
	if got := decrypted(t, env, ingestList)[".htpasswd"]; got != want {
		t.Fatalf("list %q, want %q", got, want)
	}
	if again := forWriters(t, env); len(again.Changes) != 0 {
		t.Fatalf("a list that is right is planned again: %v", changes(again))
	}
}

func TestAnEmptyPasswordIsFilledInTheBlockThatHasIt(t *testing.T) {
	_, env := ingestProject(t)
	seal(t, env, credentialOf("app"), "kind: Secret\ndata:\n  username: \""+base64.StdEncoding.EncodeToString([]byte("app"))+"\"\n  password: \"\"\n")
	seal(t, env, credentialOf("db"), credentialText("", ""))
	seal(t, env, project.HostsSecrets, "other: kept\nalloy_ingest_password: \"\"\n")
	apply(t, env, forWriters(t, env))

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
		arrange func(t *testing.T, env tool.Env)
		says    []string
	}{
		"another user": {func(t *testing.T, env tool.Env) { seal(t, env, credentialOf("app"), credentialText("someone", "")) },
			[]string{credentialOf("app") + " has the user someone, not app, and no password"}},
		"a credential no key opens": {func(t *testing.T, env tool.Env) {
			sealForOthers(t, env, credentialOf("app"), credentialText("app", ""))
		},
			[]string{credentialOf("app") + " holds no password", "admin's key"}},
		"the hosts' file no key opens": {func(t *testing.T, env tool.Env) {
			sealForOthers(t, env, project.HostsSecrets, "other: x\nalloy_ingest_password: \"\"\n")
		}, []string{project.HostsSecrets + " holds no password", "admin's key"}},
		"a file that is not sops'": {func(t *testing.T, env tool.Env) {
			writeFile(t, filepath.Join(env.Root(), credentialOf("app")), credentialText("app", ""))
		}, []string{credentialOf("app") + " can't be read", "restore it from git"}},
		"a value that is not base64": {func(t *testing.T, env tool.Env) {
			seal(t, env, credentialOf("app"), "data:\n  password: \"!!!\"\n")
		}, []string{credentialOf("app") + ": data.password is not base64"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, env := ingestProject(t)
			c.arrange(t, env)
			_, err := ForWriters(context.Background(), env, project.Ingest{Cluster: "ops"}, nil)
			refuses(t, err, c.says...)
		})
	}
}

func TestWhatNoKeyOpensIsNamedAndLeftAsItIs(t *testing.T) {
	t.Run("the list", func(t *testing.T) {
		root, env := ingestProject(t)
		sealForOthers(t, env, ingestList, listText("me:x\n"))
		before := readFile(t, root, ingestList)
		p := forWriters(t, env)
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
		p := forWriters(t, env)
		if !p.Passwords.NoList || !slices.Equal(p.Passwords.Unopened, []string{credentialOf("app")}) {
			t.Fatalf("%+v", p.Passwords)
		}
		apply(t, env, p)
		if exists(filepath.Join(root, ingestList)) || !exists(filepath.Join(root, credentialOf("db"))) {
			t.Error("want db's password made and no list, which would lack app")
		}
	})
	t.Run("a credential that may share the user of a line to replace", func(t *testing.T) {
		_, env := ingestProject(t)
		seal(t, env, credentialOf("app"), credentialText("app", "one"))
		sealForOthers(t, env, credentialOf("db"), credentialText("app", "two"))
		seal(t, env, ingestList, listText(line("app", "two")))
		p := forWriters(t, env)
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
	p := forWriters(t, env)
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
	_, err := ForWriters(context.Background(), env, project.Ingest{Cluster: "ops"}, nil)
	refuses(t, err, "two writers send as the user app", credentialOf("db")+" and "+credentialOf("app"))
}

func TestAPasswordMadeAnewDoesNotTakeTheLineAnotherClusterSendsWith(t *testing.T) {
	for name, c := range map[string]struct {
		user, telemetry string
		listsAlloy      bool
		says            []string
	}{
		"a cluster with signals":          {"app", sendMetrics, false, []string{"two writers send as the user app", credentialOf("old") + " and " + credentialOf("app")}},
		"a cluster with its own Alloy":    {"app", "", true, []string{"two writers send as the user app"}},
		"a cluster under the hosts' name": {"hosts", sendMetrics, false, []string{"two writers send as the user hosts", credentialOf("old") + " and " + project.HostsSecrets}},
		"a cluster that no longer sends":  {"app", "", false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			root, env := ingestProject(t)
			addCluster(t, root, "old", c.telemetry)
			if c.listsAlloy {
				write(t, root, "kubernetes/old/controllers/kustomization.yaml", listsAlloy)
			}
			seal(t, env, credentialOf("old"), credentialText(c.user, "theirs"))
			seal(t, env, ingestList, listText(line(c.user, "theirs")))
			_, err := ForWriters(context.Background(), env, project.Ingest{Cluster: "ops"}, nil)
			if c.says != nil {
				refuses(t, err, c.says...)
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAClusterNamedHostsKeepsItsLineAndTheHostsAreLeftToAPerson(t *testing.T) {
	root, env := ingestProject(t)
	addCluster(t, root, "hosts", sendMetrics)
	seal(t, env, ingestList, listText(line("hosts", "theirs")))
	p := forWriters(t, env)
	if !slices.Equal(p.Passwords.ByHand, []ByHand{{"hosts", "hosts", true}}) || slices.Contains(p.Passwords.Made, "hosts") {
		t.Fatalf("%+v", p.Passwords)
	}
	apply(t, env, p)
	got := decrypted(t, env, ingestList)[".htpasswd"]
	if !strings.HasPrefix(got, line("hosts", "theirs")) || strings.Count(got, "hosts:") != 1 {
		t.Fatalf("list %q", got)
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
	p := forWriters(t, env)
	seal(t, env, credentialOf("db"), credentialText("db", "theirs"))
	err := p.Write(context.Background(), env)
	refuses(t, err, credentialOf("db")+" got a password while this ran")
	if decrypted(t, env, credentialOf("db"))["password"] != "theirs" || exists(filepath.Join(root, ingestList)) || exists(filepath.Join(root, credentialOf("app"))) {
		t.Fatal("the run wrote something")
	}
}

func TestPasswordsAreNotMadeWhileAnotherCommandMakesThem(t *testing.T) {
	root, env := ingestProject(t)
	p := forWriters(t, env)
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

func TestTheIngestsOwnPlanListsEveryWriterBeforeItRunsLGTM(t *testing.T) {
	_, env := sopsProject(t, kubeRule, hostsRule)
	root := env.Root()
	if err := os.CopyFS(filepath.Join(root, "topology", "hosts"), os.DirFS(hosts)); err != nil {
		t.Fatal(err)
	}
	state(t, root, "{ cluster: t }")
	setNodes(t, root, "w1: { host: h1, storage_pool: vms }")
	write(t, root, "kubernetes/t/t.autark8s.yaml", "")
	write(t, root, ownFile, "kind: Kustomization\nresources: []\n")
	addCluster(t, root, "app", sendMetrics)
	// The LGTM folder is there, and the cluster's apps do not list it yet.
	write(t, root, "kubernetes/t/apps/lgtm/kustomization.yaml", "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\n")
	seal(t, env, credentialOf("app"), credentialText("app", "one"))
	seal(t, env, project.HostsSecrets, "alloy_ingest_password: two\n")

	c, err := model.Open(root).Cluster("t")
	if err != nil {
		t.Fatal(err)
	}
	used, err := c.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	p, err := ForReceiver(context.Background(), env, used, nil)
	if err != nil {
		t.Fatal(err)
	}
	list := "kubernetes/t/apps/lgtm/ingest-htpasswd.sops.yaml"
	if p.Passwords.List != list || p.Passwords.NoReceiver {
		t.Fatalf("%+v", p.Passwords)
	}
	apply(t, env, p)
	if got, want := decrypted(t, env, list)[".htpasswd"], line("app", "one")+line("hosts", "two"); got != want {
		t.Fatalf("list %q, want %q", got, want)
	}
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

	p, err := forCluster(root, "t", nil)
	if err == nil {
		err = p.WithIngestList(context.Background(), env)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Passwords.Made) != 0 {
		t.Fatalf("made %v", p.Passwords.Made)
	}
	apply(t, env, p)
	want := "me:x\n" + line("t", "one")
	if got := decrypted(t, env, ingestList)[".htpasswd"]; got != want {
		t.Fatalf("list %q, want %q", got, want)
	}
}

func TestANewAddressIsSentEveryCredentialTheProjectHasButTheIngestsOwn(t *testing.T) {
	root, _ := ingestProject(t)
	ingest := project.Ingest{Cluster: "ops"}
	got, err := ResentTo(root, ingest, "https://new.example.com")
	if err != nil || got.Address != "" || got.Files != nil {
		t.Fatalf("with no credentials: %+v, %v", got, err)
	}
	write(t, root, credentialOf("app"), credential)
	write(t, root, credentialOf("ops"), credential)
	write(t, root, project.HostsSecrets, "alloy_ingest_password: ENC[x]\n")
	got, err = ResentTo(root, ingest, "https://new.example.com")
	if err != nil || got.Address != "https://new.example.com" || !slices.Equal(got.Files, []string{credentialOf("app"), project.HostsSecrets}) {
		t.Fatalf("%+v, %v", got, err)
	}
}
