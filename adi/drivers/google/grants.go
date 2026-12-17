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
var writerBindings = []struct{ role, condition string }{
	{adminRole, "resource.type == 'dns.googleapis.com/ResourceRecordSet' || resource.type == 'dns.googleapis.com/Change'"},
	{"roles/dns.reader", "resource.type != 'dns.googleapis.com/ResourceRecordSet'"},
}

var serviceAccount = regexp.MustCompile(`^[a-z0-9.-]+@[a-z0-9.-]+\.gserviceaccount\.com$`)

const memberPrefix = "serviceAccount:"

func isOurs(binding *dns.GoogleIamV1Binding) bool {
	return binding.Condition != nil && binding.Condition.Title == grantMark
}

// ours gives the driver's own binding of a role, or nil.
func ours(policy *dns.GoogleIamV1Policy, role string) *dns.GoogleIamV1Binding {
	for _, binding := range policy.Bindings {
		if binding.Role == role && isOurs(binding) {
			return binding
		}
	}
	return nil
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
	for {
		policy, err := p.policy(ctx, name, resource)
		if err != nil || !change(policy) {
			return err
		}
		policy.Version = conditions
		_, err = p.dns.ManagedZones.SetIamPolicy(resource, &dns.GoogleIamV1SetIamPolicyRequest{Policy: policy}).Context(ctx).Do()
		if !hasStatus(err, http.StatusConflict, http.StatusPreconditionFailed, http.StatusInternalServerError) || !fits(ctx, firstPause) || sleep(ctx, firstPause) != nil {
			return failed(err, "changing who may write the zone %s", name)
		}
	}
}

func (p *provider) resource(zone *dns.ManagedZone) string {
	return "projects/" + p.ProjectID + "/managedZones/" + zone.Name
}

func (p *provider) Grants(ctx context.Context, name string) ([]string, error) {
	zone, err := p.findZone(ctx, name)
	if err != nil {
		return nil, err
	}
	policy, err := p.policy(ctx, name, p.resource(zone))
	if err != nil {
		return nil, err
	}
	var principals []string
	admins := ours(policy, adminRole)
	if admins == nil {
		return nil, nil
	}
	for _, member := range admins.Members {
		if principal, live := strings.CutPrefix(member, memberPrefix); live && holdsAll(policy, member) {
			principals = append(principals, principal)
		}
	}
	return principals, nil
}

func holdsAll(policy *dns.GoogleIamV1Policy, member string) bool {
	for _, writer := range writerBindings {
		if binding := ours(policy, writer.role); binding == nil || !slices.Contains(binding.Members, member) {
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
			binding := ours(policy, writer.role)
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
