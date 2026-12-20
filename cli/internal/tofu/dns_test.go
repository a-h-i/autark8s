// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"slices"
	"testing"
)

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
			"deletes a role assignment scoped to a zone, in the provider's casing",
			Change{Address: "azurerm_role_assignment.dns", Type: "azurerm_role_assignment", Actions: []string{"delete"},
				Before: map[string]any{"scope": "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Network/dnsZones/CI.example.com"}},
			[]DeletedDNS{{Address: "azurerm_role_assignment.dns", Zone: "CI.example.com"}},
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

func TestChangesBeyond(t *testing.T) {
	shown := Plan{Changes: []Change{{Address: "libvirt_volume.a", Actions: []string{"create"}}}}
	again := Plan{Changes: []Change{
		{Address: "libvirt_volume.a", Actions: []string{"create"}},
		{Address: "libvirt_domain.b", Actions: []string{"no-op"}},
		{Address: "libvirt_domain.c", Actions: []string{"delete", "create"}},
		{Address: "libvirt_volume.d", Actions: []string{"update"}},
	}}
	if got, want := again.ChangesBeyond(shown), []string{"libvirt_domain.c (delete,create)", "libvirt_volume.d (update)"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := shown.ChangesBeyond(again); got != nil {
		t.Errorf("a plan with fewer changes: got %v", got)
	}
}
