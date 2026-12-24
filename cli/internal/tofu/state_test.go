// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"reflect"
	"strings"
	"testing"
)

const pulled = `{"version":4,"serial":3,"resources":[
{"mode":"managed","type":"aws_route53_record","name":"cluster","instances":[
{"index_key":"k8s.ci.example.com A","attributes":{"id":"Z1_k8s.ci.example.com_A","secret":"s3cret"}}]},
{"module":"module.cluster","mode":"managed","type":"azurerm_dns_zone","name":"ci","instances":[{"attributes":{"id":"/zones/ci"}}]},
{"mode":"managed","type":"azurerm_role_assignment","name":"app","instances":[{"index_key":0,"attributes":{"id":"/ra/0"}},{"index_key":1,"attributes":{"id":"/ra/1"}}]},
{"mode":"data","type":"azurerm_dns_zone","name":"parent","instances":[{"attributes":{"id":"/zones/parent"}}]},
{"mode":"managed","type":"libvirt_domain","name":"cp","instances":[{"attributes":{"id":"u-1"}}]}]}`

func TestHeldPicksTheAddressesTheStateHoldsWithTheirIDs(t *testing.T) {
	all, err := parseState([]byte(pulled))
	if err != nil {
		t.Fatal(err)
	}
	got := held(all, []string{
		"azurerm_role_assignment.app", "aws_route53_record.cluster", "azurerm_dns_zone.ci", "module.cluster.azurerm_dns_zone.ci", "data.azurerm_dns_zone.parent",
	})
	want := []Held{
		{"azurerm_role_assignment.app", []Instance{{"azurerm_role_assignment.app[0]", "/ra/0"}, {"azurerm_role_assignment.app[1]", "/ra/1"}}},
		{"aws_route53_record.cluster", []Instance{{`aws_route53_record.cluster["k8s.ci.example.com A"]`, "Z1_k8s.ci.example.com_A"}}},
		{"module.cluster.azurerm_dns_zone.ci", []Instance{{"module.cluster.azurerm_dns_zone.ci", "/zones/ci"}}},
		{"data.azurerm_dns_zone.parent", []Instance{{"data.azurerm_dns_zone.parent", ""}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestHeldReadsAStateWhoseIDsAreNotAllStrings(t *testing.T) {
	state := `{"version":4,"resources":[
{"mode":"managed","type":"random_integer","name":"n","instances":[{"attributes":{"id":7}}]},
{"mode":"managed","type":"other_thing","name":"o","instances":[{"attributes":{"id":{"a":1}}}]},
{"mode":"managed","type":"azurerm_dns_zone","name":"ci","instances":[{"attributes":{"id":"/zones/ci"}}]},
{"mode":"managed","type":"azurerm_dns_a_record","name":"api","instances":[{"attributes":{"id":12}}]}]}`
	all, err := parseState([]byte(state))
	if err != nil {
		t.Fatal(err)
	}
	got := held(all, []string{"azurerm_dns_zone.ci", "azurerm_dns_a_record.api"})
	want := []Held{
		{"azurerm_dns_zone.ci", []Instance{{"azurerm_dns_zone.ci", "/zones/ci"}}},
		{"azurerm_dns_a_record.api", []Instance{{"azurerm_dns_a_record.api", "12"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestHeldOfAnEmptyState(t *testing.T) {
	if got, err := parseState(nil); err != nil || got != nil {
		t.Errorf("%v, %v", got, err)
	}
}

func TestHeldNeverRepeatsTheState(t *testing.T) {
	_, err := parseState([]byte(`{"secret":"s3cret"`))
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("got %v", err)
	}
}
