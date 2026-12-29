// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"encoding/binary"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	ingressFile = "name: ingress\n" +
		"provider_id: 42\n" +
		"vlan: 4000\n" +
		"# Keep the order of subnets: the position of a subnet sets its routing table on the nodes.\n" +
		"subnets:\n" +
		"  - { ip: \"198.51.100.0\", mask: 29, gateway: \"198.51.100.1\" }\n" +
		"  - { ip: \"192.0.2.0\", mask: 29, gateway: \"192.0.2.1\" }\n" +
		"clusters:\n" +
		"  ci: { addresses: [] } # runs our jobs\n" +
		"  production: { addresses: [{ ip: \"192.0.2.3\", prefix: 32 }] }\n"
	storageFile = "name: storage\n" +
		"vlan: 4001\n" +
		"clusters:\n" +
		"  observability: { addresses: [] }\n"
	// ingressHead is ingressFile down to the clusters, as it is written back.
	ingressHead = "name: ingress\n" +
		"provider_id: 42\n" +
		"vlan: 4000\n" +
		"# Keep the order of subnets: the position of a subnet sets its routing table on the nodes.\n" +
		"subnets:\n" +
		"  - {ip: \"198.51.100.0\", mask: 29, gateway: \"198.51.100.1\"}\n" +
		"  - {ip: \"192.0.2.0\", mask: 29, gateway: \"192.0.2.1\"}\n" +
		"clusters:\n"
	ciLine         = "  ci: {addresses: []} # runs our jobs\n"
	productionLine = "  production: {addresses: [{ip: \"192.0.2.3\", prefix: 32}]}\n"
)

// edited is the text of the vSwitch file raw after edit, checked against the schema.
func edited(t *testing.T, name, raw string, edit func(*Declaration)) string {
	t.Helper()
	d := &Declaration{switchFile: &switchFile{original: []byte(raw)}}
	if err := d.parse(); err != nil {
		t.Fatal(err)
	}
	edit(d)
	text, err := d.encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := topology.Validate("topology/vswitches/"+name+".yaml", text); err != nil {
		t.Errorf("%v\n%s", err, text)
	}
	return string(text)
}

func TestAddingClustersWritesThemWithoutAddresses(t *testing.T) {
	for _, c := range []struct {
		name, raw     string
		clusters      []string
		want          string
		added, listed []string
	}{
		{"ingress", ingressFile, []string{"staging"},
			ingressHead + ciLine + productionLine + "  staging: {addresses: []}\n",
			[]string{"staging"}, nil},
		{"spare", "name: spare\nclusters: {}\n", []string{"staging", "sandbox"},
			"name: spare\nclusters:\n  staging: {addresses: []}\n  sandbox: {addresses: []}\n",
			[]string{"staging", "sandbox"}, nil},
		{"ingress", ingressFile, []string{"production", "staging"},
			ingressHead + ciLine + productionLine + "  staging: {addresses: []}\n",
			[]string{"staging"}, []string{"production"}},
		{"ingress", ingressFile, []string{"production"},
			ingressHead + ciLine + productionLine,
			nil, []string{"production"}},
	} {
		var added, listed []string
		got := edited(t, c.name, c.raw, func(d *Declaration) { added, listed = d.addClusters(c.clusters) })
		if got != c.want {
			t.Errorf("adding %q:\n%s\nwant:\n%s", c.clusters, got, c.want)
		}
		if !slices.Equal(added, c.added) || !slices.Equal(listed, c.listed) {
			t.Errorf("adding %q: added %q, listed %q", c.clusters, added, listed)
		}
	}
}

