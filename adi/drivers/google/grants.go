// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/api/dns/v1"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	adminRole = "roles/dns.admin"
	// grantMark is the title of the condition on the driver's bindings.
	grantMark = "autark8s-dns-google: writer grant"
	// conditions is the version of a policy whose bindings can have conditions.
	conditions = 3
)

// writerBindings let a writer read the zone and write its records, and neither delete the zone nor change its policy.
var writerBindings = []writerBinding{
	{adminRole, "resource.type == 'dns.googleapis.com/ResourceRecordSet' || resource.type == 'dns.googleapis.com/Change'"},
	{"roles/dns.reader", "resource.type != 'dns.googleapis.com/ResourceRecordSet'"},
}

type writerBinding struct{ role, condition string }

var serviceAccount = regexp.MustCompile(`^[a-z0-9.-]+@[a-z0-9.-]+\.gserviceaccount\.com$`)

const memberPrefix = "serviceAccount:"

// is tells the driver's own binding: a title alone is also on one that someone edited to give more.
func (w writerBinding) is(binding *dns.GoogleIamV1Binding) bool {
	return binding.Role == w.role && binding.Condition != nil && binding.Condition.Title == grantMark && binding.Condition.Expression == w.condition
}

// in gives the driver's own binding in a policy, or nil.
func (w writerBinding) in(policy *dns.GoogleIamV1Policy) *dns.GoogleIamV1Binding {
	if at := slices.IndexFunc(policy.Bindings, w.is); at >= 0 {
		return policy.Bindings[at]
	}
	return nil
}

func isOurs(binding *dns.GoogleIamV1Binding) bool {
	return slices.ContainsFunc(writerBindings, func(w writerBinding) bool { return w.is(binding) })
}

func (p *provider) policy(ctx context.Context, name, resource string) (*dns.GoogleIamV1Policy, error) {
	policy, err := p.dns.ManagedZones.GetIamPolicy(resource, &dns.GoogleIamV1GetIamPolicyRequest{
		Options: &dns.GoogleIamV1GetPolicyOptions{RequestedPolicyVersion: conditions},
	}).Context(ctx).Do()
	return policy, failed(err, "reading who may write the zone %s", name)
}

// changePolicy makes a change to a zone's policy on the condition that the policy is still as it was read, and reads it
// again where it is not. The change says whether it did anything.
func (p *provider) changePolicy(ctx context.Context, name string, change func(*dns.GoogleIamV1Policy) bool) error {
	zone, err := p.findZone(ctx, name)
	if err != nil {
		return err
	}
	resource := p.resource(zone)
	for pause := firstPause; ; pause = min(2*pause, longestPause) {
		policy, err := p.policy(ctx, name, resource)
		if err != nil || !change(policy) {
			return err
		}
		policy.Version = conditions
		_, err = p.dns.ManagedZones.SetIamPolicy(resource, &dns.GoogleIamV1SetIamPolicyRequest{Policy: policy}).Context(ctx).Do()
		if !hasStatus(err, http.StatusConflict, http.StatusPreconditionFailed, http.StatusInternalServerError) || !fits(ctx, pause) || sleep(ctx, pause) != nil {
			return failed(err, "changing who may write the zone %s", name)
		}
	}
}

func (p *provider) resource(zone *dns.ManagedZone) string {
	return "projects/" + p.ProjectID + "/managedZones/" + zone.Name
}

func (p *provider) Grants(ctx context.Context, name string) ([]*adiv1.Grant, error) {
	zone, err := p.findZone(ctx, name)
	if err != nil {
		return nil, err
	}
	policy, err := p.policy(ctx, name, p.resource(zone))
	if err != nil {
		return nil, err
	}
	writers := make(map[string]bool)
	for _, binding := range policy.Bindings {
		if binding.Role != adminRole || binding.Condition != nil && !writerBindings[0].is(binding) {
			continue
		}
		for _, member := range binding.Members {
			principal, live := strings.CutPrefix(member, memberPrefix)
			if !live {
				continue
			}
			if ours := holdsAll(policy, member); ours || binding.Condition == nil {
				writers[principal] = ours
			}
		}
	}
	var grants []*adiv1.Grant
	for principal, ours := range writers {
		grants = append(grants, &adiv1.Grant{Principal: principal, DriverMade: ours})
	}
	return grants, nil
}

func holdsAll(policy *dns.GoogleIamV1Policy, member string) bool {
	for _, writer := range writerBindings {
		if binding := writer.in(policy); binding == nil || !slices.Contains(binding.Members, member) {
			return false
		}
	}
	return true
}

func (p *provider) Grant(ctx context.Context, name, principal string) error {
	if !serviceAccount.MatchString(principal) {
		return sdk.Errorf(sdk.InvalidArgument, "the principal %q is not a service account's email, such as writer@project.iam.gserviceaccount.com", principal)
	}
	member := memberPrefix + principal
	return p.changePolicy(ctx, name, func(policy *dns.GoogleIamV1Policy) bool {
		if holdsAll(policy, member) || slices.ContainsFunc(policy.Bindings, func(binding *dns.GoogleIamV1Binding) bool {
			return binding.Role == adminRole && binding.Condition == nil && slices.Contains(binding.Members, member)
		}) {
			return false
		}
		for _, writer := range writerBindings {
			binding := writer.in(policy)
			if binding == nil {
				binding = &dns.GoogleIamV1Binding{Role: writer.role, Condition: &dns.Expr{Title: grantMark, Expression: writer.condition}}
				policy.Bindings = append(policy.Bindings, binding)
			}
			if !slices.Contains(binding.Members, member) {
				binding.Members = append(binding.Members, member)
			}
		}
		return true
	})
}

func (p *provider) Revoke(ctx context.Context, name, principal string) error {
	// IAM renames a member whose service account is gone.
	member, deleted := memberPrefix+principal, "deleted:"+memberPrefix+principal+"?uid="
	err := p.changePolicy(ctx, name, func(policy *dns.GoogleIamV1Policy) bool {
		changed := false
		for _, binding := range policy.Bindings {
			if !isOurs(binding) {
				continue
			}
			left := slices.DeleteFunc(slices.Clone(binding.Members), func(m string) bool { return m == member || strings.HasPrefix(m, deleted) })
			changed = changed || len(left) < len(binding.Members)
			binding.Members = left
		}
		policy.Bindings = slices.DeleteFunc(policy.Bindings, func(binding *dns.GoogleIamV1Binding) bool { return len(binding.Members) == 0 })
		return changed
	})
	if is(err, sdk.NotFound) {
		return nil
	}
	return err
}
