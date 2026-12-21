// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

// removed are the components v0.1 offered that a cluster no longer adds: its DNS is stated in autark8s.yaml.
var removed = []string{
	"infra:external-dns:route53",
	"infra:external-dns:azure-dns",
	"infra:cert-manager:route53",
	"infra:cert-manager:azure-dns",
}

// Removed says whether the component left the catalogue.
func Removed(name string) bool {
	for _, r := range removed {
		if r == name {
			return true
		}
	}
	return false
}
