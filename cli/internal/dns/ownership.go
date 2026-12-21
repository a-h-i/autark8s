// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"slices"
	"strings"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// handOverStep is the runbook's step that hands a cluster's v0.1 external-dns records to the bridge's external-dns.
const handOverStep = "Hand the cluster's external-dns records to the bridge's external-dns"

const (
	ownerHeritage = "heritage=external-dns"
	ownerKey      = "external-dns/owner="
)

// heldOwnership returns, sorted, the names of the TXT sets listed holds with external-dns's ownership label owned by
// owner.
func heldOwnership(listed []*adiv1.RecordSet, owner string) []string {
	var names []string
	for _, set := range listed {
		if set.Type == "TXT" && slices.ContainsFunc(set.Values, func(v string) bool { o, ok := ownerLabel(v); return ok && o == owner }) {
			names = append(names, set.Name)
		}
	}
	slices.Sort(names)
	return names
}

// ownerLabel is the owner a TXT value names, read through quotes, when it is external-dns's ownership label.
func ownerLabel(v string) (owner string, ok bool) {
	v = strings.Trim(v, `"`)
	if rest, found := strings.CutPrefix(v, ownerHeritage); !found || (rest != "" && rest[0] != ',') {
		return "", false
	}
	for _, part := range strings.Split(v, ",") {
		if o, found := strings.CutPrefix(part, ownerKey); found {
			return o, true
		}
	}
	return "", false
}
