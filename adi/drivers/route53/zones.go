// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package route53

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// hostedZone is what the other calls need of a zone.
type hostedZone struct {
	id string
	// sets counts its record sets, as of the read.
	sets int
	// reference is the caller reference it was made with.
	reference string
}

// named gives the public hosted zones of a name. Route 53 lets an account have several.
func (p *provider) named(ctx context.Context, name string) ([]hostedZone, error) {
	var found []hostedZone
	// The list starts at the name, so the zones that have it come first.
	input := &route53.ListHostedZonesByNameInput{DNSName: &name}
	for more := true; more; {
		page, err := p.dns.ListHostedZonesByName(ctx, input)
		if err != nil {
			return nil, failed(err, "looking for the zone %s", name)
		}
		for _, zone := range page.HostedZones {
			if more = plainName(aws.ToString(zone.Name)) == name; !more {
				break
			}
			if zone.Config == nil || !zone.Config.PrivateZone {
				found = append(found, hostedZone{zoneID(zone.Id), int(aws.ToInt64(zone.ResourceRecordSetCount)), aws.ToString(zone.CallerReference)})
			}
		}
		more = more && page.IsTruncated
		input.DNSName, input.HostedZoneId = page.NextDNSName, page.NextHostedZoneId
	}
	return found, nil
}

// find gives the one public hosted zone of a name.
func (p *provider) find(ctx context.Context, name string) (hostedZone, error) {
	found, err := p.named(ctx, name)
	if err != nil {
		return hostedZone{}, err
	}
	switch len(found) {
	case 0:
		return hostedZone{}, sdk.Errorf(sdk.NotFound, "the account has no public hosted zone %s", name)
	case 1:
		return found[0], nil
	}
	ids := make([]string, len(found))
	for i, zone := range found {
		ids[i] = zone.id
	}
	return hostedZone{}, sdk.Errorf(sdk.Conflict, "the account has %d public hosted zones %s: %s. Delete the ones that no delegation names",
		len(ids), name, strings.Join(ids, " and "))
}

func zoneID(id *string) string { return strings.TrimPrefix(aws.ToString(id), "/hostedzone/") }

func (p *provider) Zone(ctx context.Context, name string) (*adiv1.Zone, error) {
	zone, err := p.find(ctx, name)
	if err != nil {
		return nil, err
	}
	read, err := p.dns.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: &zone.id})
	if err != nil {
		return nil, failed(err, "reading the zone %s", name)
	}
	return describe(name, read.DelegationSet), nil
}

func (p *provider) EnsureZone(ctx context.Context, name string) (*adiv1.Zone, bool, error) {
	found, err := p.Zone(ctx, name)
	if !isNotFound(err) {
		return found, false, err
	}
	mine := reference(name, time.Now())
	made, err := p.dns.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{Name: &name, CallerReference: &mine})
	if err != nil && !answered(err, "HostedZoneAlreadyExists") {
		return nil, false, failed(err, "making the zone %s", name)
	}
	if err == nil {
		kept, err := p.keep(ctx, name, hostedZone{id: zoneID(made.HostedZone.Id), reference: mine})
		if err != nil {
			return nil, false, err
		}
		if kept {
			return describe(name, made.DelegationSet), true, nil
		}
	}
	found, err = p.Zone(ctx, name)
	if isNotFound(err) {
		err = sdk.Errorf(sdk.Unavailable, "the zone %s was made within the last minute and is gone or not listed yet", name)
	}
	return found, false, err
}

// yielding is how many seconds another call has to delete its zone when this call's is the one to keep.
const yielding = 5

// keep deletes a zone this call has just made when another of its name is the one to keep, and says whether it is still
// there. Of two calls' zones that is the one with the earlier reference, unless the other stays: its caller has it then.
func (p *provider) keep(ctx context.Context, name string, made hostedZone) (bool, error) {
	for waited := 0; ; waited++ {
		zones, err := p.named(ctx, name)
		if err != nil {
			return false, err
		}
		others := slices.DeleteFunc(zones, func(zone hostedZone) bool { return zone.id == made.id })
		if len(others) == 0 {
			return true, nil
		}
		if waited == yielding || slices.ContainsFunc(others, func(other hostedZone) bool {
			return !isReference(name, other.reference) || other.reference < made.reference
		}) {
			_, err := p.dns.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: &made.id})
			if err = failed(err, "deleting the zone %s, made beside %s, which has the same name %s", made.id, others[0].id, name); isNotFound(err) {
				err = nil
			}
			return false, err
		}
		select {
		case <-ctx.Done():
			return false, failed(ctx.Err(), "waiting for the zone %s of the same name %s to go", others[0].id, name)
		case <-time.After(time.Second):
		}
	}
}

// minute is how a reference says when it was made. References of one name sort by it.
const minute = "200601021504"

// reference is the same for every call that makes a zone within a minute. Route 53 takes a reference once, so only calls
// in different minutes make two zones.
func reference(name string, at time.Time) string {
	return referencePrefix(name) + at.UTC().Format(minute)
}

func referencePrefix(name string) string {
	return fmt.Sprintf("autark8s-dns-route53-%x-", sha256.Sum224([]byte(name)))
}

// isReference says whether the driver made a zone of this name with the reference.
func isReference(name, reference string) bool {
	at, ours := strings.CutPrefix(reference, referencePrefix(name))
	_, err := time.Parse(minute, at)
	return ours && err == nil
}

// DeleteZone empties the zone first: Route 53 deletes no other.
func (p *provider) DeleteZone(ctx context.Context, name string) error {
	zone, err := p.find(ctx, name)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	sets, err := p.list(ctx, name, zone)
	if err != nil {
		return err
	}
	var deletes batch
	for _, set := range sets {
		if set.Type == types.RRTypeSoa || set.Type == types.RRTypeNs && plainName(aws.ToString(set.Name)) == name {
			continue
		}
		if !deletes.fits(set) {
			if err := p.empty(ctx, name, zone, deletes); err != nil {
				return err
			}
			deletes = batch{}
		}
		deletes.add(types.ChangeActionDelete, set)
	}
	if err := p.empty(ctx, name, zone, deletes); err != nil {
		return err
	}
	_, err = p.dns.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: &zone.id})
	if err = failed(err, "deleting the zone %s", name); isNotFound(err) {
		return nil
	}
	return err
}

func (p *provider) empty(ctx context.Context, name string, zone hostedZone, deletes batch) error {
	err := p.send(ctx, zone, deletes)
	if answered(err, "InvalidChangeBatch") {
		changed := sdk.AsError(failed(err, "emptying the zone %s", name))
		changed.Code = sdk.Conflict
		return changed
	}
	return failed(err, "emptying the zone %s", name)
}

func describe(name string, delegation *types.DelegationSet) *adiv1.Zone {
	described := &adiv1.Zone{Name: name}
	if delegation != nil {
		described.NameServers = delegation.NameServers
	}
	return described
}
