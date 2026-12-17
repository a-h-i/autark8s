// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strings"

	"google.golang.org/api/dns/v1"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// findZone gives the project's public zone with a DNS name.
func (p *provider) findZone(ctx context.Context, name string) (*dns.ManagedZone, error) {
	var found []*dns.ManagedZone
	err := p.dns.ManagedZones.List(p.ProjectID).DnsName(name+".").Pages(ctx, func(page *dns.ManagedZonesListResponse) error {
		for _, zone := range page.ManagedZones {
			if isPublic(zone) && zone.DnsName == name+"." {
				found = append(found, zone)
			}
		}
		return nil
	})
	err = failed(err, "looking for the zone %s", name)
	switch {
	case is(err, sdk.PermissionDenied):
		return p.madeZone(ctx, name, sdk.AsError(err))
	case is(err, sdk.NotFound):
		return nil, sdk.Errorf(sdk.InvalidArgument, "the setting project_id: there is no project %s", p.ProjectID)
	case err != nil:
		return nil, err
	case len(found) == 0:
		return nil, sdk.Errorf(sdk.NotFound, "the project %s has no public zone %s", p.ProjectID, name)
	case len(found) > 1:
		return nil, sdk.Errorf(sdk.Conflict, "the project %s has more than one public zone %s: %s and %s; delete the one that is not used",
			p.ProjectID, name, found[0].Name, found[1].Name)
	}
	return found[0], nil
}

// madeZone gives a zone that the driver itself made, to an account that can't list the project's zones.
func (p *provider) madeZone(ctx context.Context, name string, denied *sdk.Error) (*dns.ManagedZone, error) {
	zone, err := p.dns.ManagedZones.Get(p.ProjectID, resourceName(name)).Context(ctx).Do()
	switch {
	case err == nil && isPublic(zone) && zone.DnsName == name+".":
		return zone, nil
	case err == nil || hasStatus(err, http.StatusForbidden, http.StatusNotFound) && !isRateLimit(err):
		return nil, sdk.Errorf(sdk.PermissionDenied, "%s. An account with rights on one zone alone finds it only when this driver made it; for another zone, give the account roles/dns.reader on the project", denied.Message)
	}
	return nil, failed(err, "reading the zone %s", name)
}

func isPublic(zone *dns.ManagedZone) bool {
	return zone.Visibility == "" || zone.Visibility == "public"
}

// maxResourceName is the longest name Cloud DNS gives a zone's resource.
const maxResourceName = 63

var notInResourceName = regexp.MustCompile(`[^a-z0-9]+`)

// resourceName is the name of the zone that the driver makes for a DNS name: always the same, so two calls at once can't
// make two.
func resourceName(name string) string {
	const prefix = "autark8s-"
	hash := fmt.Sprintf("-%x", sha256.Sum256([]byte(name)))[:9]
	readable := strings.Trim(notInResourceName.ReplaceAllString(name, "-"), "-")
	readable = readable[:min(len(readable), maxResourceName-len(prefix)-len(hash))]
	return prefix + strings.TrimSuffix(readable, "-") + hash
}

func (p *provider) Zone(ctx context.Context, name string) (*adiv1.Zone, error) {
	zone, err := p.findZone(ctx, name)
	if err != nil {
		return nil, err
	}
	return describe(name, zone), nil
}

func (p *provider) EnsureZone(ctx context.Context, name string) (*adiv1.Zone, bool, error) {
	found, err := p.Zone(ctx, name)
	if !is(err, sdk.NotFound) {
		return found, false, err
	}
	made, err := p.dns.ManagedZones.Create(p.ProjectID, &dns.ManagedZone{
		Name: resourceName(name), DnsName: name + ".", Description: "Made by autark8s-dns-google", Visibility: "public",
	}).Context(ctx).Do()
	if hasStatus(err, http.StatusConflict) {
		taken := failed(err, "making the zone %s", name)
		if found, err = p.Zone(ctx, name); is(err, sdk.NotFound) {
			err = taken
		}
		return found, false, err
	}
	if err != nil {
		return nil, false, failed(err, "making the zone %s", name)
	}
	return describe(name, made), true, nil
}

// DeleteZone empties the zone only after Cloud DNS refused to delete it for what it holds, so an account without the
// right to delete it loses no record.
func (p *provider) DeleteZone(ctx context.Context, name string) error {
	zone, err := p.findZone(ctx, name)
	var refused *dns.Change
	for err == nil {
		err = p.dns.ManagedZones.Delete(p.ProjectID, zone.Name).Context(ctx).Do()
		if !hasReason(err, "containerNotEmpty") {
			err = failed(err, "deleting the zone %s", name)
			break
		}
		refused, err = p.empty(ctx, name, zone, refused)
	}
	if is(err, sdk.NotFound) {
		return nil
	}
	return err
}

const (
	// maxDeletions and maxData are what one change may hold.
	maxDeletions = 1000
	maxData      = 100_000
)

var errFull = errors.New("the change is full")

// empty deletes what a change can hold of a zone's sets, but for its own SOA and NS sets. It gives the change back when
// the zone no longer was as it was read, and fails when that is the change which was refused before.
func (p *provider) empty(ctx context.Context, name string, zone *dns.ManagedZone, refused *dns.Change) (*dns.Change, error) {
	change, size := &dns.Change{}, 0
	err := p.dns.ResourceRecordSets.List(p.ProjectID, zone.Name).Pages(ctx, func(page *dns.ResourceRecordSetsListResponse) error {
		for _, set := range page.Rrsets {
			if set.Name == zone.DnsName && (set.Type == "SOA" || set.Type == "NS") {
				continue
			}
			set = deletion(set)
			text, err := json.Marshal(set)
			if err != nil {
				return err
			}
			size += len(text)
			if len(change.Deletions) == maxDeletions || (size > maxData && len(change.Deletions) > 0) {
				return errFull
			}
			change.Deletions = append(change.Deletions, set)
		}
		return nil
	})
	if err != nil && !errors.Is(err, errFull) {
		return nil, failed(err, "listing the records of %s", name)
	}
	if len(change.Deletions) == 0 {
		return nil, sdk.Errorf(sdk.Unavailable, "deleting the zone %s: Cloud DNS says it holds records, and lists none; try again", name)
	}
	_, err = p.dns.Changes.Create(p.ProjectID, zone.Name, change).Context(ctx).Do()
	if changedMeanwhile(err) {
		if reflect.DeepEqual(change, refused) {
			return nil, refusedTwice(err, "emptying the zone %s", name)
		}
		return change, nil
	}
	return nil, failed(err, "emptying the zone %s", name)
}

func describe(name string, zone *dns.ManagedZone) *adiv1.Zone {
	return &adiv1.Zone{Name: name, NameServers: zone.NameServers}
}
