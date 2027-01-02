// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

func TestProviderAddRefusesWhatItCanNotState(t *testing.T) {
	p := newProviderProject(t)
	add := func(args ...string) []string {
		return append([]string{"main", "--driver", "route53", "--credentials", "-"}, args...)
	}
	for name, tc := range map[string]struct {
		args  []string
		named []string
	}{
		"a setting of the wrong type":        {add("--setting", "account=one", "--setting", "port=many"), []string{"--setting port", "number"}},
		"a setting the driver does not take": {add("--setting", "acount=one"), []string{`"acount"`, "account, port (optional)"}},
		"a credential as a setting":          {add("--setting", "account=one", "--setting", "token=made-up"), []string{"token is a credential", "--credentials"}},
		"a setting without a value":          {add("--setting", "account"), []string{"key=value"}},
		"a provider's name":                  {[]string{"Main", "--driver", "route53", "--credentials", "-"}, []string{"dns.providers.Main", "lower-case"}},
		"a domain":                           {add("--setting", "account=one", "--infra-zone", "Infra"), []string{"dns.infra.zone"}},
		"a parent that is not above":         {add("--setting", "account=one", "--infra-parent", "example.net"), []string{"infra.example.com is not below example.net"}},
	} {
		t.Run(name, func(t *testing.T) { p.refused(t, pipedCredentials, tc.args, tc.named...) })
	}
}

func TestProviderAddDoesNotShowAValueGivenAsASetting(t *testing.T) {
	p := newProviderProject(t)
	for _, setting := range []string{firstToken, "=" + firstToken, "token=" + firstToken, "nothing=" + firstToken, "port=" + firstToken} {
		p.refused(t, pipedCredentials, []string{"main", "--driver", "route53", "--setting", setting, "--credentials", "-"}, "--setting")
	}
}

func TestProviderAddRefusesACredentialsFileThatIsNotThereBeforeItAsks(t *testing.T) {
	p := newProviderProject(t)
	out, err := p.add(t, interact.AsTerminal(strings.NewReader("")), &bytes.Buffer{}, "main", "--driver", "route53", "--credentials", filepath.Join(t.TempDir(), "none.yaml"))
	if err == nil || !strings.Contains(err.Error(), "the file of --credentials: it can't be read") {
		t.Errorf("%v\n%s", err, out)
	}
	if strings.Contains(out, "made-up") || strings.Contains(out, "account") {
		t.Errorf("it asked first:\n%s", out)
	}
}

func TestProviderAddNeedsALockFileToPinIn(t *testing.T) {
	p := newProviderProject(t)
	if err := os.Remove(filepath.Join(p.root, "mise.lock")); err != nil {
		t.Fatal(err)
	}
	p.refused(t, pipedCredentials, []string{"main", "--driver", "route53", "--setting", "account=one", "--credentials", "-"}, "mise.lock", "autark8s doctor --fix")
}

func TestProviderAddWithADriverThatCannotMakeZones(t *testing.T) {
	p := newProviderProject(t)
	dnstest.Capabilities(t, "route53")
	args := []string{"main", "--driver", "route53", "--setting", "account=one", "--credentials", "-"}
	p.refused(t, pipedCredentials, append(args, "--infra-parent", "example.com"), "the driver of main can't make zones", "omit --infra-parent")
	// No parent is asked for: the answers are the type, the three fields, the domain and the last yes.
	out := p.person(t, []string{"      set dns.infra.provider to main"}, []string{"1", firstID, firstToken, "", "", "", "y"}, args[:5]...)
	contains(t, out, "can't make zones", "can't grant a cluster's writer its zones", "make sure infra.example.com exists at main")
}

