// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"reflect"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func block(ip string, prefix int) topology.AddressBlock {
	return topology.AddressBlock{IP: ip, Prefix: prefix}
}

func TestBlocksAreAddedOnceAfterThoseTheClusterHas(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile})
	v := taken(t, root, "ingress")

	done, err := v.AddBlocks("production", block("192.0.2.3", 32), block("198.51.100.4", 31), block("198.51.100.4", 31))
	if err == nil {
		err = v.Save()
	}

	if err != nil || !reflect.DeepEqual(done.Added, []string{"198.51.100.4/31"}) || !reflect.DeepEqual(done.Present, []string{"192.0.2.3/32"}) {
		t.Fatalf("%v, %+v", err, done)
	}
	want := []any{map[string]any{"ip": "192.0.2.3", "prefix": 32}, map[string]any{"ip": "198.51.100.4", "prefix": 31}}
	if got := data(t, root, "ingress")["clusters"].(map[string]any)["production"].(map[string]any)["addresses"]; !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestBlocksAreTakenOutAlsoBesideOnesThatAreWrong(t *testing.T) {
	const raw = "name: blue\nvlan: 4000\nsubnets: nonsense\nclusters:\n" +
		"  ci: { addresses: [{ ip: 203.0.113.3, prefix: 32 }, { ip: 192.0.2.9, prefix: 30 }, { ip: 192.0.2.2, prefix: 32 }] }\n"
	root := switchProject(t, map[string]string{"blue": raw})
	v := taken(t, root, "blue")

	done, err := v.RemoveBlocks("ci", block("203.0.113.3", 32), block("192.0.2.9", 30), block("203.0.113.3", 32))
	if err == nil {
		err = v.Save()
	}

	if err != nil || !reflect.DeepEqual(done.Removed, []string{"203.0.113.3/32", "192.0.2.9/30"}) {
		t.Fatalf("%v, %+v", err, done)
	}
	want := []any{map[string]any{"ip": "192.0.2.2", "prefix": 32}}
	if got := data(t, root, "blue")["clusters"].(map[string]any)["ci"].(map[string]any)["addresses"]; !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestABlockChangeIsRefused(t *testing.T) {
	const raw = "name: blue\nvlan: 4000\nsubnets:\n  - { ip: 192.0.2.0, mask: 29, gateway: 192.0.2.1 }\nclusters:\n  ci: &shared { addresses: [{ ip: 192.0.2.2, prefix: 32 }] }\n  production: *shared\n  staging: { addresses: [] }\n"
	for _, c := range []struct {
		raw, cluster string
		remove       bool
		want         string
	}{
		{raw: ingressFile, cluster: "staging", want: "ingress does not list staging: put it on the vSwitch with `autark8s vswitch cluster add ingress staging`"},
		{raw: ingressFile, cluster: "staging", remove: true, want: "ingress does not list staging"},
		{raw: ingressFile, cluster: "Bad", want: "Bad"},
		{raw: raw, cluster: "staging", want: "nulls, aliases and merges are unsafe"},
		{raw: raw, cluster: "ci", remove: true, want: "nulls, aliases and merges are unsafe"},
	} {
		name := "ingress"
		if c.raw == raw {
			name = "blue"
		}
		root := switchProject(t, map[string]string{name: c.raw})
		v := taken(t, root, name)

		var err error
		if c.remove {
			_, err = v.RemoveBlocks(c.cluster, block("192.0.2.2", 32))
		} else {
			_, err = v.AddBlocks(c.cluster, block("192.0.2.4", 32))
		}

		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s remove=%v: %v", c.cluster, c.remove, err)
		}
		if got := switchText(t, root, name); got != c.raw {
			t.Errorf("a refusal wrote the file:\n%s", got)
		}
	}
}

func TestANewVSwitchsSubnetsAreChecked(t *testing.T) {
	root := switchProject(t, nil)
	_, err := Open(root).AddVSwitch(project.VSwitch{Name: "public", Subnets: []topology.Subnet{subnet("192.0.2.1", "192.0.2.1")}})
	if err == nil || err.Error() != "subnet 192.0.2.1/29 is not aligned: the /29 there is 192.0.2.0/29" {
		t.Errorf("%v", err)
	}
}
