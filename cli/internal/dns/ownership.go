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

// The record types v0.1's external-dns managed, which name its ownership records: <type>-<first label>.<rest>.
var ownerTypes = []string{"a", "aaaa", "cname"}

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

// Twins returns the v0.2 ownership record for each v0.1 record listed holds, with its owned record, owned by cluster at
// provider. Whether one is already written is the caller's to check, in the zone it writes to.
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
		if !ok || have != cluster || find(listed, name, strings.ToUpper(kind)) == nil {
			continue
		}
		twins = append(twins, Twin{
			Set:  &adiv1.RecordSet{Name: entail.OwnerName(name, kind), Type: "TXT", Ttl: ttl, Values: []string{withOwner(value, owner)}},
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
	if !dash || first == "" || !slices.Contains(ownerTypes, kind) {
		return "", "", false
	}
	return kind, first + "." + rest, true
}

// ownerValue is a TXT set's ownership label, unquoted, and its owner, when it is external-dns's.
func ownerValue(values []string) (value, owner string, ok bool) {
	for _, v := range values {
		if v, owner, ok := ownerLabel(v); ok {
			return v, owner, true
		}
	}
	return "", "", false
}

// ownerLabel is a TXT value, unquoted, and its owner, when it is external-dns's ownership label.
func ownerLabel(v string) (value, owner string, ok bool) {
	v = strings.Trim(v, `"`)
	if rest, found := strings.CutPrefix(v, ownerHeritage); !found || (rest != "" && rest[0] != ',') {
		return "", "", false
	}
	for _, part := range strings.Split(v, ",") {
		if o, found := strings.CutPrefix(part, ownerKey); found {
			return v, o, true
		}
	}
	return "", "", false
}

// unreadOwnership returns, sorted, the names of the TXT sets listed holds with external-dns's ownership label owned by
// cluster that sync can't read without doubt: under a name neither v0.1's default form nor the bridge's, such as an
// external-dns with its own prefix made, or one of v0.1's form whose record is gone but which another reading ties to
// a listed record.
func unreadOwnership(listed []*adiv1.RecordSet, cluster string) []string {
	var names []string
	for _, set := range listed {
		if set.Type != "TXT" {
			continue
		}
		if _, owner, ok := ownerValue(set.Values); !ok || owner != cluster {
			continue
		}
		label, _, _ := strings.Cut(set.Name, ".")
		if strings.HasPrefix(label, "_") && strings.HasSuffix(label, "-owner") {
			continue
		}
		if kind, name, ok := ownedName(set.Name); ok && (find(listed, name, strings.ToUpper(kind)) != nil || !doubtful(listed, set.Name)) {
			continue
		}
		names = append(names, set.Name)
	}
	slices.Sort(names)
	return names
}

// doubtful says whether sync leaves the v0.1 ownership record name: it holds a star, which no driver deletes, or listed
// holds a record another external-dns name form could have named it by: a wildcard of its type under its rest, or a
// record under its rest whose first label begins or ends the label it owns.
func doubtful(listed []*adiv1.RecordSet, name string) bool {
	if strings.Contains(name, "*") {
		return true
	}
	kind, record, _ := ownedName(name)
	first, rest, _ := strings.Cut(record, ".")
	if find(listed, "*."+rest, strings.ToUpper(kind)) != nil {
		return true
	}
	return slices.ContainsFunc(listed, func(set *adiv1.RecordSet) bool {
		label, under, _ := strings.Cut(set.Name, ".")
		return under == rest && label != "" && label != first && (strings.HasPrefix(first, label) || strings.HasSuffix(first, label))
	})
}

// stale is a v0.1 ownership record of the cluster's whose record is gone.
type stale struct {
	set        *adiv1.RecordSet
	name, kind string
}

// staleOwnership returns each v0.1 ownership record listed holds whose every value is external-dns's label owned by
// cluster, whose record is not listed, and whose name no other reading ties to a listed record.
func staleOwnership(listed []*adiv1.RecordSet, cluster string) []stale {
	var found []stale
	for _, set := range listed {
		if set.Type != "TXT" || len(set.Values) == 0 {
			continue
		}
		kind, name, ok := ownedName(set.Name)
		if !ok || find(listed, name, strings.ToUpper(kind)) != nil || doubtful(listed, set.Name) {
			continue
		}
		if slices.ContainsFunc(set.Values, func(v string) bool { _, owner, ok := ownerLabel(v); return !ok || owner != cluster }) {
			continue
		}
		found = append(found, stale{set, name, strings.ToUpper(kind)})
	}
	return found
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
