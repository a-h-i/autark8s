// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// accepted is what the fake takes: an access key of key_id, token and maybe session, a role of role and token_file, or a key file of
// key_json.
func accepted(t *testing.T) dns.Accepted {
	t.Helper()
	dnstest.Install(t, "fake")
	dnstest.Describes(t, "fake")
	d, err := dns.Open(t.Context(), tooltest.Env(t, t.TempDir()), "main", project.DNSProvider{Driver: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := d.Accepts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestTheRefusalOfAnOldDriverFollowsWhoChoseItsVersion(t *testing.T) {
	dnstest.Install(t, "old")
	for chosen, want := range map[bool]string{false: "raise its version in mise.toml", true: "mise gave that version"} {
		d, err := dns.Find(t.Context(), tooltest.Env(t, t.TempDir()), "main", "old")
		if err != nil {
			t.Fatal(err)
		}
		d.Chosen = chosen
		if _, err := d.Settings(t.Context()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("chosen by the command %v: error %v, want %q", chosen, err, want)
		}
	}
}

func TestACredentialIsOneWholeType(t *testing.T) {
	a := accepted(t)
	for name, tc := range map[string]struct {
		given map[string]string
		want  map[string]string
		err   string
	}{
		"an access key":                 {given: map[string]string{"key_id": "a", "token": "b"}, want: map[string]string{"key_id": "a", "token": "b"}},
		"with what is optional":         {given: map[string]string{"key_id": "a", "token": "b", "session": "c"}, want: map[string]string{"key_id": "a", "token": "b", "session": "c"}},
		"an empty value is none":        {given: map[string]string{"key_id": "a", "token": "b", "session": "", "role": ""}, want: map[string]string{"key_id": "a", "token": "b"}},
		"a role":                        {given: map[string]string{"role": "a", "token_file": "/b"}, want: map[string]string{"role": "a", "token_file": "/b"}},
		"several lines where they fit":  {given: map[string]string{"key_json": "{\n}\n"}, want: map[string]string{"key_json": "{\n}\n"}},
		"a part names all that lacks":   {given: map[string]string{"session": "c"}, err: "access key lacks key_id, token"},
		"nothing names every type":      {err: "access key lacks key_id, token; or role lacks role, token_file; or key file lacks key_json"},
		"two types":                     {given: map[string]string{"key_id": "a", "token": "b", "role": "c"}, err: "they mix several types of credential"},
		"two whole types":               {given: map[string]string{"key_id": "a", "token": "b", "key_json": "{}"}, err: "they mix several types of credential"},
		"several lines where one fits":  {given: map[string]string{"key_id": "a", "token": "sensitive\n"}, err: "token has several lines"},
		"an unknown name":               {given: map[string]string{"key_id": "a", "sensitive": "b"}, err: "a name that the driver does not take"},
		"an unknown name with no value": {given: map[string]string{"key_id": "a", "token": "b", "sensitive": ""}, err: "a name that the driver does not take"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := a.Whole(tc.given)
			if tc.err == "" {
				if err != nil || !maps.Equal(got, tc.want) {
					t.Errorf("got %d values, %v", len(got), err)
				}
				return
			}
			if err == nil || !strings.HasPrefix(err.Error(), "they have "+tc.err) && !strings.HasPrefix(err.Error(), tc.err) {
				t.Fatalf("got %v, want %s", err, tc.err)
			}
			if strings.Contains(err.Error(), "sensitive") {
				t.Errorf("it shows what was given: %v", err)
			}
		})
	}
}

func TestCredentialsAreOneMappingOfStrings(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		want map[string]string
	}{
		"YAML":                          {"a: x\nb: 'y'\n", map[string]string{"a": "x", "b": "y"}},
		"JSON with escapes YAML lacks":  {`{"a":"\ud83d\ude00\/"}`, map[string]string{"a": "😀/"}},
		"a block keeps its line breaks": {"a: |\n  x\n  y\n", map[string]string{"a": "x\ny\n"}},
		"no value":                      {"a:\n", map[string]string{"a": ""}},
		"nothing":                       {"", map[string]string{}},
	} {
		if got, err := dns.ParseCredentials([]byte(tc.text)); err != nil || !maps.Equal(got, tc.want) {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
	for name, tc := range map[string]struct{ text, err string }{
		"a lone value":        {"sensitive", "not one JSON or YAML mapping"},
		"a list":              {"[sensitive]", "not one JSON or YAML mapping"},
		"broken YAML":         {"a: 'sensitive\n b: [", "not one JSON or YAML mapping"},
		"a name twice":        {"sensitive: x\nsensitive: y\n", "not one JSON or YAML mapping"},
		"two documents":       {"a: sensitive\n---\nb: x\n", "not one JSON or YAML mapping"},
		"a number":            {"sensitive: 123456\n", "put each value in quotes"},
		"a number in JSON":    {`{"sensitive": 123456}`, "put each value in quotes"},
		"a mapping in it":     {"a: { sensitive: x }\n", "put each value in quotes"},
		"what is not UTF-8":   {"a: \"sensitive\xff\"\n", "not UTF-8"},
		"an unknown YAML tag": {"a: !sensitive x\n---\n", "not one JSON or YAML mapping"},
	} {
		_, err := dns.ParseCredentials([]byte(tc.text))
		if err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Errorf("%s: got %v", name, err)
		} else if strings.Contains(err.Error(), "sensitive") || strings.Contains(err.Error(), "123456") {
			t.Errorf("%s: the error shows the input: %v", name, err)
		}
	}
}
