// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sdk

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// DefaultTTL is the TTL of a set whose change names none.
const DefaultTTL = 300

// MaxChanges is the most changes a batch takes.
const MaxChanges = 100

// Step is what a change takes at the provider. The zero Step is nothing: what exists is already right.
type Step struct {
	Put    *adiv1.RecordSet
	Delete bool
}

// Decide works out what change takes, given the set that exists under its name and type, or nil when there is none.
// It fails with Conflict when what exists is not what the change expects.
func Decide(current *adiv1.RecordSet, change *adiv1.Change) (Step, error) {
	if current != nil {
		current = listedSet(current)
	}
	switch c := change.GetChange().(type) {
	case *adiv1.Change_Create:
		switch {
		case current == nil:
			return Step{Put: c.Create}, nil
		case proto.Equal(current, c.Create):
			return Step{}, nil
		}
		return Step{}, conflict(current, c.Create, "it should not exist")
	case *adiv1.Change_Update_:
		from, to := c.Update.GetFrom(), c.Update.GetTo()
		switch {
		case current == nil:
			return Step{}, conflict(current, from, "it should hold %q", from.GetValues())
		case proto.Equal(current, to):
			return Step{}, nil
		case sameValues(current, from):
			return Step{Put: to}, nil
		}
		return Step{}, conflict(current, from, "it should hold %q", from.GetValues())
	case *adiv1.Change_Delete:
		switch {
		case current == nil:
			return Step{}, nil
		case sameValues(current, c.Delete):
			return Step{Delete: true}, nil
		}
		return Step{}, conflict(current, c.Delete, "it should hold %q", c.Delete.GetValues())
	}
	return Step{}, Errorf(InvalidArgument, "a change is a create, an update or a delete")
}

// Target is the set a change is about: its name and type are those of the change.
func Target(change *adiv1.Change) *adiv1.RecordSet {
	switch c := change.GetChange().(type) {
	case *adiv1.Change_Create:
		return c.Create
	case *adiv1.Change_Update_:
		return c.Update.GetFrom()
	case *adiv1.Change_Delete:
		return c.Delete
	}
	return nil
}

func sameValues(a, b *adiv1.RecordSet) bool { return slices.Equal(a.GetValues(), b.GetValues()) }

func conflict(current, wanted *adiv1.RecordSet, format string, args ...any) error {
	found := "does not exist"
	switch {
	case current != nil && len(current.GetValues()) == 0:
		found = "holds something ADI can't express, such as an alias"
	case current != nil:
		found = fmt.Sprintf("holds %q with TTL %d", current.GetValues(), current.GetTtl())
	}
	return Errorf(Conflict, "%s %s %s; %s", wanted.GetType(), wanted.GetName(), found, fmt.Sprintf(format, args...))
}

// canonicalChanges checks a batch and gives it in the schema's form, the deletes first.
func canonicalChanges(zone string, changes []*adiv1.Change) ([]*adiv1.Change, error) {
	if len(changes) > MaxChanges {
		return nil, Errorf(InvalidArgument, "the batch has %d changes, and may have %d", len(changes), MaxChanges)
	}
	type key struct{ name, kind string }
	seen := map[key]bool{}
	canonical := make([]*adiv1.Change, 0, len(changes))
	for _, change := range changes {
		c, err := canonicalChange(zone, change)
		if err != nil {
			return nil, err
		}
		target := Target(c)
		k := key{target.GetName(), target.GetType()}
		if seen[k] {
			return nil, Errorf(InvalidArgument, "%s %s is in the batch more than once", k.kind, k.name)
		}
		seen[k] = true
		canonical = append(canonical, c)
	}
	phase := func(change *adiv1.Change) int {
		if change.GetDelete() != nil {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(canonical, func(a, b *adiv1.Change) int { return phase(a) - phase(b) })
	return canonical, nil
}

func canonicalChange(zone string, change *adiv1.Change) (*adiv1.Change, error) {
	switch c := change.GetChange().(type) {
	case *adiv1.Change_Create:
		set, err := canonicalSet(zone, c.Create)
		return &adiv1.Change{Change: &adiv1.Change_Create{Create: set}}, err
	case *adiv1.Change_Delete:
		set, err := canonicalSet(zone, c.Delete)
		return &adiv1.Change{Change: &adiv1.Change_Delete{Delete: set}}, err
	case *adiv1.Change_Update_:
		from, err := canonicalSet(zone, c.Update.GetFrom())
		if err != nil {
			return nil, err
		}
		to, err := canonicalSet(zone, c.Update.GetTo())
		if err != nil {
			return nil, err
		}
		if from.GetName() != to.GetName() || from.GetType() != to.GetType() {
			return nil, Errorf(InvalidArgument, "an update of %s %s can't make it %s %s", from.GetType(), from.GetName(), to.GetType(), to.GetName())
		}
		return &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: from, To: to}}}, nil
	}
	return nil, Errorf(InvalidArgument, "a change is a create, an update or a delete")
}