func TestRemovingClustersKeepsTheRestAndItsComments(t *testing.T) {
	const below = "  # public addresses are a hand edit\n"
	for _, c := range []struct {
		name, raw         string
		clusters          []string
		want              string
		removed, unlisted []string
	}{
		{"ingress", ingressFile + below, []string{"production", "observability"},
			ingressHead + ciLine + below,
			[]string{"production"}, []string{"observability"}},
		{"ingress", ingressFile, []string{"observability"},
			ingressHead + ciLine + productionLine,
			nil, []string{"observability"}},
		{"ingress", ingressFile, []string{"production", "production"},
			ingressHead + ciLine,
			[]string{"production"}, nil},
		{"storage", storageFile, []string{"observability"},
			"name: storage\nvlan: 4001\nclusters: {}\n",
			[]string{"observability"}, nil},
		// A comment that a blank line parts from the entry is not directly above it.
		{"ingress", "name: ingress\n" + "clusters:\n" + "  # whole list\n" + "\n" + "  ci: {addresses: []}\n" + "  production: {addresses: []}\n",
			[]string{"ci"},
			"name: ingress\n" + "clusters:\n" + "  # whole list\n" + "  production: {addresses: []}\n",
			[]string{"ci"}, nil},
		{"ingress", betweenTwo, []string{"ci", "production"}, "name: ingress\nclusters: {}\n# below ci\n", []string{"ci", "production"}, nil},
		{"ingress", betweenTwo, []string{"production", "ci"}, "name: ingress\nclusters: {}\n# below ci\n", []string{"production", "ci"}, nil},
	} {
		root := switchProject(t, map[string]string{c.name: c.raw})
		change, err := RemoveSwitchClusters(root, c.name, c.clusters)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(change.Removed, c.removed) || !slices.Equal(change.Unlisted, c.unlisted) {
			t.Errorf("removing %q: removed %q, unlisted %q", c.clusters, change.Removed, change.Unlisted)
		}
		if c.removed == nil {
			// Nothing is written, so the file keeps its own layout.
			if got := switchText(t, root, c.name); got != c.raw {
				t.Errorf("removing %q rewrote the file:\n%s", c.clusters, got)
			}
			continue
		}
		got := edited(t, c.name, c.raw, func(d *Declaration) { d.removeClusters(change.Removed) })
		if got != c.want || switchText(t, root, c.name) != c.want {
			t.Errorf("removing %q:\n%s\nwant:\n%s", c.clusters, got, c.want)
		}
	}
}

// betweenTwo has a comment below ci that a blank line parts from production.
const betweenTwo = "name: ingress\n" + "clusters:\n" + "  ci: {addresses: []}\n" + "  # below ci\n" + "\n" + "  production: {addresses: []}\n"

func TestRemovingAClusterDropsOnlyTheCommentsBesideAndDirectlyAboveIt(t *testing.T) {
	const raw = "name: spare\n" +
		"clusters:\n" +
		"  # about the whole list\n" +
		"\n" +
		"  # about a\n" +
		"  a: {addresses: []} # beside a\n" +
		"  # below a\n" +
		"\n" +
		"  b:\n" +
		"    addresses:\n" +
		"      - ip: 192.0.2.3 # inside b\n" +
		"        prefix: 32\n" +
		"    # below b\n" +
		"  c: {addresses: []}\n"
	for cluster, want := range map[string]string{
		"a": "name: spare\nclusters:\n  # about the whole list\n\n  # below a\n  b:\n    addresses:\n      - ip: 192.0.2.3 # inside b\n        prefix: 32\n        # below b\n  c: {addresses: []}\n",
		"b": "name: spare\nclusters:\n  # about the whole list\n\n  # about a\n  a: {addresses: []} # beside a\n  # below a\n\n  # below b\n  c: {addresses: []}\n",
	} {
		if got := edited(t, "spare", raw, func(d *Declaration) { d.removeClusters([]string{cluster}) }); got != want {
			t.Errorf("removing %s:\n%s\nwant:\n%s", cluster, got, want)
		}
	}
	last := "name: spare\nclusters:\n  a: {addresses: []}\n  # below a\n"
	want := "name: spare\nclusters: {}\n# below a\n"
	if got := edited(t, "spare", last, func(d *Declaration) { d.removeClusters([]string{"a"}) }); got != want {
		t.Errorf("removing the only entry:\n%s\nwant:\n%s", got, want)
	}
}

