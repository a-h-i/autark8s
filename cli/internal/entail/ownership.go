// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

// The names of the ownership records each external-dns instance writes, which the instancePatches render.
const (
	// OwnerPrefix is the txtPrefix each external-dns instance renders; %{record_type} is a record's type.
	OwnerPrefix = "_%{record_type}-owner."
	// OwnerWildcard is the word external-dns writes for a record name's leading *.
	OwnerWildcard = "_wildcard"
)

// Owner is the owner a cluster's records at a provider are written with.
func Owner(cluster, provider string) string { return cluster + "-" + provider }
