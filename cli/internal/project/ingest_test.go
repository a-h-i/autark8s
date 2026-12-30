// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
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
			got, url, err := ReadIngestAddress(root)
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
		"observability: { ingest: { cluster: a }, ingest: { cluster: b } }\n": "observability",
		"observability: { ingest: { cluster: a } }\nobservability: {}\n":      File,
		"observability: { ingest: { cluster: mon } } # no zone, no address\n": "dns.infra.zone",
	} {
		root := t.TempDir()
		ingestFile(t, root, File, text)
		if got, _, err := ReadIngestAddress(root); err == nil || !strings.Contains(err.Error(), want) {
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

func TestSettingTheIngestStatesAllOfItAndKeepsComments(t *testing.T) {
	const before = "# mine: the file\nadmins: {} # mine: beside\n# mine: the repository\nrepo:\n  url: ssh://git@example.com/o/p\n"
	root := t.TempDir()
	ingestFile(t, root, File, before)
	read := func() string {
		raw, err := os.ReadFile(filepath.Join(root, File))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for _, c := range []struct {
		ingest Ingest
		want   string
	}{
		{Ingest{"mon", "https://o11y.example.net"}, before + "observability:\n  ingest:\n    cluster: mon\n    url: https://o11y.example.net\n"},
		{Ingest{Cluster: "ci"}, before + "observability:\n  ingest:\n    cluster: ci\n"},
		{Ingest{URL: "https://o11y.example.net"}, before + "observability:\n  ingest:\n    url: https://o11y.example.net\n"},
		{Ingest{}, before},
		{Ingest{}, before},
	} {
		if err := SetIngest(root, c.ingest); err != nil {
			t.Fatal(err)
		}
		if got := read(); got != c.want {
			t.Errorf("%+v gives:\n%s\nwant:\n%s", c.ingest, got, c.want)
		}
	}
	ingestFile(t, root, File, "observability:\n  # mine: why\n  ingest: { cluster: mon } # mine: which\nadmins: {}\n")
	if err := SetIngest(root, Ingest{}); err != nil {
		t.Fatal(err)
	}
	if got := read(); !strings.Contains(got, "# mine: why") || strings.Contains(got, "ingest:") {
		t.Errorf("a comment above the key is lost, or the key is not:\n%s", got)
	}
}

func TestAnIngestThatReadsAsAnotherTypeIsWrittenAsText(t *testing.T) {
	for _, before := range []string{"", "observability: { ingest: { cluster: mon } }\n", "observability: { ingest: { cluster: 'mon' } }\n"} {
		for _, name := range []string{"true", "null"} {
			root := t.TempDir()
			ingestFile(t, root, File, ingestZone+before)
			if err := SetIngest(root, Ingest{Cluster: name}); err != nil {
				t.Fatal(err)
			}
			if got, err := ReadIngest(root); err != nil || got.Cluster != name {
				t.Errorf("%s after %q reads as %+v, %v", name, before, got, err)
			}
		}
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

func TestAnEmptyClusterOfTheIngestIsForAPersonToCorrect(t *testing.T) {
	root := t.TempDir()
	ingestFile(t, root, File, ingestZone+"observability: { ingest: { cluster: '' } }\n")
	_, err := ReadReplacedIngest(root)
	if want := "autark8s.yaml: observability.ingest.cluster: must be a string that is not empty; correct it by hand"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestAnIngestThatCannotBeOneIsNotWritten(t *testing.T) {
	const before = ingestZone + "observability: { ingest: { cluster: mon } } # mine\n"
	root := t.TempDir()
	ingestFile(t, root, File, before)
	err := SetIngest(root, Ingest{Cluster: "mon-"})
	if want := `"mon-"` + notAHost; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if got, err := os.ReadFile(filepath.Join(root, File)); err != nil || string(got) != before {
		t.Errorf("the file changed: %v\n%s", err, got)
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
		"":                                       "",
		"ingest: { cluster: mon }":               "https://mon.infra.example.com",
		"ingest: { url: https://x.example.com }": "https://x.example.com",
		"base_remote_url: https://old.example.com/a": "https://old.example.com/a",
		"ingest: {}": "refused",
		"base_remote_url: http://old.example.com":                  "refused",
		"{ base_remote_url: https://a.b, ingest: { cluster: c } }": "refused",
	} {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			t.Fatal(err)
		}
		section := &yaml.Node{}
		if len(doc.Content) > 0 {
			section = doc.Content[0]
		}
		got, err := HostIngestAddress(section, "infra.example.com")
		if (err != nil) != (want == "refused") || err == nil && got != want {
			t.Errorf("%q gives %q, %v; want %s", text, got, err, want)
		}
	}
}
