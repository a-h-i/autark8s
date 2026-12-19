// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"slices"
	"testing"
)

func TestForgets(t *testing.T) {
	plan := Plan{Changes: []Change{
		{Address: "azurerm_dns_zone.cluster", Type: "azurerm_dns_zone", Actions: []string{"forget"}},
		{Address: `azurerm_dns_a_record.cluster["api"]`, Type: "azurerm_dns_a_record", Actions: []string{"forget"}},
		{Address: "azurerm_dns_a_record.kept", Type: "azurerm_dns_a_record", Actions: []string{"update"}},
	}}
	got := plan.Forgets()
	if want := []string{"azurerm_dns_zone.cluster", `azurerm_dns_a_record.cluster["api"]`}; !slices.Equal(got, want) {
		t.Errorf("forgets %v, want %v", got, want)
	}
}

func TestDeletedDNS(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change Change
		want   []DeletedDNS
	}{
		{
			"deletes a DNS zone",
			Change{Address: "azurerm_dns_zone.cluster", Type: "azurerm_dns_zone", Actions: []string{"delete"}},
			[]DeletedDNS{{Address: "azurerm_dns_zone.cluster"}},
		},
		{
			"forgets a DNS zone",
			Change{Address: "azurerm_dns_zone.cluster", Type: "azurerm_dns_zone", Actions: []string{"forget"}},
			nil,
		},
		{
			"deletes a Route 53 record",
			Change{Address: "aws_route53_record.api", Type: "aws_route53_record", Actions: []string{"delete"}},
			[]DeletedDNS{{Address: "aws_route53_record.api"}},
		},
		{
			"deletes a Google zone",
			Change{Address: "google_dns_managed_zone.z", Type: "google_dns_managed_zone", Actions: []string{"delete"}},
			[]DeletedDNS{{Address: "google_dns_managed_zone.z"}},
		},
		{
			"deletes a role assignment scoped to a zone",
			Change{Address: "azurerm_role_assignment.dns", Type: "azurerm_role_assignment", Actions: []string{"delete"},
				Before: map[string]any{"scope": "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Network/dnszones/ci.example.com"}},
			[]DeletedDNS{{Address: "azurerm_role_assignment.dns", Zone: "ci.example.com"}},
		},
		{
			"deletes a role assignment scoped to a resource group",
			Change{Address: "azurerm_role_assignment.dns", Type: "azurerm_role_assignment", Actions: []string{"delete"},
				Before: map[string]any{"scope": "/subscriptions/s/resourceGroups/rg"}},
			nil,
		},
		{
			"a DNS type that only updates",
			Change{Address: "azurerm_dns_zone.cluster", Type: "azurerm_dns_zone", Actions: []string{"update"}},
			nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Plan{Changes: []Change{tc.change}}.DeletedDNS()
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