func TestProviderAddRefusesADriverThatNoLongerServesACluster(t *testing.T) {
	p := newProviderProject(t)
	args := []string{"main", "--driver", "route53", "--setting", "account=one", "--credentials", "-"}
	p.script(t, pipedCredentials, append(args, "--infra-parent", "example.com", "--apply")...)
	if out, err := run(t, "--project", p.root, "dns", "zone", "add", "apps.example.com", "--provider", "main", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	was := projectFile(t, p.root)
	p.write(t, "autark8s.yaml", strings.Replace(was, "    apps.example.com:\n", "    apps.example.com:\n      parent: example.com\n", 1))
	demoCluster(t, p.root, "api_hostname: k8s.demo.infra.example.com\ndns: { app_zones: [apps.example.com] }\n")
	dnstest.Capabilities(t, "route53", "writer-grants")
	p.refused(t, pipedCredentials, args, "demo", "dns.zones.apps.example.com has a parent", "can't make zones")

	demoCluster(t, p.root, "api_hostname: k8s.demo.infra.example.com\ndns: { writers: { main: made-up-writer } }\n")
	dnstest.Capabilities(t, "route53", "zones")
	p.refused(t, pipedCredentials, args, "demo", "dns.writers.main", "can't grant")
}

func TestProviderAddKeepsAFileThatChangedWhileItAsked(t *testing.T) {
	for _, file := range []string{"mise.toml", "autark8s.yaml"} {
		t.Run(file, func(t *testing.T) {
			p := newProviderProject(t)
			var edited map[string]string
			in := readerFunc(func(buffer []byte) (int, error) {
				if edited != nil {
					return 0, io.EOF
				}
				p.write(t, file, p.read(t, file)+"# edited meanwhile\n")
				edited = projectTree(t, p.root)
				return copy(buffer, "y\n"), nil
			})
			credentials := filepath.Join(t.TempDir(), "admin.yaml")
			writeFile(t, credentials, pipedCredentials)
			out, err := p.add(t, interact.AsTerminal(in), &bytes.Buffer{}, "main", "--driver", "route53", "--setting", "account=one", "--set-infra=false", "--credentials", credentials)
			if err == nil {
				t.Fatalf("accepted:\n%s", out)
			}
			contains(t, err.Error(), file, "changed", "nothing changed")
			if strings.Contains(out, "warning: delete") {
				t.Errorf("it says to delete a file that is still needed:\n%s", out)
			}
			if !maps.Equal(edited, projectTree(t, p.root)) {
				t.Error("it wrote over a project that changed")
			}
		})
	}
}

func TestProviderAddNamesWhatAnotherDriverLeavesToDo(t *testing.T) {
	p := newProviderProject(t)
	installsDrivers(t, "route53", "azure")
	args := []string{"--setting", "account=one", "--credentials", "-", "--apply"}
	p.script(t, pipedCredentials, append(args, "main", "--driver", "route53", "--set-infra")...)
	p.write(t, "autark8s.yaml", strings.Replace(projectFile(t, p.root), "dns/main.sops.yaml", "dns/old.sops.yaml", 1))
	demoCluster(t, p.root, "api_hostname: k8s.demo.infra.example.com\n")
	p.write(t, "kubernetes/demo/controllers/dns-main.sops.yaml", "made: by-hand\n")
	out := p.script(t, pipedCredentials, append(args, "main", "--driver", "azure")...)
	contains(t, out, "driver to azure, in place of route53", "main uses dns/main.sops.yaml now, and dns/old.sops.yaml is still there",
		"autark8s cluster dns writer add demo main", "autark8s cluster sync demo")
}

func TestProviderAddShowsTheDomainsZoneThatMovesWithTheDomain(t *testing.T) {
	p := newProviderProject(t)
	args := []string{"--driver", "route53", "--setting", "account=one", "--credentials", "-", "--set-infra", "--apply"}
	p.script(t, pipedCredentials, append(args, "main")...)
	if out, err := run(t, "--project", p.root, "dns", "zone", "add", "infra.example.com", "--provider", "main", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out := p.script(t, pipedCredentials, append(args, "other")...)
	contains(t, out, "      set dns.zones.infra.example.com.provider to other, in place of main")
	if got := p.dns(t); got.Infra.Provider != "other" || got.Zones["infra.example.com"].Provider != "other" {
		t.Errorf("the project states %+v", got)
	}
}

func TestProviderAddWarnsThatADomainsParentHasNoUseWithADriverThatCannotMakeZones(t *testing.T) {
	const warning = "warning: autark8s-dns-route53 can't make zones, so cluster sync will not make infra.example.com at main or delegate it from example.com: make the zone and its delegation by hand"
	p := newProviderProject(t)
	args := []string{"main", "--driver", "route53", "--setting", "account=one", "--credentials", "-", "--apply"}
	if out := p.script(t, pipedCredentials, append(args, "--infra-parent", "example.com")...); strings.Contains(out, "warning:") {
		t.Errorf("it warns of a driver that can make zones:\n%s", out)
	}
	dnstest.Capabilities(t, "route53")
	contains(t, p.script(t, pipedCredentials, args...), warning)
	if got := p.dns(t).Infra.Parent; got != "example.com" {
		t.Errorf("the domain's parent is %q", got)
	}
}

func TestProviderAddWritesTheLockBeforeThePin(t *testing.T) {
	out := newProviderProject(t).script(t, pipedCredentials, "main", "--driver", "route53", "--setting", "account=one", "--credentials", "-", "--apply")
	contains(t, out, "changed mise.lock\nchanged mise.toml\n")
}

func TestProviderAddSendsAnOldDriversUserToTheProviderByHand(t *testing.T) {
	p := newProviderProject(t)
	dnstest.Install(t, "old")
	p.refused(t, pipedCredentials, []string{"main", "--driver", "old", "--image", "registry.example.com/old", "--credentials", "-"}, "too old", "/project/dns/#a-provider-by-hand")
}

func TestProviderAddTakesADriverOfOnesOwnThatIsOnlyOnThePath(t *testing.T) {
	p := newProviderProject(t)
	dnstest.Install(t, "acme")
	dnstest.Describes(t, "acme")
	p.script(t, pipedCredentials, "main", "--driver", "acme", "--image", "registry.example.com/acme", "--setting", "account=one", "--credentials", "-", "--apply")
}

func TestProviderAddListsThePlanBeforeReadingABufferedYes(t *testing.T) {
	p := newProviderProject(t)
	file := filepath.Join(t.TempDir(), "admin.yaml")
	writeFile(t, file, pipedCredentials)
	in := interact.AsTerminal(strings.NewReader("one\n\ny\n"))
	out, err := p.add(t, in, &bytes.Buffer{}, "main", "--driver", "route53", "--credentials", file, "--set-infra=false")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "the project: 1 change\n\n 1. DNS provider main\n", "changed autark8s.yaml", "warning: delete "+file)
	p.holds(t, "dns/main.sops.yaml", map[string]string{"key_id": firstID, "token": firstToken})
}