// canonicalSet checks a set a change names and gives it in the schema's form, its values sorted.
func canonicalSet(zone string, set *adiv1.RecordSet) (*adiv1.RecordSet, error) {
	name, err := canonicalName(set.GetName())
	if err != nil {
		return nil, err
	}
	if name != zone && !strings.HasSuffix(name, "."+zone) {
		return nil, Errorf(InvalidArgument, "%s is not in the zone %s", name, zone)
	}
	kind := strings.ToUpper(set.GetType())
	if kind == "" {
		return nil, Errorf(InvalidArgument, "%s has no record type", name)
	}
	if isProviders(zone, name, kind) {
		return nil, Errorf(InvalidArgument, "%s %s belongs to the provider", kind, name)
	}
	if len(set.GetValues()) == 0 {
		return nil, Errorf(InvalidArgument, "%s %s has no values", kind, name)
	}
	values := make([]string, 0, len(set.GetValues()))
	for _, value := range set.GetValues() {
		v, err := CanonicalValue(kind, value)
		if err != nil {
			return nil, Errorf(InvalidArgument, "%s %s: %q %v", kind, name, value, err)
		}
		values = append(values, v)
	}
	slices.Sort(values)
	values = slices.Compact(values)
	if kind == "CNAME" && len(values) > 1 {
		return nil, Errorf(InvalidArgument, "CNAME %s has more than one value", name)
	}
	ttl := set.GetTtl()
	if ttl == 0 {
		ttl = DefaultTTL
	}
	return &adiv1.RecordSet{Name: name, Type: kind, Ttl: ttl, Values: values}, nil
}

// isProviders tells a zone's own SOA and NS sets, which the protocol leaves to the provider.
func isProviders(zone, name, kind string) bool {
	return kind == "SOA" || (kind == "NS" && name == zone)
}

// listedSets gives a zone's sets in the schema's form, sorted, without the provider's own.
func listedSets(zone string, sets []*adiv1.RecordSet) []*adiv1.RecordSet {
	listed := make([]*adiv1.RecordSet, 0, len(sets))
	for _, set := range sets {
		if set = listedSet(set); !isProviders(zone, set.GetName(), set.GetType()) {
			listed = append(listed, set)
		}
	}
	slices.SortFunc(listed, func(a, b *adiv1.RecordSet) int {
		if c := strings.Compare(a.GetName(), b.GetName()); c != 0 {
			return c
		}
		return strings.Compare(a.GetType(), b.GetType())
	})
	return listed
}

// listedSet gives a set from the provider in the schema's form. A value it can't read stays as the provider wrote it.
func listedSet(set *adiv1.RecordSet) *adiv1.RecordSet {
	kind := strings.ToUpper(set.GetType())
	values := make([]string, 0, len(set.GetValues()))
	for _, value := range set.GetValues() {
		if v, err := CanonicalValue(kind, value); err == nil {
			value = v
		}
		values = append(values, value)
	}
	slices.Sort(values)
	return &adiv1.RecordSet{Name: lowerName(set.GetName()), Type: kind, Ttl: set.GetTtl(), Values: slices.Compact(values)}
}

func lowerName(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

// canonicalName checks a fully qualified name, whose first label alone may be a star, and gives it in lower case with no
// trailing dot.
func canonicalName(name string) (string, error) {
	canonical := lowerName(name)
	if canonical == "" || len(canonical) > 253 {
		return "", Errorf(InvalidArgument, "%q is not a DNS name", name)
	}
	for label := range strings.SplitSeq(strings.TrimPrefix(canonical, "*."), ".") {
		outside := func(r rune) bool { return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789-_/", r) }
		if label == "" || len(label) > 63 || strings.ContainsFunc(label, outside) {
			return "", Errorf(InvalidArgument, "%q is not a DNS name", name)
		}
	}
	return canonical, nil
}

// CanonicalValue checks a value of an uppercase record type and returns its ADI spelling.
func CanonicalValue(kind, value string) (string, error) {
	fields := strings.Fields(value)
	switch kind {
	case "A", "AAAA":
		address, err := netip.ParseAddr(value)
		if err != nil || address.Is4() != (kind == "A") || address.Zone() != "" {
			return "", fmt.Errorf("is not an address of this type")
		}
		return address.String(), nil
	case "CNAME", "NS", "PTR":
		return canonicalHost(value)
	case "MX":
		return numbersThenHost(fields, 1, "a preference and a host")
	case "SRV":
		return numbersThenHost(fields, 3, "a priority, a weight, a port and a host")
	case "CAA":
		return canonicalCAA(value)
	case "TXT":
		return value, nil
	}
	return strings.Join(fields, " "), nil
}

func canonicalHost(host string) (string, error) {
	if host == "." {
		return host, nil
	}
	name, err := canonicalName(host)
	if err != nil {
		return "", fmt.Errorf("does not name a host")
	}
	return name, nil
}

func numbersThenHost(fields []string, numbers int, want string) (string, error) {
	if len(fields) != numbers+1 {
		return "", fmt.Errorf("is not %s", want)
	}
	canonical := make([]string, 0, len(fields))
	for _, field := range fields[:numbers] {
		n, err := strconv.ParseUint(field, 10, 16)
		if err != nil {
			return "", fmt.Errorf("is not %s", want)
		}
		canonical = append(canonical, strconv.FormatUint(n, 10))
	}
	host, err := canonicalHost(fields[numbers])
	return strings.Join(append(canonical, host), " "), err
}

func canonicalCAA(value string) (string, error) {
	invalid := fmt.Errorf(`is not a flag, a tag and a quoted value, such as 0 issue "ca.example.com"`)
	parts := strings.SplitN(strings.TrimSpace(value), " ", 3)
	if len(parts) != 3 {
		return "", invalid
	}
	flags, err := strconv.ParseUint(parts[0], 10, 8)
	content := strings.TrimSpace(parts[2])
	if unquoted, quoted := strings.CutPrefix(content, `"`); quoted {
		content = strings.TrimSuffix(unquoted, `"`)
	}
	if err != nil || parts[1] == "" || strings.ContainsAny(content, `"\`) {
		return "", invalid
	}
	return fmt.Sprintf(`%d %s "%s"`, flags, strings.ToLower(parts[1]), content), nil
}
