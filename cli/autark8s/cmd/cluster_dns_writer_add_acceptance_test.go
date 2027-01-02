// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"
	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// The acceptance tests of `cluster dns writer add`: the identity and the credentials that the cluster ci writes DNS with.

const (
	writerFile     = "kubernetes/ci/controllers/dns-main.sops.yaml"
	writerCluster  = "topology/clusters/ci.yaml"
	writerIdentity = "ci-writer@example.com"
	firstID        = "made-up-id-one"
	firstToken     = "made-up-token-one"
	secondID       = "made-up-id-two"
	secondToken    = "made-up-token-two"
	projectID      = "made-up-project-id"
)

// writerProject is the DNS project with a throwaway age key and the real sops, but for sync, whose sops stays the stub.
type writerProject struct {
	syncProject
	stubPath, realPath string
}

func newWriterProject(t *testing.T) writerProject {
	t.Helper()
	real, err := exec.LookPath("sops")
	if err != nil {
		t.Skip("sops is not installed")
	}
	p, _ := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	dnstest.Describes(t, "fake")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	key, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_AGE_KEY", key.String())
	p.write(t, ".sops.yaml", "creation_rules:\n"+
		"  - path_regex: ^kubernetes/ci/.*\\.sops\\.yaml$\n    encrypted_regex: ^(data|stringData)$\n    age: "+key.Recipient().String()+"\n"+
		"  - path_regex: \\.sops\\.yaml$\n    age: "+key.Recipient().String()+"\n")
	bin := t.TempDir()
	if err := os.Symlink(real, filepath.Join(bin, "sops")); err != nil {
		t.Fatal(err)
	}
	w := writerProject{p, os.Getenv("PATH"), bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	t.Setenv("PATH", w.realPath)
	w.encrypt(t, "dns/main.sops.yaml", "key_id: "+projectID+"\ntoken: "+dnstest.Credential+"\n")
	return w
}

// encrypt writes the text to the file at rel, encrypted by the project's rule for it.
func (p writerProject) encrypt(t *testing.T, rel, text string) {
	t.Helper()
	encrypted, err := secrets.Encrypt(t.Context(), tooltest.Env(t, p.root), rel, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	p.write(t, rel, string(encrypted))
}

// hasWriterByHand gives ci a writer file that was made by hand, holding the first credentials.
func (p writerProject) hasWriterByHand(t *testing.T) {
	t.Helper()
	p.encrypt(t, writerFile, "apiVersion: v1\nkind: Secret\nmetadata: { name: dns-main, namespace: external-dns }\nstringData: { key_id: "+firstID+", token: "+firstToken+", session: made-by-hand }\n")
}

// statesIdentity gives ci the identity in its topology file.
func (p writerProject) statesIdentity(t *testing.T) {
	t.Helper()
	was := p.read(t, writerCluster)
	is := strings.Replace(was, "app_zones: [dev.example.com]", "app_zones: [dev.example.com], writers: { main: "+writerIdentity+" }", 1)
	if is == was {
		t.Fatalf("no app zones in:\n%s", was)
	}
	p.write(t, writerCluster, is)
}

// add runs cluster dns writer add for ci, and fails the test when a made-up credential is in the output or readable in the project.
func (p writerProject) add(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	out, err := runIn(t, in, append([]string{"--project", p.root, "cluster", "dns", "writer", "add", "ci"}, args...)...)
	said := out
	if err != nil {
		said += err.Error()
	}
	tree := projectTree(t, p.root)
	for _, value := range []string{firstID, firstToken, secondID, secondToken, projectID, dnstest.Credential} {
		if strings.Contains(said, value) {
			t.Error("a credential is in the output")
		}
		for path, text := range tree {
			if strings.Contains(text, value) {
				t.Errorf("a credential is readable in %s", path)
			}
		}
	}
	return out, err
}

func (p writerProject) must(t *testing.T, in io.Reader, args ...string) string {
	t.Helper()
	out, err := p.add(t, in, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out
}

// refused runs add, and checks that it is refused before it asks anything, naming each of named, with the project as it was.
func (p writerProject) refused(t *testing.T, in io.Reader, args []string, named ...string) string {
	t.Helper()
	before := projectTree(t, p.root)
	out, err := p.add(t, in, args...)
	if err == nil {
		t.Fatalf("accepted:\n%s", out)
	}
	contains(t, err.Error(), named...)
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a refused run changed the project")
	}
	return out + err.Error()
}

// holds checks the whole of the writer's Secret, and that after a sync the cluster lists it and runs an external-dns for it.
func (p writerProject) holds(t *testing.T, want map[string]string) {
	t.Helper()
	raw, err := secrets.Open(t.Context(), tooltest.Env(t, p.root), writerFile)
	if err != nil {
		t.Fatal(err)
	}
	var secret struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
		Metadata   struct {
			Name      string `yaml:"name"`
			Namespace string `yaml:"namespace"`
		} `yaml:"metadata"`
		StringData map[string]string `yaml:"stringData"`
	}
	if err := yaml.Unmarshal(raw, &secret); err != nil {
		t.Fatal("the writer file is not YAML")
	}
	if secret.APIVersion != "v1" {
		t.Errorf("the writer file has apiVersion %q", secret.APIVersion)
	}
	if secret.Kind != "Secret" || secret.Metadata.Name != "dns-main" || secret.Metadata.Namespace != "external-dns" {
		t.Errorf("the writer file is a %s %s/%s", secret.Kind, secret.Metadata.Namespace, secret.Metadata.Name)
	}
	if !maps.Equal(secret.StringData, want) {
		t.Errorf("the writer file holds %v, with other values or keys than were given", slices.Sorted(maps.Keys(secret.StringData)))
	}
	p.synced(t)
	contains(t, p.read(t, "kubernetes/ci/controllers/kustomization.yaml"), "- dns-main.sops.yaml")
	contains(t, p.read(t, "kubernetes/ci/controllers/generated/external-dns-main/kustomization.yaml"), "nameSuffix: -main")
}

// identity is what ci's topology file states for main.
func (p writerProject) identity(t *testing.T) string {
	t.Helper()
	var c struct {
		DNS struct {
			Writers map[string]string `yaml:"writers"`
		} `yaml:"dns"`
	}
	if err := yaml.Unmarshal([]byte(p.read(t, writerCluster)), &c); err != nil {
		t.Fatal(err)
	}
	return c.DNS.Writers["main"]
}

// nextSyncGrants checks that a sync would grant ci's zones to the identity.
func (p writerProject) nextSyncGrants(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", p.stubPath)
	defer t.Setenv("PATH", p.realPath)
	out, err := p.sync(t, noTerminal(), "--verbose")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out,
		"dns: would grant "+writerIdentity+" the right to write ci.infra.example.com",
		"dns: would grant "+writerIdentity+" the right to write dev.example.com")
}

