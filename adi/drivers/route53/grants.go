// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package route53

import (
	"context"
	"encoding/json"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"golang.org/x/sync/errgroup"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// A grant is an inline policy on an IAM user, one for each zone.

// policyName is the name of the driver's policy for a zone. The driver writes and deletes no other name.
func policyName(zone hostedZone) string { return "autark8s-dns-route53-" + zone.id }

type statement struct {
	Effect   string
	Action   []string
	Resource string
}

type policy struct {
	Version   string
	Statement []statement
}

// policyDocument lets a user do what the driver's records-list and records-apply do in one zone. AWS can't limit
// ListHostedZonesByName to a zone.
func policyDocument(partition string, zone hostedZone) string {
	text, _ := json.Marshal(policy{"2012-10-17", []statement{
		{"Allow", []string{"route53:ChangeResourceRecordSets", "route53:ListResourceRecordSets"}, "arn:" + partition + ":route53:::hostedzone/" + zone.id},
		{"Allow", []string{"route53:ListHostedZonesByName"}, "*"},
	}})
	return string(text)
}

// sameDocument compares what two policy documents say. IAM gives a document URL-encoded.
func sameDocument(encoded *string, document string) bool {
	text, err := url.PathUnescape(aws.ToString(encoded))
	if err != nil {
		return false
	}
	var held, wanted any
	return json.Unmarshal([]byte(text), &held) == nil && json.Unmarshal([]byte(document), &wanted) == nil && reflect.DeepEqual(held, wanted)
}

// userOf reads the ARN of an IAM user.
func userOf(principal string) (user arn.ARN, name string, err error) {
	user, err = arn.Parse(principal)
	kind, rest, _ := strings.Cut(user.Resource, "/")
	if err != nil || user.Service != "iam" || kind != "user" || path.Base(rest) == "." {
		return user, "", sdk.Errorf(sdk.InvalidArgument, "the principal %q is not the ARN of an IAM user, such as arn:aws:iam::123456789012:user/name", principal)
	}
	return user, path.Base(rest), nil
}

// holds says whether the account has the user: IAM's calls take a name, which another account's user can have too.
func (p *provider) holds(ctx context.Context, principal, name string) (bool, error) {
	found, err := p.iam.GetUser(ctx, &iam.GetUserInput{UserName: &name})
	if answered(err, "NoSuchEntity") {
		return false, nil
	}
	if err != nil {
		return false, failed(err, "reading the IAM user %s", principal)
	}
	return found.User != nil && aws.ToString(found.User.Arn) == principal, nil
}

// document reads a user's inline policy, or nil when there is none.
func (p *provider) document(ctx context.Context, user, name string) (*string, error) {
	found, err := p.iam.GetUserPolicy(ctx, &iam.GetUserPolicyInput{UserName: &user, PolicyName: &name})
	if answered(err, "NoSuchEntity") {
		return nil, nil
	}
	if err != nil {
		return nil, failed(err, "reading the policy %s of the IAM user %s", name, user)
	}
	return found.PolicyDocument, nil
}

func (p *provider) Grants(ctx context.Context, name string) ([]*adiv1.Grant, error) {
	zone, err := p.find(ctx, name)
	if err != nil {
		return nil, err
	}
	var grants []*adiv1.Grant
	pager := iam.NewGetAccountAuthorizationDetailsPaginator(p.iam, &iam.GetAccountAuthorizationDetailsInput{
		Filter: []types.EntityType{types.EntityTypeUser},
	})
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if answered(err, "AccessDenied") {
			return p.grantsByUser(ctx, zone)
		}
		if err != nil {
			return nil, failed(err, "listing IAM users and their policies")
		}
		for _, user := range page.UserDetailList {
			principal := aws.ToString(user.Arn)
			identity, _, err := userOf(principal)
			if err != nil {
				return nil, err
			}
			wanted := policyDocument(identity.Partition, zone)
			var grant *adiv1.Grant
			for _, policy := range user.UserPolicyList {
				if !sameDocument(policy.PolicyDocument, wanted) {
					continue
				}
				grant = &adiv1.Grant{Principal: principal, Foreign: aws.ToString(policy.PolicyName) != policyName(zone)}
				if !grant.Foreign {
					break
				}
			}
			if grant != nil {
				grants = append(grants, grant)
			}
		}
	}
	return grants, nil
}

