// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// The acceptance tests of `dns provider add`: a provider with its driver's pin, its settings and its credentials.

const (
	pipedCredentials = `{"key_id":"` + firstID + `","token":"` + firstToken + `"}`
	pinQuestion      = "[y/N]"
)

// providerProject is a new project with a throwaway age key, the real sops, and a mise that installs a fake driver.
type providerProject struct{ root string }

func newProviderProject(t *testing.T) providerProject {
	t.Helper()
	sops, err := exec.LookPath("sops")
	if err != nil {
		t.Skip("sops is not installed")
	}
	p := providerProject{infraProject(t, "")}
	key, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_AGE_KEY", key.String())
	p.write(t, ".sops.yaml", "creation_rules:\n  - path_regex: \\.sops\\.yaml$\n    age: "+key.Recipient().String()+"\n")
	p.write(t, "mise.lock", "# locked\n")
	bin := t.TempDir()
	if err := os.Symlink(sops, filepath.Join(bin, "sops")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	installsDrivers(t, "route53")
	return p
}

// installsDrivers puts a mise on PATH that gives, locks and installs release 0.3.0 of the drivers, whose files are not on PATH, and
// leaves the rest to the mise that is there.
func installsDrivers(t *testing.T, drivers ...string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mise, err := exec.LookPath("mise")
	if err != nil {
		t.Skip("mise is not installed")
	}
	installs := t.TempDir()
	for _, name := range drivers {
		if err := os.Symlink(self, filepath.Join(installs, "autark8s-dns-"+name)); err != nil {
			t.Fatal(err)
		}
		dnstest.Describes(t, name)
		dnstest.Capabilities(t, name, "zones", "writer-grants")
	}
	tooltest.Stub(t, "mise", `case "$1" in
latest) echo 0.3.0 ;;
lock) printf '[[tools.%s]]\nversion = "0.3.0"\n' "$2" >>mise.lock ;;
install) ;;
which) echo '`+installs+`'/"$2" ;;
*) exec '`+mise+`' "$@" ;;
esac`)
}

func (p providerProject) write(t *testing.T, rel, text string) {
	t.Helper()
	path := filepath.Join(p.root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, text)
}

func (p providerProject) read(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(p.root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// add runs dns provider add, and fails the test when a made-up credential is in the output or readable in the project.
func (p providerProject) add(t *testing.T, in io.Reader, out *bytes.Buffer, args ...string) (string, error) {
	t.Helper()
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetIn(in)
	cmd.SetArgs(append([]string{"--project", p.root, "dns", "provider", "add"}, args...))
	err := cmd.ExecuteContext(t.Context())
	said := out.String()
	if err != nil {
		said += err.Error()
	}
	for _, value := range []string{firstID, firstToken, secondID, secondToken} {
		if strings.Contains(said, value) {
			t.Error("a credential is in the output")
		}
		for path, text := range projectTree(t, p.root) {
			if strings.Contains(text, value) {
				t.Errorf("a credential is readable in %s", path)
			}
		}
	}
	return said, err
}

// script runs add without a terminal, and must succeed.
func (p providerProject) script(t *testing.T, piped string, args ...string) string {
	t.Helper()
	out, err := p.add(t, strings.NewReader(piped), &bytes.Buffer{}, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	asksNothing(t, out)
	return out
}

// person runs add in a terminal that gives the answers, one at each question. The project must be as it was at every one of them, and
// shown printed at the last.
func (p providerProject) person(t *testing.T, shown, answers []string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	before := projectTree(t, p.root)
	asked := 0
	in := readerFunc(func(buffer []byte) (int, error) {
		if !maps.Equal(before, projectTree(t, p.root)) {
			t.Errorf("the project changed before question %d was answered", asked+1)
		}
		if asked == len(answers) {
			return 0, io.EOF
		}
		asked++
		if asked == len(answers) {
			contains(t, out.String(), append([]string{pinQuestion}, shown...)...)
		}
		return copy(buffer, answers[asked-1]+"\n"), nil
	})
	said, err := p.add(t, interact.AsTerminal(in), &out, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if asked != len(answers) {
		t.Errorf("it asked %d questions, not %d:\n%s", asked, len(answers), said)
	}
	return said
}

// refused runs add with --apply without a terminal, and checks that it is refused, naming each of named, with the project as it was.
func (p providerProject) refused(t *testing.T, piped string, args []string, named ...string) {
	t.Helper()
	before := projectTree(t, p.root)
	out, err := p.add(t, strings.NewReader(piped), &bytes.Buffer{}, append(args, "--apply")...)
	if err == nil {
		t.Fatalf("accepted:\n%s", out)
	}
	contains(t, err.Error(), named...)
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a refused run changed the project")
	}
}

func (p providerProject) dns(t *testing.T) project.DNS {
	t.Helper()
	var file struct {
		DNS project.DNS `yaml:"dns"`
	}
	if err := yaml.Unmarshal([]byte(projectFile(t, p.root)), &file); err != nil {
		t.Fatal(err)
	}
	return file.DNS
}

// states checks the whole of the provider in the project file.
func (p providerProject) states(t *testing.T, name string, want project.DNSProvider) {
	t.Helper()
	got := p.dns(t).Providers[name]
	if got.Driver != want.Driver || got.Credentials != want.Credentials || got.Image != want.Image || !maps.Equal(got.Settings, want.Settings) {
		t.Errorf("the project states %+v, not %+v", got, want)
	}
}

// holds checks the whole of a credentials file.
func (p providerProject) holds(t *testing.T, rel string, want map[string]string) {
	t.Helper()
	got, err := secrets.Values(t.Context(), tooltest.Env(t, p.root), rel)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("%s holds other values or keys than were given", rel)
	}
}

func (p providerProject) pinned(t *testing.T) {
	t.Helper()
	contains(t, p.read(t, "mise.toml"),
		`autark8s-dns-route53 = "github:a-h-i/autark8s"`, "[tools.autark8s-dns-route53]", `version = "0.3"`,
		`version_prefix = "adi/drivers/route53/v"`, `matching_regex = "^autark8s-dns-route53-"`)
	contains(t, p.read(t, "mise.lock"), "[[tools.autark8s-dns-route53]]")
}

func TestScenarioTheFirstProviderTypedAtThePrompt(t *testing.T) {
	p := newProviderProject(t)
	shown := []string{
		"would update mise.toml and mise.lock (autark8s-dns-route53 0.3)", "would create dns/main.sops.yaml", "would add dns.providers.main",
		"made-up-account", "would set dns.infra.zone to infra.example.org", "would set dns.infra.provider to main",
	}
	answers := []string{"made-up-account", "5353", "1", firstID, firstToken, "", "y", "infra.example.org", "", "y"}
	p.person(t, shown, answers, "main", "--driver", "route53")
	p.pinned(t)
	p.states(t, "main", project.DNSProvider{Driver: "route53", Credentials: "dns/main.sops.yaml", Settings: map[string]any{"account": "made-up-account", "port": 5353}})
	p.holds(t, "dns/main.sops.yaml", map[string]string{"key_id": firstID, "token": firstToken})
	if infra := p.dns(t).Infra; infra.Zone != "infra.example.org" || infra.Provider != "main" || infra.Parent != "" {
		t.Errorf("the project states the domain %+v", infra)
	}
}

func TestScenarioTheFirstProviderFromAScript(t *testing.T) {
	p := newProviderProject(t)
	p.script(t, pipedCredentials, "main", "--driver", "route53", "--setting", "account=made-up-account",
		"--infra-zone", "infra.example.org", "--infra-parent", "example.org", "--credentials", "-", "--apply")
	p.pinned(t)
	p.states(t, "main", project.DNSProvider{Driver: "route53", Credentials: "dns/main.sops.yaml", Settings: map[string]any{"account": "made-up-account"}})
	p.holds(t, "dns/main.sops.yaml", map[string]string{"key_id": firstID, "token": firstToken})
	stated := p.dns(t)
	if infra := stated.Infra; infra.Zone != "infra.example.org" || infra.Provider != "main" || infra.Parent != "example.org" {
		t.Errorf("the project states the domain %+v", infra)
	}
	if want := map[string]project.DNSZone{"example.org": {Provider: "main"}}; !maps.Equal(stated.Zones, want) {
		t.Errorf("the project states the zones %v", stated.Zones)
	}
}

func TestScenarioARunThatIsNotConfirmed(t *testing.T) {
	p := newProviderProject(t)
	before := projectTree(t, p.root)
	out := p.script(t, pipedCredentials, "main", "--driver", "route53", "--setting", "account=made-up-account", "--credentials", "-")
	contains(t, out, "would create dns/main.sops.yaml", "--apply")
	p.person(t, nil, []string{"made-up-account", "", "1", firstID, firstToken, "", "n", "n"}, "main", "--driver", "route53")
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a run that was not confirmed changed the project")
	}
}

func TestScenarioAScriptThatLeavesOutWhatTheDriverNeeds(t *testing.T) {
	p := newProviderProject(t)
	p.refused(t, "", []string{"main", "--driver", "route53"}, "--setting account=", "--credentials", "key_id", "token")
}

func TestScenarioASecondProvider(t *testing.T) {
	p := newProviderProject(t)
	p.script(t, pipedCredentials, "main", "--driver", "route53", "--setting", "account=one", "--set-infra", "--credentials", "-", "--apply")
	domain := p.dns(t).Infra
	p.person(t, []string{"would add dns.providers.other"}, []string{"two", "", "1", secondID, secondToken, "", "y"}, "other", "--driver", "route53")
	if got := p.dns(t); got.Infra != domain || got.Providers["other"].Driver != "route53" {
		t.Errorf("the project states %+v", got)
	}
}

func TestScenarioAProviderThatIsThereAlready(t *testing.T) {
	p := newProviderProject(t)
	p.script(t, pipedCredentials, "main", "--driver", "route53", "--setting", "account=one", "--setting", "port=5353", "--set-infra", "--credentials", "-", "--apply")
	demoCluster(t, p.root, "api_hostname: k8s.demo.infra.example.com\n")
	shown := []string{"would replace dns/main.sops.yaml", "dns.providers.main.settings.account to two, in place of one", "would remove dns.providers.main.settings.port"}
	out := p.person(t, shown, []string{"1", secondID, secondToken, "", "y"}, "main", "--driver", "route53", "--setting", "account=two")
	contains(t, out, "autark8s cluster sync demo")
	p.states(t, "main", project.DNSProvider{Driver: "route53", Credentials: "dns/main.sops.yaml", Settings: map[string]any{"account": "two"}})
	p.holds(t, "dns/main.sops.yaml", map[string]string{"key_id": secondID, "token": secondToken})
}

func TestScenarioACredentialsFileThatAnotherProviderUses(t *testing.T) {
	p := newProviderProject(t)
	before := projectFile(t, p.root)
	p.write(t, "autark8s.yaml", strings.Replace(before, "    zone: infra.example.com\n", "    zone: infra.example.com\n  providers:\n    main: { driver: route53, credentials: dns/other.sops.yaml }\n", 1))
	p.refused(t, pipedCredentials, []string{"other", "--driver", "route53", "--setting", "account=one", "--credentials", "-"}, "dns/other.sops.yaml", "main")
}

func TestScenarioADriverOfOnesOwn(t *testing.T) {
	const image = "registry.example.com/acme/adi-driver-acme"
	p := newProviderProject(t)
	args := []string{"main", "--driver", "acme", "--setting", "account=one", "--credentials", "-"}
	p.refused(t, pipedCredentials, append(args, "--image", image), "autark8s-dns-acme", "mise.toml")
	installsDrivers(t, "acme")
	p.write(t, "mise.toml", strings.Replace(p.read(t, "mise.toml"), "[tool_alias]\n", "[tool_alias]\nautark8s-dns-acme = \"github:acme/drivers\"\n", 1)+"\n[tools.autark8s-dns-acme]\nversion = \"0.3.0\"\n")
	p.refused(t, pipedCredentials, args, "--image")
	pins, lock := p.read(t, "mise.toml"), p.read(t, "mise.lock")
	out := p.script(t, pipedCredentials, append(args, "--image", image, "--apply")...)
	contains(t, out, string(os.PathSeparator)+"autark8s-dns-acme")
	p.states(t, "main", project.DNSProvider{Driver: "acme", Credentials: "dns/main.sops.yaml", Image: image, Settings: map[string]any{"account": "one"}})
	if p.read(t, "mise.toml") != pins || p.read(t, "mise.lock") != lock {
		t.Error("the project's own pin or its lock changed")
	}
}
