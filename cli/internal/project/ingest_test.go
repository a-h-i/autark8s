// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

func ingestFile(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ingestAddress is the project's ingest and where its telemetry is sent.
func ingestAddress(root string) (Ingest, string, error) {
	ingest, err := ReadIngest(root)
	if err != nil {
		return ingest, "", err
	}
	d, err := dnsIn(root)
	if err != nil {
		return ingest, "", err
	}
	url, err := ingest.Address(d.Infra.Zone)
	return ingest, url, err
}

// dnsIn is what the project file states of the DNS.
func dnsIn(root string) (DNS, error) {
	settings, err := openSettings(root)
	if err != nil {
		return DNS{}, err
	}
	return ParseDNS(settings)
}

const ingestZone = "dns: { infra: { zone: infra.example.com } }\n"

func TestTheIngestIsWhatTheProjectStates(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want Ingest
		url  string
	}{
		"nothing":                    {ingestZone, Ingest{}, ""},
		"an empty section":           {ingestZone + "observability: {}\n", Ingest{}, ""},
		"a cluster":                  {ingestZone + "observability: { ingest: { cluster: mon } }\n", Ingest{Cluster: "mon"}, "https://mon.infra.example.com"},
		"a cluster and its address":  {"observability: { ingest: { cluster: mon, url: https://o11y.example.net/acme } }\n", Ingest{"mon", "https://o11y.example.net/acme"}, "https://o11y.example.net/acme"},
		"an address outside":         {"observability: { ingest: { url: https://o11y.example.net } }\n", Ingest{URL: "https://o11y.example.net"}, "https://o11y.example.net"},
		"an anchor":                  {"observability: { ingest: &i { url: https://o11y.example.net } }\n", Ingest{URL: "https://o11y.example.net"}, "https://o11y.example.net"},
		"an empty file has no fact":  {"", Ingest{}, ""},
		"a cluster of a longer name": {ingestZone + "observability: { ingest: { cluster: mon-2 } }\n", Ingest{Cluster: "mon-2"}, "https://mon-2.infra.example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			ingestFile(t, root, File, c.text)
			got, url, err := ingestAddress(root)
			if err != nil || got != c.want || url != c.url {
				t.Errorf("%+v at %q, %v; want %+v at %q", got, url, err, c.want, c.url)
			}
		})
	}
}

func TestAMalformedIngestIsNeverNoIngest(t *testing.T) {
	for text, want := range map[string]string{
		"observability:\n":                                                    "observability",
		"observability: []\n":                                                 "observability",
		"observability: [\n":                                                  File,
		"observability: { ingest: }\n":                                        "observability.ingest",
		"observability: { ingest: {} }\n":                                     "observability.ingest",
		"observability: { ingest: mon }\n":                                    "observability.ingest",
		"observability: { ingest: [mon] }\n":                                  "observability.ingest",
		"observability: { ingest: { cluster: } }\n":                           "ingest.cluster",
		"observability: { ingest: { cluster: '' } }\n":                        "ingest.cluster",
		"observability: { ingest: { cluster: 7 } }\n":                         "ingest.cluster",
		"observability: { ingest: { cluster: Mon } }\n":                       "ingest.cluster",
		"observability: { ingest: { cluster: a.b } }\n":                       "ingest.cluster",
		"observability: { ingest: { url: '' } }\n":                            "ingest.url",
		"observability: { ingest: { url: null, cluster: mon } }\n":            "ingest.url",
		"observability: { ingest: { host: x.example.com } }\n":                "ingest.host",
		"observability: { ingest: { cluster: mon, URL: https://a.b } }\n":     "ingest.URL",
		"observability: { ingest: { url: http://x.example.com } }\n":          "ingest.url",
		"observability: { ingest: { url: 'https://x.example.com/' } }\n":      "ingest.url",
		"observability: { ingest: { url: 'https://x.example.com:8443' } }\n":  "ingest.url",
		"observability: { ingest: { url: 'https://x.example.com/a$b' } }\n":   "ingest.url",
		"observability: { ingest: { url: 'https://x.example.com/a b' } }\n":   "ingest.url",
		"observability: { ingest: { cluster: a }, ingest: { cluster: b } }\n": File,
		"observability: { ingest: { cluster: a } }\nobservability: {}\n":      File,
		"observability: { ingest: { cluster: mon } } # no zone, no address\n": "dns.infra.zone",
	} {
		root := t.TempDir()
		ingestFile(t, root, File, text)
		if got, _, err := ingestAddress(root); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s gives %+v, %v; want a refusal that names %s", strings.TrimSpace(text), got, err, want)
		}
	}
}

func TestAProjectThatHasNotMovedIsRefused(t *testing.T) {
	const listsAlloy = "kind: Kustomization\nresources:\n  - ../../autark8s/controllers/alloy/\n"
	for name, c := range map[string]struct {
		settings, own string
		names         []string // none is a project that has moved
	}{
		"base_remote_url":              {"observability: { base_remote_url: https://x.example.com }\n", "", []string{"base_remote_url"}},
		"an empty base_remote_url":     {"observability: { base_remote_url: }\n", "", []string{"base_remote_url"}},
		"both":                         {"observability: { base_remote_url: https://x.example.com, ingest: { cluster: mon } }\n", "", []string{"base_remote_url"}},
		"Alloy by hand, and no ingest": {"", listsAlloy, []string{"kubernetes/ci/controllers/kustomization.yaml", " ci,"}},
		"Alloy by hand, and an ingest": {"observability: { ingest: { cluster: mon } }\n", listsAlloy, nil},
		"nothing of either":            {"", "kind: Kustomization\nresources: []\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			ingestFile(t, root, File, c.settings)
			ingestFile(t, root, "kubernetes/ci/ci.autark8s.yaml", "")
			if c.own != "" {
				ingestFile(t, root, "kubernetes/ci/controllers/kustomization.yaml", c.own)
			}
			_, err := ReadIngest(root)
			if len(c.names) == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("not refused")
			}
			for _, want := range append(c.names, File, "observability.ingest", "autark8s update", "by hand", "cluster sync") {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("does not name %q: %v", want, err)
				}
			}
		})
	}
}