func (p *provider) grantsByUser(ctx context.Context, zone hostedZone) ([]*adiv1.Grant, error) {
	var users []string
	for pager := iam.NewListUsersPaginator(p.iam, &iam.ListUsersInput{MaxItems: aws.Int32(1000)}); pager.HasMorePages(); {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, failed(err, "listing the IAM users")
		}
		for _, user := range page.Users {
			users = append(users, aws.ToString(user.Arn))
		}
	}
	grants := make([]*adiv1.Grant, len(users))
	reads, readCtx := errgroup.WithContext(ctx)
	reads.SetLimit(10)
	for i, principal := range users {
		reads.Go(func() error {
			user, name, err := userOf(principal)
			if err != nil {
				return err
			}
			policy, err := p.matchingPolicy(readCtx, name, policyDocument(user.Partition, zone), policyName(zone))
			if policy != "" {
				grants[i] = &adiv1.Grant{Principal: principal, Foreign: policy != policyName(zone)}
			}
			return err
		})
	}
	if err := reads.Wait(); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(grants, func(g *adiv1.Grant) bool { return g == nil }), nil
}

func (p *provider) Grant(ctx context.Context, name, principal string) error {
	user, userName, err := userOf(principal)
	if err != nil {
		return err
	}
	zone, err := p.find(ctx, name)
	if err != nil {
		return err
	}
	switch held, err := p.holds(ctx, principal, userName); {
	case err != nil:
		return err
	case !held:
		return sdk.Errorf(sdk.InvalidArgument, "the account has no IAM user %s", principal)
	}
	wanted := policyDocument(user.Partition, zone)
	if held, err := p.matchingPolicy(ctx, userName, wanted, ""); held != "" || err != nil {
		return err
	}
	_, err = p.iam.PutUserPolicy(ctx, &iam.PutUserPolicyInput{UserName: &userName, PolicyName: aws.String(policyName(zone)), PolicyDocument: &wanted})
	if answered(err, "LimitExceeded") {
		return sdk.Errorf(sdk.InvalidArgument, "the inline policies of %s have no room for a grant on %s: IAM allows a user 2048 characters of them, which is 7 zones. Use another user for this zone", principal, name)
	}
	return failed(err, "letting %s write %s", principal, name)
}

// matchingPolicy returns the preferred name if it matches, otherwise any matching inline policy name.
func (p *provider) matchingPolicy(ctx context.Context, user, document, preferred string) (string, error) {
	var match string
	for pager := iam.NewListUserPoliciesPaginator(p.iam, &iam.ListUserPoliciesInput{UserName: &user}); pager.HasMorePages(); {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return "", failed(err, "listing the policies of the IAM user %s", user)
		}
		for _, name := range page.PolicyNames {
			held, err := p.document(ctx, user, name)
			if err != nil {
				return "", err
			}
			if sameDocument(held, document) {
				if preferred == "" || name == preferred {
					return name, nil
				}
				match = name
			}
		}
	}
	return match, nil
}

func (p *provider) Revoke(ctx context.Context, name, principal string) error {
	_, user, err := userOf(principal)
	if err != nil {
		return err
	}
	zone, err := p.find(ctx, name)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if held, err := p.holds(ctx, principal, user); err != nil || !held {
		return err
	}
	_, err = p.iam.DeleteUserPolicy(ctx, &iam.DeleteUserPolicyInput{UserName: &user, PolicyName: aws.String(policyName(zone))})
	if answered(err, "NoSuchEntity") {
		return nil
	}
	return failed(err, "taking %s's right to write %s back", principal, name)
}