func TestACommentBesideTheClustersStaysBesideThem(t *testing.T) {
	const empty = "name: spare\nclusters: {} # who\nvlan: 4000\n"
	const full = "name: spare\nclusters: # who\n  a: {addresses: []}\nvlan: 4000\n"
	if got := edited(t, "spare", empty, func(d *Declaration) { d.addClusters([]string{"a"}) }); got != full {
		t.Errorf("adding the first:\n%s\nwant:\n%s", got, full)
	}
	if got := edited(t, "spare", full, func(d *Declaration) { d.removeClusters([]string{"a"}) }); got != empty {
		t.Errorf("removing the last:\n%s\nwant:\n%s", got, empty)
	}
}

// switchProject is a project with the clusters of the scenarios and the vSwitch files, by name.
func switchProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for _, c := range []string{"ci", "observability", "production", "sandbox", "staging"} {
		writeProjectFile(t, root, "topology/clusters/"+c+".yaml", "name: "+c+"\n")
	}
	for name, text := range files {
		writeProjectFile(t, root, "topology/vswitches/"+name+".yaml", text)
	}
	return root
}

func switchText(t *testing.T, root, name string) string {
	t.Helper()
	raw, err := os.ReadFile(topology.VSwitchFile(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAddingClustersIsRefusedWholeAndWritesNothing(t *testing.T) {
	const both = "  production: { addresses: [] }\n"
	for _, c := range []struct {
		clusters []string
		storage  string // added to storage.yaml
		gone     string // a cluster whose file is removed
		want     string
	}{
		{clusters: []string{"staging", "observability"}, want: "cluster observability is on vSwitch storage already"},
		{clusters: []string{"observability", "nope"}, want: "the project has no cluster nope ("},
		{clusters: []string{"nope", "nope"}, want: "cluster nope is named twice"},
		{clusters: []string{"production"}, storage: both, want: "cluster production is on vSwitch storage already"},
		{clusters: []string{"production"}, gone: "production", want: "the project has no cluster production ("},
		{clusters: []string{"staging", "Ci"}, want: `"Ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter`},
	} {
		root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": storageFile + c.storage})
		if c.gone != "" {
			if err := os.Remove(topology.ClusterFile(root, c.gone)); err != nil {
				t.Fatal(err)
			}
		}
		change, err := AddSwitchClusters(root, "ingress", c.clusters)
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("adding %q: %v, want %q", c.clusters, err, c.want)
		}
		if !reflect.DeepEqual(change, SwitchChange{}) || switchText(t, root, "ingress") != ingressFile {
			t.Errorf("adding %q: %+v, and the file:\n%s", c.clusters, change, switchText(t, root, "ingress"))
		}
	}
}

func TestAddingAListedClusterAloneWritesNothing(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	change, err := AddSwitchClusters(root, "ingress", []string{"production"})
	want := SwitchChange{VSwitch: "ingress", Path: topology.VSwitchFile(root, "ingress"), Bound: true, Listed: []string{"production"}}
	if err != nil || !reflect.DeepEqual(change, want) {
		t.Errorf("%+v, %v", change, err)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("rewrote the file:\n%s", got)
	}
}

func TestAddingClustersSavesTheFile(t *testing.T) {
	root := switchProject(t, map[string]string{"storage": storageFile})
	change, err := AddSwitchClusters(root, "storage", []string{"staging", "sandbox"})
	want := SwitchChange{VSwitch: "storage", Path: topology.VSwitchFile(root, "storage"), Added: []string{"staging", "sandbox"}}
	if err != nil || !reflect.DeepEqual(change, want) {
		t.Errorf("%+v, %v", change, err)
	}
	text := "name: storage\nvlan: 4001\nclusters:\n  observability: {addresses: []}\n  staging: {addresses: []}\n  sandbox: {addresses: []}\n"
	if got := switchText(t, root, "storage"); got != text {
		t.Errorf("file:\n%s", got)
	}
	entries, err := os.ReadDir(root + "/topology/vswitches")
	if err != nil || len(entries) != 1 {
		t.Errorf("left beside the file: %v, %v", entries, err)
	}
}

// A cluster file that says another name stops add, which looks the cluster up, and not remove.
func TestAClusterFileThatSaysAnotherNameStopsOnlyAdd(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	for _, c := range []string{"staging", "production"} {
		writeProjectFile(t, root, "topology/clusters/"+c+".yaml", "name: other\n")
	}
	_, err := AddSwitchClusters(root, "ingress", []string{"staging"})
	if want := "topology/clusters/staging.yaml: name is other, but the file is staging.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("rewrote the file:\n%s", got)
	}
	change, err := RemoveSwitchClusters(root, "ingress", []string{"production"})
	if err != nil || !slices.Equal(change.Removed, []string{"production"}) {
		t.Errorf("remove: %+v, %v", change, err)
	}
}

func TestAddingAClusterThatYAMLReadsAsNoStringQuotesIt(t *testing.T) {
	root := switchProject(t, map[string]string{"storage": storageFile})
	for _, c := range []string{"true", "null"} {
		writeProjectFile(t, root, "topology/clusters/"+c+".yaml", "name: \""+c+"\"\n")
	}
	if _, err := AddSwitchClusters(root, "storage", []string{"true", "null"}); err != nil {
		t.Fatal(err)
	}
	text := "name: storage\nvlan: 4001\nclusters:\n  observability: {addresses: []}\n  \"true\": {addresses: []}\n  \"null\": {addresses: []}\n"
	if got := switchText(t, root, "storage"); got != text {
		t.Errorf("file:\n%s", got)
	}
}

func TestRemovingAClusterRepairsOneThatIsOnTwoVSwitches(t *testing.T) {
	both := storageFile + "  production: { addresses: [{ ip: \"203.0.113.7\", prefix: 32 }] }\n"
	root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": both, "broken": "name: [\n"})
	if err := os.Remove(topology.ClusterFile(root, "production")); err != nil {
		t.Fatal(err)
	}
	change, err := RemoveSwitchClusters(root, "storage", []string{"production"})
	if err != nil {
		t.Fatal(err)
	}
	released := []Released{{Cluster: "production", Blocks: []string{"203.0.113.7/32"}, NoFile: true}}
	if !slices.Equal(change.Removed, []string{"production"}) || !reflect.DeepEqual(change.Released, released) {
		t.Errorf("%+v", change)
	}
	if got, want := switchText(t, root, "storage"), "name: storage\nvlan: 4001\nclusters:\n  observability: {addresses: []}\n"; got != want {
		t.Errorf("storage:\n%s", got)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("ingress:\n%s", got)
	}
}

func TestRemovingIsRefusedForANameThatIsNoClusters(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	_, err := RemoveSwitchClusters(root, "ingress", []string{"production", "Ci"})
	if err == nil || err.Error() != `"Ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter` {
		t.Error(err)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("rewrote the file:\n%s", got)
	}
}

// withProduction is ingressFile with the address production has, as written between the braces.
func withProduction(address string) string {
	return strings.Replace(ingressFile, `{ ip: "192.0.2.3", prefix: 32 }`, address, 1)
}

func TestAFileThatWouldFailItsSchemaIsNotWritten(t *testing.T) {
	raw := withProduction(`{ ip: "192.0.2.3" }`)
	root := switchProject(t, map[string]string{"ingress": raw})
	_, err := RemoveSwitchClusters(root, "ingress", []string{"ci"})
	want := "topology/vswitches/ingress.yaml:\n  - at '/clusters/production/addresses/0': missing property 'prefix'"
	if err == nil || err.Error() != want {
		t.Errorf("%q, want %q", err, want)
	}
	if got := switchText(t, root, "ingress"); got != raw {
		t.Errorf("rewrote the file:\n%s", got)
	}
}

func TestAnAddressTheSchemaRefusesIsNotPrinted(t *testing.T) {
	const refusal = "production has an address in topology/vswitches/ingress.yaml that is not an IPv4 address with a prefix from 0 to 32: correct it first"
	for _, c := range []struct {
		address string
		taken   bool
	}{
		{address: `{ prefix: 32 }`},
		{address: `{ ip: "192.0.2.3" }`},
		{address: `{ ip: "192.0.2.3\nnext: x", prefix: 32 }`},
		{address: `{ ip: "192.0.2.3", prefix: 33 }`},
		{address: `{ ip: "192.0.2.3", prefix: 32.5 }`},
		{address: `{ ip: "0.0.0.0", prefix: 0 }`, taken: true},
	} {
		raw := withProduction(c.address)
		root := switchProject(t, map[string]string{"ingress": raw})
		change, err := RemoveSwitchClusters(root, "ingress", []string{"production"})
		if c.taken {
			released := []Released{{Cluster: "production", Blocks: []string{"0.0.0.0/0"}}}
			if err != nil || !reflect.DeepEqual(change.Released, released) {
				t.Errorf("%s: %+v, %v", c.address, change.Released, err)
			}
			continue
		}
		if err == nil || err.Error() != refusal {
			t.Errorf("%s: %v", c.address, err)
		}
		if got := switchText(t, root, "ingress"); got != raw {
			t.Errorf("%s: rewrote the file:\n%s", c.address, got)
		}
	}
}

func TestALookupThatFailsForAnotherReasonCountsAsAFileThatIsThere(t *testing.T) {
	if noFile(fs.ErrPermission) {
		t.Error("fs.ErrPermission says the file is not there")
	}
}

func TestALayoutThatWouldLoseACommentOrAValueIsRefused(t *testing.T) {
	const refusal = "topology/vswitches/ingress.yaml: this layout can't be changed without losing a comment or a value: edit the file by hand"
	for name, c := range map[string]struct {
		raw    string
		add    string
		remove string
	}{
		"a bare CR after the removed entry": {
			raw:    "name: ingress\nclusters:\n  production: {addresses: []}\n  ci: {addresses: []}\rprovider_id: 42\nvlan: 4000\n",
			remove: "ci",
		},
		"CR line ends alone": {raw: "name: ingress\rclusters:\r  ci: {addresses: []}\r", remove: "ci"},
		"mixed line ends":    {raw: "name: ingress\r\nclusters:\n  ci: {addresses: []}\n", remove: "ci"},
		"a CR added to":      {raw: "name: ingress\rclusters:\r  ci: {addresses: []}\r", add: "staging"},
		"a Unicode line separator": {
			raw:    "name: ingress\nclusters:\n  production: {addresses: []}\n  ci: {addresses: []}\u2028provider_id: 42\n",
			remove: "ci",
		},
		"a detached comment in braces, added to": {
			raw: "name: ingress\nclusters: {\n  # detached\n\n  ci: {addresses: []}\n}\n",
			add: "observability",
		},
		"a detached comment in braces, removed from": {
			raw:    "name: ingress\nclusters: {\n  ci: {addresses: []},\n  # detached\n\n  production: {addresses: []}\n}\n",
			remove: "ci",
		},
		"UTF-16, added to": {
			raw: asUTF16("name: ingress\nclusters: {\n  # detached\n\n  ci: {addresses: []}\n}\n"),
			add: "staging",
		},
		"UTF-16, removed from": {
			raw:    asUTF16("name: ingress\nclusters: {\n  ci: {addresses: []},\n  # detached\n\n  production: {addresses: []}\n}\n"),
			remove: "ci",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := switchProject(t, map[string]string{"ingress": c.raw})
			var err error
			if c.add != "" {
				_, err = AddSwitchClusters(root, "ingress", []string{c.add})
			} else {
				_, err = RemoveSwitchClusters(root, "ingress", []string{c.remove})
			}
			if err == nil || err.Error() != refusal {
				t.Errorf("%v", err)
			}
			if got := switchText(t, root, "ingress"); got != c.raw {
				t.Errorf("rewrote the file:\n%q", got)
			}
		})
	}
}

// asUTF16 is text in little-endian UTF-16 after its byte order mark.
func asUTF16(text string) string {
	raw := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(text)) {
		raw = binary.LittleEndian.AppendUint16(raw, unit)
	}
	return string(raw)
}

func TestAFileWithCRLFLineEndsIsChanged(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": "name: ingress\r\nclusters: # who\r\n  ci: {addresses: []}\r\n"})
	if _, err := RemoveSwitchClusters(root, "ingress", []string{"ci"}); err != nil {
		t.Fatal(err)
	}
	if got := switchText(t, root, "ingress"); got != "name: ingress\nclusters: {} # who\n" {
		t.Errorf("%q", got)
	}
}
