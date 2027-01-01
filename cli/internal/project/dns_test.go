// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const projectDNS = `dns: { default: { cluster: { primary: 9.9.9.9, secondary: 149.112.112.112 } },
infra: { zone: infra.example.com, provider: main },
providers: {
main: { driver: azure, settings: { subscription_id: s, resource_group: g }, credentials: dns/main.sops.yaml },
aws: { driver: route53, credentials: dns/aws.sops.yaml } },
zones: { example.com: { provider: main }, dev.example.com: { provider: main, parent: example.com }, wiki.example.org: { provider: aws } } }
`

func readDNSOf(t *testing.T, text string) (DNS, error) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, File), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dnsIn(root)
}

func TestReadDNSReadsTheProvidersAndZones(t *testing.T) {
	d, err := readDNSOf(t, projectDNS)
	if err != nil {
		t.Fatal(err)
	}
	if d.Infra.Zone != "infra.example.com" || d.Infra.Provider != "main" || !d.Stated() {
		t.Errorf("infra %+v", d.Infra)
	}
	if p := d.Providers["main"]; p.Driver != "azure" || p.Settings["resource_group"] != "g" || p.Credentials != "dns/main.sops.yaml" {
		t.Errorf("main %+v", p)
	}
	if z := d.Zones["dev.example.com"]; z.Provider != "main" || z.Parent != "example.com" {
		t.Errorf("dev.example.com %+v", z)
	}
}

func TestReadDNSOfAProjectWithoutItIsNotStated(t *testing.T) {
	d, err := readDNSOf(t, "dns:\n  default:\n    cluster: { primary: 9.9.9.9, secondary: 149.112.112.112 }\n")
	if err != nil || d.Stated() {
		t.Fatalf("got %+v, %v", d, err)
	}
}

func TestReadDNSRefusesLeftoverACMEEmail(t *testing.T) {
	for name, value := range map[string]string{
		"address": "admin@example.com",
		"empty":   `""`,
		"null":    "null",
		"blank":   "",
		"list":    "[]",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := readDNSOf(t, "dns:\n  acme_email: "+value+"\n")
			if err == nil || !strings.Contains(err.Error(), "dns.acme_email") || !strings.Contains(err.Error(), "autark8s update") {
				t.Fatalf("got %v, want dns.acme_email and autark8s update", err)
			}
		})
	}
}

func TestReadDNSRefusesANameItDoesNotState(t *testing.T) {
	for _, tc := range []struct{ change, want string }{
		{"infra: { zone: infra.example.com, provider: gone }", `dns.infra.provider: "gone" is not in dns.providers`},
		{"infra: { provider: main }", "dns.infra.provider needs dns.infra.zone"},
		{"infra: { zone: Infra.example.com. }", "dns.infra.zone: \"Infra.example.com.\" is not a zone's name"},
		{"infra: { zone: infra.example.com, parent: example.com }", "dns.infra.parent needs dns.infra.provider"},
		{"infra: { zone: infra.example.com, provider: main, parent: example.net }", "dns.infra.parent: example.net is not in dns.zones"},
		{"infra: { zone: infra.example.net, provider: main, parent: example.com }", "dns.infra.parent: infra.example.net is not below example.com"},
		{"zones: { a.example.com: { provider: gone } }", `dns.zones.a.example.com.provider: "gone" is not in dns.providers`},
		{"zones: { a.example.com: { provider: main, parent: example.net } }", "dns.zones.a.example.com.parent: example.net is not in dns.zones"},
		{"zones: { example.net: { provider: main }, a.example.com: { provider: main, parent: example.net } }", "dns.zones.a.example.com.parent: a.example.com is not below example.net"},
		{"providers: { main: { driver: azure, credentials: secrets/main.sops.yaml } }", "dns.providers.main.credentials"},
		{"providers: { Main: { driver: azure, credentials: dns/m.sops.yaml } }", "dns.providers.Main: a provider's name"},
		{"providers: { main: { driver: autark8s-dns-azure, credentials: dns/m.sops.yaml } }", "dns.providers.main.driver"},
		{"providers: { main: { driver: acme, credentials: dns/m.sops.yaml, image: registry.example.com/acme:1.2.0 } }", "dns.providers.main.image: \"registry.example.com/acme:1.2.0\" is not an image's repository without a tag or digest"},
		{"providers: { main: { driver: acme, credentials: dns/m.sops.yaml, image: registry.example.com/acme@sha256:00 } }", "dns.providers.main.image"},
	} {
		text := "dns:\n  providers: { main: { driver: azure, credentials: dns/main.sops.yaml } }\n  zones: { example.com: { provider: main } }\n"
		key := tc.change[:strings.Index(tc.change, ":")]
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			if strings.HasPrefix(l, "  "+key+":") {
				lines = append(lines[:i], lines[i+1:]...)
				break
			}
		}
		text = strings.Join(lines, "\n") + "  " + tc.change + "\n"
		_, err := readDNSOf(t, text)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.change, err, tc.want)
		}
	}
}

func TestReadDNSRefusesTwoParentsOfTheDomain(t *testing.T) {
	const settings = `dns: { infra: { zone: a.dev.example.com, provider: main, parent: example.com },
providers: { main: { driver: azure, credentials: dns/main.sops.yaml }, aws: { driver: route53, credentials: dns/aws.sops.yaml } },
zones: { example.com: { provider: main }, dev.example.com: { provider: main }, a.dev.example.com: { DOMAIN } } }
`
	const refusal = "autark8s.yaml: dns.infra.parent is example.com, and dns.zones.a.dev.example.com has the parent dev.example.com: state the same parent, or take the parent out of dns.zones.a.dev.example.com"
	for domain, want := range map[string]string{
		"provider: main":                          "",
		"provider: main, parent: example.com":     "",
		"provider: main, parent: dev.example.com": refusal,
	} {
		_, err := readDNSOf(t, strings.Replace(settings, "DOMAIN", domain, 1))
		if want == "" && err != nil || want != "" && (err == nil || err.Error() != want) {
			t.Errorf("%s: got  %v\nwant %s", domain, err, want)
		}
	}
}

func TestReadDNSRefusesTheDomainAtTwoProviders(t *testing.T) {
	const settings = `dns: { INFRA,
providers: { main: { driver: azure, credentials: dns/main.sops.yaml }, aws: { driver: route53, credentials: dns/aws.sops.yaml } },
zones: { example.com: { provider: main }, infra.example.com: { ENTRY } } }
`
	const refusal = "autark8s.yaml: dns.infra has the zone infra.example.com at main, and dns.zones.infra.example.com has it at aws: keep one provider for the zone"
	for _, tc := range []struct{ infra, entry, want string }{
		{"infra: { zone: infra.example.com, provider: main }", "provider: main", ""},
		{"infra: { zone: infra.example.com, provider: main }", "provider: aws", refusal},
		{"infra: { zone: infra.example.com, provider: main, parent: example.com }", "provider: aws, parent: example.com", refusal},
		{"infra: { zone: infra.example.com }", "provider: aws", ""},
	} {
		_, err := readDNSOf(t, strings.NewReplacer("INFRA", tc.infra, "ENTRY", tc.entry).Replace(settings))
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || err.Error() != tc.want) {
			t.Errorf("%s, %s: got  %v\nwant %s", tc.infra, tc.entry, err, tc.want)
		}
	}
}

func TestAClusterWritesTheProvidersOfItsInfraZoneAndAppZones(t *testing.T) {
	d := DNS{Zones: map[string]DNSZone{"apps.example.com": {Provider: "apps"}, "git.example.com": {Provider: "main"}}}
	d.Infra.Zone = "infra.example.com"
	for _, c := range []struct {
		infraProvider string
		appZones      []string
		want          []string
	}{
		{"", nil, nil},
		{"main", nil, []string{"main"}},
		{"main", []string{"git.example.com", "apps.example.com"}, []string{"apps", "main"}},
		{"", []string{"apps.example.com", "gone.example.com"}, []string{"apps"}},
	} {
		d.Infra.Provider = c.infraProvider
		if got := d.WrittenProviders(c.appZones); !slices.Equal(got, c.want) {
			t.Errorf("%q with %q: %q, want %q", c.infraProvider, c.appZones, got, c.want)
		}
	}
}
