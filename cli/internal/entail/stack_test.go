// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const (
	stackFolder = "kubernetes/t/apps/lgtm/"
	stackOwn    = stackFolder + "kustomization.yaml"
	alertsFile  = "kubernetes/t/configs/platform-monitoring/kustomization.yaml"
	noSuchList  = stackFolder + "ingest-htpasswd.sops.yaml"
)

// forSync is ForSync of the cluster of the project of env, as it is.
func forSync(t *testing.T, env tool.Env, cluster string) Plan {
	t.Helper()
	c, err := model.Open(env.Root()).Cluster(cluster)
	if err != nil {
		t.Fatal(err)
	}
	used, err := c.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	p, err := ForSync(context.Background(), env, used, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// waiting is a project whose ingest is the cluster t, with a folder of its own that takes in the platform's stack. No writer has a
// password.
func waiting(t *testing.T) string {
	t.Helper()
	root := withIngest(t, "{ cluster: t }")
	write(t, root, ownFile, "kind: Kustomization\nresources: [../../autark8s/controllers/envoy-gateway]\n")
	write(t, root, appsFile, "kind: Kustomization\nresources: []\n")
	write(t, root, alertsFile, "kind: Kustomization\nresources: []\n")
	write(t, root, stackOwn, "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\n")
	return root
}

// waitsFor is what the stack of t waits for, but for its list of users.
func waitsFor(t *testing.T, root string) []Missing {
	t.Helper()
	s, err := StackNotes(root)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(s.Missing, func(m Missing) bool { return m.File == noSuchList })
}

func TestAStackWaitsForEveryFileItsKustomizationsName(t *testing.T) {
	root := waiting(t)
	if got := waitsFor(t, root); len(got) != 0 {
		t.Fatalf("a folder that names no file waits for %+v", got)
	}
	write(t, root, stackOwn, `kind: Kustomization
resources: [../../../autark8s/apps/lgtm, https://example.com/x.yaml, github.com/o/p?ref=v1]
bases: [mine]
openapi: { path: schema.json }
patches: [{ path: a@patch.yaml }, { patch: "in: place" }]
configMapGenerator: [{ name: x, files: [key=a-file.txt], envs: [an.env] }]
`)
	write(t, root, stackFolder+"mine/kustomization.yaml", "kind: Kustomization\nresources: [nested.yaml]\n")
	want := map[string]string{
		stackFolder + "mine/nested.yaml": stackFolder + "mine/kustomization.yaml",
		stackFolder + "a@patch.yaml":     stackOwn,
		stackFolder + "schema.json":      stackOwn,
		stackFolder + "a-file.txt":       stackOwn,
		stackFolder + "an.env":           stackOwn,
	}
	got := map[string]string{}
	for _, m := range waitsFor(t, root) {
		if m.Lack != NoFile {
			t.Errorf("%s lacks %d", m.File, m.Lack)
		}
		got[m.File] = m.NamedBy
	}
	if !maps.Equal(got, want) {
		t.Errorf("waits for %v\nwant %v", got, want)
	}
}

func TestAStackWaitsForThePlatforms(t *testing.T) {
	root := waiting(t)
	write(t, root, stackOwn, "kind: Kustomization\nresources: []\n")
	if got, want := waitsFor(t, root), []Missing{{Lack: NoPlatform, File: stackOwn}}; !reflect.DeepEqual(got, want) {
		t.Errorf("waits for %+v, want %+v", got, want)
	}
}

func TestAStackWaitsForEachValueOfItsStoreThatIsEmptyOrTheStarters(t *testing.T) {
	root := waiting(t)
	write(t, root, stackOwn, "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm, object-storage.yaml]\n")
	file := stackFolder + storeFile
	write(t, root, file, `data:
  S3_ENDPOINT: s3.mine.example.net
  S3_REGION: region-1
  S3_BUCKET_MIMIR: ""
  S3_BUCKET_LOKI: example-observability-loki
`)
	want := []Missing{{Lack: StartersValue, File: file, Keys: []string{"S3_BUCKET_LOKI", "S3_BUCKET_MIMIR", "S3_BUCKET_TEMPO"}}}
	if got := waitsFor(t, root); !reflect.DeepEqual(got, want) {
		t.Errorf("waits for %+v, want %+v", got, want)
	}
}

func TestAStackDoesNotWaitForASlackFileThatIsListedAndGone(t *testing.T) {
	root := waiting(t)
	write(t, root, stackOwn, "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm, "+SlackFile+"]\n")
	if got := waitsFor(t, root); len(got) != 0 {
		t.Errorf("waits for %+v", got)
	}
}

func TestWithoutAKeyTheMissingListIsForAnAdminOnceAWriterHasAPassword(t *testing.T) {
	root := waiting(t)
	addCluster(t, root, "app", sendMetrics)
	for _, want := range []Lack{NoPassword, NeedsAdmin} {
		s, err := StackNotes(root)
		if err != nil {
			t.Fatal(err)
		}
		if list := (Missing{Lack: want, File: noSuchList}); !reflect.DeepEqual(s.Missing, []Missing{list}) {
			t.Errorf("waits for %+v, want %+v", s.Missing, list)
		}
		write(t, root, credentialOf("app"), "stringData: { username: app, password: \"ENC[x]\" }\n")
	}
}

func TestTheStartersHostInACommentIsNoValue(t *testing.T) {
	root := waiting(t)
	write(t, root, stackOwn, "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm, object-storage-egress.yaml]\n")
	file := stackFolder + storeEgressFile
	write(t, root, file, "spec: {to: s3.region-1.example.com}\n")
	if got, want := waitsFor(t, root), []Missing{{Lack: StartersHost, File: file, Host: "s3.region-1.example.com"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("waits for %+v, want %+v", got, want)
	}
	write(t, root, file, "# was s3.region-1.example.com\nspec: {to: s3.mine.example.net}\n")
	if got := waitsFor(t, root); len(got) != 0 {
		t.Errorf("waits for %+v", got)
	}
}

func TestAStackThatWaitsForNothingIsListedOnce(t *testing.T) {
	root := waiting(t)
	write(t, root, noSuchList, "stringData:\n  .htpasswd: ENC[x]\n")
	if p := sync(t, root); !p.Stack.Listed || !strings.Contains(read(t, root, appsFile), "lgtm") {
		t.Fatalf("not listed: %+v", p.Stack)
	}
	if p, err := forCluster(root, "t", nil); err != nil || len(p.Changes) > 0 || p.Stack.Cluster != "" {
		t.Errorf("a second sync: %+v, %v, %+v", changes(p), err, p.Stack)
	}
}

// waitingForGateway is a project with a key, whose ingest is the cluster t. Its stack waits for the gateway alone, and its writers app and
// hosts have the passwords one and two.
func waitingForGateway(t *testing.T) (string, tool.Env) {
	t.Helper()
	_, env := sopsProject(t, kubeRule, hostsRule)
	root := env.Root()
	if err := os.CopyFS(filepath.Join(root, "topology", "hosts"), os.DirFS(hosts)); err != nil {
		t.Fatal(err)
	}
	state(t, root, "{ cluster: t }")
	setNodes(t, root, "w1: { host: h1, storage_pool: vms }")
	write(t, root, "kubernetes/t/t.autark8s.yaml", "")
	write(t, root, ownFile, "kind: Kustomization\nresources: []\n")
	write(t, root, appsFile, "kind: Kustomization\nresources: []\n")
	write(t, root, alertsFile, "kind: Kustomization\nresources: []\n")
	write(t, root, stackOwn, "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\n")
	addCluster(t, root, "app", sendMetrics)
	seal(t, env, credentialOf("app"), credentialText("app", "one"))
	seal(t, env, project.HostsSecrets, "alloy_ingest_password: two\n")
	return root, env
}

func TestTheSyncThatListsAStackMakesItsList(t *testing.T) {
	root, env := waitingForGateway(t)
	p := forSync(t, env, "t")
	if p.Stack.Listed || p.Passwords.List != "" || !p.Passwords.NoReceiver {
		t.Fatalf("a stack without the gateway: %+v, %+v", p.Stack, p.Passwords)
	}
	write(t, root, ownFile, "kind: Kustomization\nresources: [../../autark8s/controllers/envoy-gateway]\n")
	p = forSync(t, env, "t")
	if !p.Stack.Listed || p.Passwords.List != noSuchList || p.Passwords.NoReceiver {
		t.Fatalf("%+v, %+v", p.Stack, p.Passwords)
	}
	apply(t, env, p)
	if got, want := decrypted(t, env, noSuchList)[".htpasswd"], line("app", "one")+line("hosts", "two"); got != want {
		t.Errorf("list %q, want %q", got, want)
	}
}

func TestAListThatIsThereGetsItsWritersWhileTheStackWaits(t *testing.T) {
	_, env := waitingForGateway(t)
	seal(t, env, noSuchList, listText(line("app", "one")))
	p := forSync(t, env, "t")
	if p.Stack.Listed || p.Passwords.NoReceiver {
		t.Fatalf("%+v, %+v", p.Stack, p.Passwords)
	}
	apply(t, env, p)
	if got, want := decrypted(t, env, noSuchList)[".htpasswd"], line("app", "one")+line("hosts", "two"); got != want {
		t.Errorf("list %q, want %q", got, want)
	}
}

// The person's folder is judged before the stack is listed, not by the sync after.
func TestAStackWithAPatchThatDropsThePeriodsIsNotListed(t *testing.T) {
	root := waiting(t)
	write(t, root, "autark8s.yaml", strings.Replace(read(t, root, "autark8s.yaml"), "ingest: { cluster: t }", "ingest: { cluster: t }, retention: { clusters: { logs: 7d } }", 1))
	write(t, root, noSuchList, "stringData:\n  .htpasswd: ENC[x]\n")
	write(t, root, stackOwn, "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\npatches: [{ path: mine.yaml }]\n")
	write(t, root, stackFolder+"mine.yaml", "kind: HelmRelease\nmetadata: { name: loki }\nspec: { valuesFrom: null }\n")
	if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), "mine.yaml") {
		t.Errorf("got %v, want a refusal that names the patch", err)
	}
}

func TestAStackReachedThroughBasesRuns(t *testing.T) {
	root := waiting(t)
	write(t, root, appsFile, "kind: Kustomization\nbases: [lgtm]\n")
	before := read(t, root, appsFile)
	if p := sync(t, root); p.Stack.Cluster != "" || read(t, root, appsFile) != before {
		t.Errorf("a stack that runs is taken for one that does not: %+v", p.Stack)
	}
}
