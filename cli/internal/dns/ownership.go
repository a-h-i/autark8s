// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"slices"
	"strings"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/entail"
)

// The v0.1 ownership names external-dns wrote with no prefix: <type>-<first label>.<rest>, and the value's parts.
var ownerTypes = []string{"a", "aaaa", "cname", "ns", "mx", "ptr", "srv", "naptr", "txt", "dname", "tlsa"}

const (
	ownerHeritage = "heritage=external-dns"
	ownerKey      = "external-dns/owner="
)

// Twin is a v0.2 ownership record sync writes for a record v0.1's external-dns owns.
type Twin struct {
	// Set is the twin to write.
	Set *adiv1.RecordSet
	// Name and Kind are the record the twin owns.
	Name, Kind string
}

// Twins returns the v0.2 ownership records sync must still write for the v0.1 records listed holds, each owned by
// cluster at provider. It leaves v0.1's records as they are.
func Twins(listed []*adiv1.RecordSet, cluster, provider string) []Twin {
	owner := entail.Owner(cluster, provider)
	var twins []Twin
	for _, set := range listed {
		if set.Type != "TXT" {
			continue
		}
		kind, name, ok := ownedName(set.Name)
		if !ok {
			continue
		}
		value, have, ok := ownerValue(set.Values)
		if !ok || have != cluster {
			continue
		}
		if twin := find(listed, twinName(name, kind), "TXT"); twin != nil {
			if _, held, ok := ownerValue(twin.Values); ok && held == owner {
				continue
			}
		}
		twins = append(twins, Twin{
			Set:  &adiv1.RecordSet{Name: twinName(name, kind), Type: "TXT", Ttl: ttl, Values: []string{withOwner(value, owner)}},
			Name: name, Kind: strings.ToUpper(kind),
		})
	}
	return twins
}

// ownedName parses a v0.1 ownership name: <type>-<first label>.<rest>, the type lowercase.
func ownedName(name string) (kind, record string, ok bool) {
	label, rest, cut := strings.Cut(name, ".")
	if !cut {
		return "", "", false
	}
	kind, first, dash := strings.Cut(label, "-")
	if !dash || !slices.Contains(ownerTypes, kind) {
		return "", "", false
	}
	return kind, first + "." + rest, true
}

// twinName is the v0.2 ownership name of a record.
func twinName(name, kind string) string {
	label, rest, _ := strings.Cut(name, ".")
	if label == "*" {
		label = entail.OwnerWildcard
	}
	return "_" + kind + "-owner." + label + "." + rest
}

// ownerValue is a TXT set's ownership label and its owner, when it is external-dns's.
func ownerValue(values []string) (value, owner string, ok bool) {
	for _, v := range values {
		if !strings.HasPrefix(v, ownerHeritage) {
			continue
		}
		for _, part := range strings.Split(v, ",") {
			if o, found := strings.CutPrefix(part, ownerKey); found {
				return v, o, true
			}
		}
	}
	return "", "", false
}

// withOwner is a v0.1 ownership label with its owner replaced.
func withOwner(value, owner string) string {
	parts := strings.Split(value, ",")
	for i, part := range parts {
		if strings.HasPrefix(part, ownerKey) {
			parts[i] = ownerKey + owner
		}
	}
	return strings.Join(parts, ",")
}
