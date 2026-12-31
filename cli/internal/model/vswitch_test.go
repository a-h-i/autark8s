// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package model

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	ingressFile = "name: ingress\n" +
		"provider_id: 42\n" +
		"vlan: 4000\n" +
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
)

// change runs edit on the vSwitch and saves it, as the commands do.
func change(root, name string, edit func(*VSwitch) (ClusterChange, error)) (ClusterChange, string, error) {
	p := Open(root)
	v, err := p.VSwitch(name)
	if err != nil {
		return ClusterChange{}, "", err
	}
	defer v.Close()
	done, err := edit(v)
	if err != nil {
		return ClusterChange{}, "", err
	}
	warning := p.Elsewhere()
	if err := v.Save(); err != nil {
		return ClusterChange{}, warning, err
	}
	return done, warning, nil
}

func add(root, name string, clusters ...string) (ClusterChange, error) {
	done, _, err := change(root, name, func(v *VSwitch) (ClusterChange, error) { return v.AddClusters(clusters...) })
	return done, err
}

func remove(root, name string, clusters ...string) (ClusterChange, error) {
	done, _, err := change(root, name, func(v *VSwitch) (ClusterChange, error) { return v.RemoveClusters(clusters...) })
	return done, err
}

// listed is the addresses of each cluster the vSwitch file holds, as "ip/prefix" words.
func listed(t *testing.T, root, name string) map[string]string {
	t.Helper()
	var file struct {
		Clusters map[string]struct {
			Addresses []struct {
				IP     string
				Prefix int
			}
		}
	}
	if err := yaml.Unmarshal([]byte(switchText(t, root, name)), &file); err != nil {
		t.Fatal(err)
	}
	clusters := map[string]string{}
	for c, on := range file.Clusters {
		words := []string{}
		for _, a := range on.Addresses {
			words = append(words, fmt.Sprintf("%s/%d", a.IP, a.Prefix))
		}
		clusters[c] = strings.Join(words, " ")
	}
	return clusters
}

// cluster is a cluster file that passes its schema.
func cluster(name string) string {
	node := "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10, host: a"
	return "name: " + name + "\nid: 7\nrequirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\n" +
		"extensions: []\napi_hostname: api.example.org\nhosts: [a]\nnode_pools:\n  first: {role: controlplane, nodes: {primary: {ip_last_octet: 10, " + node + "}}}\n"
}

// switchProject is a project with five clusters and the vSwitch files, by name.
func switchProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for _, c := range []string{"ci", "observability", "production", "sandbox", "staging"} {
		writeFile(t, root, "topology/clusters/"+c+".yaml", cluster(c))
	}
	for name, text := range files {
		writeFile(t, root, "topology/vswitches/"+name+".yaml", text)
	}
	return root
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func switchText(t *testing.T, root, name string) string {
	t.Helper()
	raw, err := os.ReadFile(topology.VSwitchFile(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRemovingClustersTakesTheirEntriesAndNoOthers(t *testing.T) {
	ingress := map[string]string{"ci": "", "production": "192.0.2.3/32"}
	for _, c := range []struct {
		name, raw         string
		clusters          []string
		removed, unlisted []string
		left              map[string]string
	}{
		{"ingress", ingressFile, []string{"production", "observability"}, []string{"production"}, []string{"observability"}, map[string]string{"ci": ""}},
		{"ingress", ingressFile, []string{"observability"}, nil, []string{"observability"}, ingress},
		{"ingress", ingressFile, []string{"production", "production"}, []string{"production"}, nil, map[string]string{"ci": ""}},
		{"storage", storageFile, []string{"observability"}, []string{"observability"}, nil, map[string]string{}},
	} {
		root := switchProject(t, map[string]string{c.name: c.raw})
		done, err := remove(root, c.name, c.clusters...)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(done.Removed, c.removed) || !slices.Equal(done.Unlisted, c.unlisted) {
			t.Errorf("removing %q: removed %q, unlisted %q", c.clusters, done.Removed, done.Unlisted)
		}
		if got := listed(t, root, c.name); !reflect.DeepEqual(got, c.left) {
			t.Errorf("removing %q left %q, want %q", c.clusters, got, c.left)
		}
		if c.removed == nil && switchText(t, root, c.name) != c.raw {
			t.Errorf("removing %q rewrote the file:\n%s", c.clusters, switchText(t, root, c.name))
		}
	}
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
		change, err := add(root, "ingress", c.clusters...)
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("adding %q: %v, want %q", c.clusters, err, c.want)
		}
		if !reflect.DeepEqual(change, ClusterChange{}) || switchText(t, root, "ingress") != ingressFile {
			t.Errorf("adding %q: %+v, and the file:\n%s", c.clusters, change, switchText(t, root, "ingress"))
		}
	}
}

func TestAddingAListedClusterAloneWritesNothing(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	change, err := add(root, "ingress", "production")
	want := ClusterChange{VSwitch: "ingress", Path: topology.VSwitchFile(root, "ingress"), Bound: true, Listed: []string{"production"}}
	if err != nil || !reflect.DeepEqual(change, want) {
		t.Errorf("%+v, %v", change, err)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("rewrote the file:\n%s", got)
	}
}

func TestAddingClustersSavesTheFile(t *testing.T) {
	root := switchProject(t, map[string]string{"storage": storageFile})
	change, err := add(root, "storage", "staging", "sandbox")
	want := ClusterChange{VSwitch: "storage", Path: topology.VSwitchFile(root, "storage"), Added: []string{"staging", "sandbox"}}
	if err != nil || !reflect.DeepEqual(change, want) {
		t.Errorf("%+v, %v", change, err)
	}
	if got := listed(t, root, "storage"); !reflect.DeepEqual(got, map[string]string{"observability": "", "staging": "", "sandbox": ""}) {
		t.Errorf("file lists %q", got)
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
		writeFile(t, root, "topology/clusters/"+c+".yaml", "name: other\n")
	}
	_, err := add(root, "ingress", "staging")
	if want := "topology/clusters/staging.yaml: name is other, but the file is staging.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("rewrote the file:\n%s", got)
	}
	change, err := remove(root, "ingress", "production")
	if err != nil || !slices.Equal(change.Removed, []string{"production"}) {
		t.Errorf("remove: %+v, %v", change, err)
	}
}

