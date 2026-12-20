// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import "strings"

// The names of external-dns's ownership records, held once so a CLI and a platform on different releases can't
// disagree. The instancePatches render them, and sync reads them to carry v0.1's records over.
const (
	// OwnerPrefix is the txtPrefix each external-dns instance renders; %{record_type} is a record's type.
	OwnerPrefix = "_%{record_type}-owner."
	// OwnerWildcard is the word external-dns writes for a record name's leading *.
	OwnerWildcard = "_wildcard"
)

// Owner is the owner a cluster's records at a provider are written with.
func Owner(cluster, provider string) string { return cluster + "-" + provider }

// OwnerName is the name of the ownership record external-dns writes, with OwnerPrefix, for a record of kind, in lower
// case, at name.
func OwnerName(name, kind string) string {
	if rest, ok := strings.CutPrefix(name, "*."); ok {
		name = OwnerWildcard + "." + rest
	}
	return strings.Replace(OwnerPrefix, "%{record_type}", kind, 1) + name
}