const (
	notAName  = " is not a cluster's name: lower-case letters, digits and dashes, starting with a letter"
	notAHost  = " can't be the ingest: its default address starts with the cluster's name, and a part of a host name has at most 63 characters and ends in a letter or a digit"
	otherName = "; name another with `autark8s observability set --cluster <name> [--url <url>]`, or, if no cluster needs Alloy or LGTM, drop the ingest with `autark8s observability unset`"
)

func TestTheIngestTakesOnlyANameAClusterCanHave(t *testing.T) {
	long := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		ingest Ingest
		want   string
	}{
		"a digit first":    {Ingest{Cluster: "1ci"}, `"1ci"` + notAName},
		"a capital":        {Ingest{Cluster: "Mon_1"}, `"Mon_1"` + notAName},
		"a dash last":      {Ingest{Cluster: "mon-"}, `"mon-"` + notAHost},
		"64 letters":       {Ingest{Cluster: long}, `"` + long + `"` + notAHost},
		"a url beside it":  {Ingest{"mon-", "https://o11y.example.net"}, `"mon-"` + notAHost},
		"a good name":      {Ingest{Cluster: "mon"}, ""},
		"63 letters":       {Ingest{Cluster: long[1:]}, ""},
		"an outside url":   {Ingest{URL: "https://o11y.example.net"}, ""},
		"a bad url beside": {Ingest{"mon", "http://o11y.example.net"}, "observability.ingest.url " + ingestRule},
	} {
		got := ""
		if err := c.ingest.Check(); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestABadNameInTheFileIsRefusedWithTheWayOut(t *testing.T) {
	for name, rule := range map[string]string{"1ci": notAName, "mon-": notAHost} {
		root := t.TempDir()
		ingestFile(t, root, File, ingestZone+"observability: { ingest: { cluster: "+name+" } }\n")
		_, err := ReadIngest(root)
		want := `autark8s.yaml: observability.ingest.cluster: "` + name + `"` + rule + otherName
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}
}

func TestAnIngestIsStatedWithOnlyWhatItHasAndTakenOutWhole(t *testing.T) {
	file, err := yamledit.Parse([]byte("admins: {}\nobservability: { base_remote_url: https://old.example.com }\n"))
	if err != nil {
		t.Fatal(err)
	}
	settings := file.Docs()[0]
	for _, ingest := range []Ingest{{"mon", "https://o11y.example.net"}, {Cluster: "null"}, {URL: "https://o11y.example.net"}, {}, {}} {
		ingest.StateIn(settings)
		got, err := ParseIngest(settings)
		if _, old := oldAddress(settings); err != nil || got != ingest || old {
			t.Errorf("%+v reads as %+v, base_remote_url %v, %v", ingest, got, old, err)
		}
	}
	var left map[string]any
	if err := settings.Decode(&left); err != nil || len(left) != 1 {
		t.Errorf("left %v, %v", left, err)
	}
}

func TestChangingTheIngestKeepsAURLCommentAndDropsAnUnsetCluster(t *testing.T) {
	file, err := yamledit.Parse([]byte("observability:\n  ingest:\n    cluster: mon\n    url: https://old.example.net # external\n"))
	if err != nil {
		t.Fatal(err)
	}
	settings := file.Docs()[0]
	Ingest{URL: "https://new.example.net"}.StateIn(settings)
	out, err := file.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	want := "observability:\n  ingest:\n    url: https://new.example.net # external\n"
	if string(out) != want {
		t.Errorf("wrote:\n%s\nwant:\n%s", out, want)
	}
}

func TestAlloyIsFoundUnderEachNameKustomizeReads(t *testing.T) {
	for _, name := range []string{"kustomization.yaml", "kustomization.yml", "Kustomization"} {
		root := t.TempDir()
		ingestFile(t, root, File, "")
		ingestFile(t, root, "kubernetes/ci/ci.autark8s.yaml", "")
		ingestFile(t, root, "kubernetes/ci/controllers/kustomization.yaml", "resources: [custom]\n")
		ingestFile(t, root, "kubernetes/ci/controllers/custom/"+name, "resources: [../../../autark8s/controllers/alloy]\n")
		if _, err := ReadIngest(root); err == nil || !strings.Contains(err.Error(), "for the cluster ci") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestHostsSendToTheStatedIngestAlone(t *testing.T) {
	for text, want := range map[string]string{
		"":                             "",
		"{ ingest: { cluster: mon } }": "https://mon.infra.example.com",
		"{ ingest: { url: https://x.example.com } }": "https://x.example.com",
		"{ ingest: {} }": "refused",
	} {
		if text != "" {
			text = "observability: " + text
		}
		file, err := yamledit.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		got, err := HostIngestAddress(t.TempDir(), file.Docs()[0], "infra.example.com")
		if (err != nil) != (want == "refused") || err == nil && got != want {
			t.Errorf("%q gives %q, %v; want %s", text, got, err, want)
		}
	}
}