func TestAddingAClusterThatYAMLReadsAsNoStringQuotesIt(t *testing.T) {
	root := switchProject(t, map[string]string{"storage": storageFile})
	for _, c := range []string{"true", "null"} {
		writeFile(t, root, "topology/clusters/"+c+".yaml", "name: \""+c+"\"\n")
	}
	if _, err := add(root, "storage", "true", "null"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"true":`, `"null":`} {
		if got := switchText(t, root, "storage"); !strings.Contains(got, want) {
			t.Errorf("no %s in the file:\n%s", want, got)
		}
	}
}

func TestRemovingAClusterRepairsOneThatIsOnTwoVSwitches(t *testing.T) {
	both := storageFile + "  production: { addresses: [{ ip: \"203.0.113.7\", prefix: 32 }] }\n"
	root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": both, "broken": "name: [\n"})
	if err := os.Remove(topology.ClusterFile(root, "production")); err != nil {
		t.Fatal(err)
	}
	change, err := remove(root, "storage", "production")
	if err != nil {
		t.Fatal(err)
	}
	released := []Released{{Cluster: "production", Blocks: []string{"203.0.113.7/32"}, NoFile: true}}
	if !slices.Equal(change.Removed, []string{"production"}) || !reflect.DeepEqual(change.Released, released) {
		t.Errorf("%+v", change)
	}
	if got := listed(t, root, "storage"); !reflect.DeepEqual(got, map[string]string{"observability": ""}) {
		t.Errorf("storage lists %q", got)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("ingress:\n%s", got)
	}
}

func TestRemovingIsRefusedForANameThatIsNoClusters(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	_, err := remove(root, "ingress", "production", "Ci")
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
	_, err := remove(root, "ingress", "ci")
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
		{address: `{ ip: "fe80::1%\e[2J", prefix: 32 }`},
		{address: `{ ip: "0.0.0.0", prefix: 0 }`, taken: true},
	} {
		raw := withProduction(c.address)
		root := switchProject(t, map[string]string{"ingress": raw})
		change, err := remove(root, "ingress", "production")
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

func TestAFaultInTheClustersRefusesAndWritesNothing(t *testing.T) {
	const prefix = "topology/vswitches/ingress.yaml"
	for name, c := range map[string]struct{ raw, want string }{
		"an alias":      {"name: ingress\nclusters:\n  ci: &a {addresses: []}\n  production: *a\n", prefix + ": invalid vSwitch YAML at line 4: nulls, aliases and merges are unsafe for clusters or provider fields"},
		"a merge":       {"name: ingress\nclusters:\n  ci: &a {addresses: []}\n  production: {<<: *a}\n", prefix + ": invalid vSwitch YAML at line 4: nulls, aliases and merges are unsafe for clusters or provider fields"},
		"a null":        {"name: ingress\nclusters:\n  ci: {addresses: }\n", prefix + ": invalid vSwitch YAML at line 3: nulls, aliases and merges are unsafe for clusters or provider fields"},
		"no map":        {"name: ingress\n", prefix + ":\n  - at '': missing property 'clusters'"},
		"two documents": {"name: ingress\nclusters: {}\n---\nname: ingress\n", ": expected one YAML document"},
	} {
		root := switchProject(t, map[string]string{"ingress": c.raw})
		_, err := add(root, "ingress", "staging")
		if err == nil || !strings.HasSuffix(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if got := switchText(t, root, "ingress"); got != c.raw {
			t.Errorf("%s: rewrote the file:\n%s", name, got)
		}
	}
}

func TestAClusterFileThatDoesNotParseRefusesAdd(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	writeFile(t, root, "topology/clusters/staging.yaml", "name: wrong\n---\nbad: [\n")
	_, err := add(root, "ingress", "staging")
	if err == nil || !strings.Contains(err.Error(), "staging.yaml: invalid YAML near line ") {
		t.Error(err)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("rewrote the file:\n%s", got)
	}
}

// A name is read only from a map whose keys an edit would take.
func TestAnAnchoredNameKeyRefusesAdd(t *testing.T) {
	for _, value := range []string{"staging", "!!binary c3RhZ2luZw=="} {
		root := switchProject(t, map[string]string{"ingress": ingressFile})
		writeFile(t, root, "topology/clusters/staging.yaml", "&field "+strings.Replace(cluster("staging"), "staging", value, 1))
		_, err := add(root, "ingress", "staging")
		want := "topology/clusters/staging.yaml: a key has an anchor, is not a string or is given twice, so its name can't be read: correct that key"
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", value, err, want)
		}
		if got := switchText(t, root, "ingress"); got != ingressFile {
			t.Errorf("%s: rewrote the file:\n%s", value, got)
		}
	}
}

func TestASecondChangeKeepsTheFirstReadAsTheBaseline(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	v, err := Open(root).VSwitch("ingress")
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if _, err := v.AddClusters("staging"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "topology/clusters/staging.yaml", cluster("staging")+"# edited\n")
	if _, err := v.AddClusters("staging"); err != nil {
		t.Fatal(err)
	}
	if err := v.Save(); err == nil || err.Error() != topology.ClusterFile(root, "staging")+" changed during operation" {
		t.Error(err)
	}
}

// kept is what a vSwitch file holds beside its clusters.
func kept(t *testing.T, text string) map[string]any {
	t.Helper()
	var file map[string]any
	if err := yaml.Unmarshal([]byte(text), &file); err != nil {
		t.Fatal(err)
	}
	delete(file, "clusters")
	return file
}

func TestAChangeKeepsWhatIsNotAClusters(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	for _, edit := range []func() (ClusterChange, error){
		func() (ClusterChange, error) { return add(root, "ingress", "staging") },
		func() (ClusterChange, error) { return remove(root, "ingress", "production") },
	} {
		if _, err := edit(); err != nil {
			t.Fatal(err)
		}
		if got, want := kept(t, switchText(t, root, "ingress")), kept(t, ingressFile); !reflect.DeepEqual(got, want) {
			t.Errorf("kept %v, want %v", got, want)
		}
	}
}

func TestARemovalDoesNotJudgeWhatItRemoves(t *testing.T) {
	const start = "name: ingress\nclusters:\n  ci: &plain {addresses: []}\n  production: "
	for name, entry := range map[string]string{
		"an unknown key":               "{addresses: [], note: x}",
		"an unknown key in an address": "{addresses: [{ip: 192.0.2.3, prefix: 32, note: x}]}",
		"no addresses":                 "{}",
		"addresses that are no list":   "{addresses: none}",
		"an entry that is no map":      "5",
		"a null":                       "",
		"an alias of an entry":         "*plain",
	} {
		root := switchProject(t, map[string]string{"ingress": start + entry + "\n"})
		if _, err := remove(root, "ingress", "production"); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := listed(t, root, "ingress"); !reflect.DeepEqual(got, map[string]string{"ci": ""}) {
			t.Errorf("%s: the file lists %q", name, got)
		}
	}
}

func TestARemovalRefusesAFaultInAnEntryThatStays(t *testing.T) {
	const prefix = "topology/vswitches/ingress.yaml"
	for name, c := range map[string]struct{ raw, want string }{
		"an unknown key": {"name: ingress\nclusters:\n  ci: {addresses: [], note: x}\n  production: {addresses: []}\n",
			prefix + ":\n  - at '/clusters/ci': additional properties 'note' not allowed"},
		"an alias of the removed entry": {"name: ingress\nclusters:\n  production: &a {addresses: []}\n  ci: *a\n",
			prefix + ": invalid vSwitch YAML at line 4: nulls, aliases and merges are unsafe for clusters or provider fields"},
	} {
		root := switchProject(t, map[string]string{"ingress": c.raw})
		_, err := remove(root, "ingress", "production")
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if got := switchText(t, root, "ingress"); got != c.raw {
			t.Errorf("%s: rewrote the file:\n%s", name, got)
		}
	}
}

func TestAFaultOutsideTheClustersWarnsAndDoesNotStop(t *testing.T) {
	const end = ": run `autark8s check`"
	const start = "warning: this command does not use what is wrong in topology/vswitches/ingress.yaml"
	for name, c := range map[string]struct{ fields, want string }{
		"vlan":        {"vlan: 12\n", start + end},
		"provider_id": {"provider_id: none\n", start + end},
		"subnets":     {"subnets: [{ip: 192.0.2.1, mask: 29, gateway: 192.0.2.1}]\n", start + " (invalid or duplicate subnet or gateway)" + end},
		"an alias":    {"vlan: &v 4000\nprovider_id: *v\n", start + " (invalid vSwitch YAML at line 3: nulls, aliases and merges are unsafe for clusters or provider fields)" + end},
		"nothing":     {"vlan: 4000\n", ""},
	} {
		root := switchProject(t, map[string]string{"ingress": "name: ingress\n" + c.fields + "clusters: {}\n"})
		_, warning, err := change(root, "ingress", func(v *VSwitch) (ClusterChange, error) { return v.AddClusters("ci") })
		if err != nil || warning != c.want {
			t.Errorf("%s: %v, warned %q, want %q", name, err, warning, c.want)
		}
		if got := listed(t, root, "ingress"); !reflect.DeepEqual(got, map[string]string{"ci": ""}) {
			t.Errorf("%s: the file lists %q", name, got)
		}
	}
}

func TestAddingWarnsOfTheOtherFilesItReadAndRemovingDoesNotReadThem(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": storageFile + "vlanx: 1\n"})
	writeFile(t, root, "topology/clusters/staging.yaml", "name: staging\n")
	_, warning, err := change(root, "ingress", func(v *VSwitch) (ClusterChange, error) { return v.AddClusters("staging") })
	want := "warning: this command does not use what is wrong in topology/clusters/staging.yaml, topology/vswitches/storage.yaml: run `autark8s check`"
	if err != nil || warning != want {
		t.Errorf("add: %v, warned %q, want %q", err, warning, want)
	}
	_, warning, err = change(root, "ingress", func(v *VSwitch) (ClusterChange, error) { return v.RemoveClusters("ci") })
	if err != nil || warning != "" {
		t.Errorf("remove: %v, warned %q", err, warning)
	}
}

func TestAnUnknownFieldRefusesTheSaveAlone(t *testing.T) {
	raw := ingressFile + "vlna: 4000\n"
	root := switchProject(t, map[string]string{"ingress": raw})
	_, err := remove(root, "ingress", "ci")
	if want := "topology/vswitches/ingress.yaml:\n  - at '': additional properties 'vlna' not allowed"; err == nil || err.Error() != want {
		t.Errorf("%v, want %q", err, want)
	}
	if _, err := add(root, "ingress", "ci"); err != nil {
		t.Errorf("a change of nothing: %v", err)
	}
	if got := switchText(t, root, "ingress"); got != raw {
		t.Errorf("rewrote the file:\n%s", got)
	}
}

func TestCheckWritesNothing(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	v, err := Open(root).VSwitch("ingress")
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if _, err := v.AddClusters("staging"); err != nil {
		t.Fatal(err)
	}
	if err := v.Check(); err != nil {
		t.Fatal(err)
	}
	if got := switchText(t, root, "ingress"); got != ingressFile {
		t.Errorf("rewrote the file:\n%s", got)
	}
}

func TestAFileReadForTheChangeThatChangedSinceRefuses(t *testing.T) {
	for _, rel := range []string{"topology/vswitches/ingress.yaml", "topology/vswitches/storage.yaml", "topology/clusters/staging.yaml"} {
		root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": storageFile})
		v, err := Open(root).VSwitch("ingress")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.AddClusters("staging"); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, rel)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, rel, string(raw)+"# edited\n")
		for step, run := range map[string]func() error{"check": v.Check, "save": v.Save} {
			if err := run(); err == nil || err.Error() != path+" changed during operation" {
				t.Errorf("%s after an edit of %s: %v", step, rel, err)
			}
		}
		v.Close()
		if got := listed(t, root, "ingress"); got["staging"] != "" || len(got) != 2 {
			t.Errorf("after an edit of %s the file lists %q", rel, got)
		}
	}
}