// typed is a terminal where each line is an answer: like a real one, it gives one line a read.
func typed(lines ...string) io.Reader {
	return interact.AsTerminal(readerFunc(func(b []byte) (int, error) {
		if len(lines) == 0 {
			return 0, io.EOF
		}
		n := copy(b, lines[0]+"\n")
		lines = lines[1:]
		return n, nil
	}))
}

// asksNothing holds when the output has no question in it: of a credential, an identity or a yes.
func asksNothing(t *testing.T, out string) {
	t.Helper()
	for _, question := range []string{"(hidden)", "[y/N]", "choose", "writer identity"} {
		if strings.Contains(out, question) {
			t.Errorf("it asked %q:\n%s", question, out)
		}
	}
}

func TestScenarioAWriterTypedAtThePrompt(t *testing.T) {
	p := newWriterProject(t)
	out := p.must(t, typed(writerIdentity, "1", firstID, firstToken, "", "y"), "main")
	p.holds(t, map[string]string{"key_id": firstID, "token": firstToken})
	if strings.Contains(out, "token_file") && strings.Contains(out, "token_file (hidden)") {
		t.Errorf("it asked for what only a role needs:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		for _, field := range []string{"key_id, ", "token, ", "session, "} {
			if strings.HasPrefix(line, field) && !strings.Contains(line, "(hidden)") {
				t.Errorf("a credential is not asked for hidden: %q", line)
			}
		}
	}
	if asked := strings.Count(out, "(hidden)"); asked != 3 {
		t.Errorf("it asked for %d hidden values, not the access key's 3:\n%s", asked, out)
	}
	if got := p.identity(t); got != writerIdentity {
		t.Errorf("the identity is %q", got)
	}
	p.nextSyncGrants(t)
}

func TestScenarioCredentialsPipedFromASecretTool(t *testing.T) {
	p := newWriterProject(t)
	before := projectTree(t, p.root)
	out := p.must(t, strings.NewReader(`{"key_id":"`+firstID+`","token":"`+firstToken+`"}`), "main", "--credentials", "-", "--apply")
	contains(t, out, "next:\n 1. `autark8s cluster sync ci`\n 2. commit and push\n")
	p.changedSince(t, before, writerFile)
	asksNothing(t, out)
	p.holds(t, map[string]string{"key_id": firstID, "token": firstToken})
}

