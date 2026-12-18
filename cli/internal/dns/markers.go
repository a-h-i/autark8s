// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"fmt"
	"strings"
)

// A marker is a TXT set beside a record autark8s writes, in the same zone: `_autark8s-<type>-<first label>.<rest>`. A zone
// autark8s made holds `_autark8s-zone.<zone>`. A marker's value is heritage, a comma and its owner.
const (
	markerPrefix = "_autark8s-"
	heritage     = "heritage=autark8s"
	// projectOwner owns what the project's zones need, such as an app zone's delegation, which no cluster deletes.
	projectOwner = "project"
)

// clusterOwner is the owner of what one cluster writes.
func clusterOwner(cluster string) string { return "cluster=" + cluster }

// maxLabel is the longest first label a marked name can have: a label is 63 bytes, and the marker adds its prefix and type.
const maxLabel = 63 - len(markerPrefix) - len("aaaa-")

// markerName is the name of the marker of the set name and kind.
func markerName(name, kind string) (string, error) {
	first, rest, _ := strings.Cut(name, ".")
	if len(first) > maxLabel {
		return "", fmt.Errorf("%s: autark8s marks a name whose first label is at most %d characters", name, maxLabel)
	}
	return markerPrefix + strings.ToLower(kind) + "-" + first + "." + rest, nil
}

// zoneMarkerName is the name of the marker of a zone autark8s made.
func zoneMarkerName(zone string) string { return markerPrefix + "zone." + zone }

// markedSet is the name and type a marker's name marks; ok is false for a name that is no record's marker.
func markedSet(marker string) (name, kind string, ok bool) {
	label, rest, found := strings.Cut(marker, ".")
	label, isMarker := strings.CutPrefix(label, markerPrefix)
	if !found || !isMarker {
		return "", "", false
	}
	kind, first, ok := strings.Cut(label, "-")
	if !ok || kind == "" || first == "" {
		return "", "", false
	}
	return first + "." + rest, strings.ToUpper(kind), true
}

// markerValue is the marker's value for an owner.
func markerValue(owner string) string { return heritage + "," + owner }

// markerOwner is the owner a marker's values name, or "" when none is autark8s's.
func markerOwner(values []string) string {
	for _, v := range values {
		if owner, ok := strings.CutPrefix(v, heritage+","); ok {
			return owner
		}
	}
	return ""
}

// ownerName is an owner in words.
func ownerName(owner string) string {
	if cluster, ok := strings.CutPrefix(owner, "cluster="); ok {
		return "the cluster " + cluster
	}
	switch owner {
	case "":
		return "someone else"
	case projectOwner:
		return "the project"
	}
	return owner
}