func TestScenarioCredentialsFromAFile(t *testing.T) {
	p := newWriterProject(t)
	file := filepath.Join(t.TempDir(), "writer.yaml")
	text := "key_id: " + firstID + "\ntoken: " + firstToken + "\n"
	writeFile(t, file, text)
	out := p.must(t, typed("", "y"), "main", "--credentials", file)
	p.holds(t, map[string]string{"key_id": firstID, "token": firstToken})
	contains(t, out, "delete "+file)
	if raw, err := os.ReadFile(file); err != nil || string(raw) != text {
		t.Errorf("the adopter's file is not as it was: %v", err)
	}
}

func TestScenarioANameTheDriverDoesNotTake(t *testing.T) {
	p := newWriterProject(t)
	file := filepath.Join(t.TempDir(), "writer.yaml")
	writeFile(t, file, "key_id: "+firstID+"\ntokne: "+firstToken+"\n")
	said := p.refused(t, typed("", "y"), []string{"main", "--credentials", file}, "key_id", "token", "session", "role", "token_file", "key_json")
	if strings.Contains(said, "tokne") {
		t.Errorf("it shows a name the file holds:\n%s", said)
	}
}

func TestScenarioAWriterThatIsThereAlready(t *testing.T) {
	p := newWriterProject(t)
	p.hasWriterByHand(t)
	p.statesIdentity(t)
	p.synced(t)
	before := projectTree(t, p.root)
	out := p.must(t, typed("1", secondID, secondToken, "", "y"), "main")
	contains(t, out, "next:\n 1. if the identity or the provider's driver changed since the last sync: `autark8s cluster sync ci`\n 2. commit and push, and Flux gives ci the new credentials\n")
	p.changedSince(t, before, writerFile)
	replaces, asks := strings.Index(out, "replace "+writerFile), strings.Index(out, "[y/N]")
	if replaces < 0 || asks < replaces {
		t.Errorf("it does not name the file it replaces before it asks:\n%s", out)
	}
	p.holds(t, map[string]string{"key_id": secondID, "token": secondToken})
	if got := p.identity(t); got != writerIdentity {
		t.Errorf("the identity is %q", got)
	}
}

func TestScenarioAnIdentityForAWriterThatHasItsCredentials(t *testing.T) {
	p := newWriterProject(t)
	p.hasWriterByHand(t)
	before := p.read(t, writerFile)
	out := p.must(t, typed("y"), "main", "--writer", writerIdentity)
	if strings.Contains(out, "(hidden)") {
		t.Errorf("it asked for credentials:\n%s", out)
	}
	if p.read(t, writerFile) != before {
		t.Error("the writer file changed")
	}
	if got := p.identity(t); got != writerIdentity {
		t.Errorf("the identity is %q", got)
	}
	p.nextSyncGrants(t)
}

func TestScenarioTheProjectsOwnCredentialsForACluster(t *testing.T) {
	p := newWriterProject(t)
	out := p.must(t, typed("", "y"), "main", "--same-credentials")
	if strings.Contains(out, "(hidden)") {
		t.Errorf("it asked for credentials:\n%s", out)
	}
	contains(t, out, "copies values only", "a file that one of them names", "is not copied into the cluster")
	p.holds(t, map[string]string{"key_id": projectID, "token": dnstest.Credential})
}

func TestScenarioAProviderTheClusterWritesNoZoneAt(t *testing.T) {
	p := newWriterProject(t)
	was := p.read(t, "autark8s.yaml")
	p.write(t, "autark8s.yaml", strings.Replace(was, "providers: {", "providers: { other: { driver: fake, credentials: dns/other.sops.yaml },", 1))
	out := p.refused(t, typed(writerIdentity, "1", firstID, firstToken, "", "y"), []string{"other"}, "autark8s cluster dns add ci <zone>")
	asksNothing(t, out)
}

func TestScenarioADriverTooOldToSayWhatItTakes(t *testing.T) {
	p := newWriterProject(t)
	os.Unsetenv("ADI_FAKE_DESCRIBES_fake")
	out := p.refused(t, typed(writerIdentity, "1", firstID, firstToken, "", "y"), []string{"main"}, "autark8s-dns-fake", "1.2.3", "mise.toml", "mise install")
	asksNothing(t, out)
}
