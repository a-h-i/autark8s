// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v2"
	"github.com/google/uuid"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	// zoneContributor is the built-in role DNS Zone Contributor.
	zoneContributor = "befefa01-2a29-4197-83a8-272ff33ce314"
	// grantMark is the description of the driver's role assignments. Anyone can copy it, so it alone proves nothing.
	grantMark = "autark8s-dns-azure: writer grant"
)

// grantName is the name of the driver's role assignment for a principal: one for each zone, so two calls at once can't
// make two.
func grantName(zoneID, principal string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(strings.ToLower(zoneID+"/"+zoneContributor+"/"+principal))).String()
}

func isOurs(zoneID string, assignment *armauthorization.RoleAssignment) bool {
	return value(assignment.Properties.Description) == grantMark &&
		strings.EqualFold(value(assignment.Name), grantName(zoneID, value(assignment.Properties.PrincipalID)))
}

// assignments gives every DNS Zone Contributor assignment made on the zone itself, not on what holds it.
func (p *provider) assignments(ctx context.Context, zone, zoneID string) ([]*armauthorization.RoleAssignment, error) {
	var found []*armauthorization.RoleAssignment
	pager := p.roles.NewListForScopePager(strings.TrimPrefix(zoneID, "/"), &armauthorization.RoleAssignmentsClientListForScopeOptions{Filter: to.Ptr("atScope()")})
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, failed(err, "listing the role assignments on %s", zone)
		}
		for _, assignment := range page.Value {
			properties := assignment.Properties
			if properties != nil && strings.EqualFold(value(properties.Scope), zoneID) &&
				strings.EqualFold(path.Base(value(properties.RoleDefinitionID)), zoneContributor) {
				found = append(found, assignment)
			}
		}
	}
	return found, nil
}

func (p *provider) Grants(ctx context.Context, zone string) ([]*adiv1.Grant, error) {
	found, err := p.getZone(ctx, zone)
	if err != nil {
		return nil, err
	}
	assignments, err := p.assignments(ctx, zone, value(found.ID))
	if err != nil {
		return nil, err
	}
	var grants []*adiv1.Grant
	for _, assignment := range assignments {
		grants = append(grants, &adiv1.Grant{Principal: value(assignment.Properties.PrincipalID), DriverMade: isOurs(value(found.ID), assignment)})
	}
	return grants, nil
}

func (p *provider) Grant(ctx context.Context, zone, principal string) error {
	if err := uuid.Validate(principal); err != nil {
		return sdk.Errorf(sdk.InvalidArgument, "the principal %q is not the object id of a service principal", principal)
	}
	found, err := p.getZone(ctx, zone)
	if err != nil {
		return err
	}
	zoneID := value(found.ID)
	assignments, err := p.assignments(ctx, zone, zoneID)
	if err != nil {
		return err
	}
	for _, assignment := range assignments {
		if strings.EqualFold(value(assignment.Properties.PrincipalID), principal) {
			return nil
		}
	}
	_, err = p.roles.Create(ctx, strings.TrimPrefix(zoneID, "/"), grantName(zoneID, principal), armauthorization.RoleAssignmentCreateParameters{
		Properties: &armauthorization.RoleAssignmentProperties{
			PrincipalID:      &principal,
			PrincipalType:    to.Ptr(armauthorization.PrincipalTypeServicePrincipal),
			RoleDefinitionID: to.Ptr("/subscriptions/" + p.SubscriptionID + "/providers/Microsoft.Authorization/roleDefinitions/" + zoneContributor),
			Description:      to.Ptr(grantMark),
		},
	}, nil)
	var response *azcore.ResponseError
	if errors.As(err, &response) && response.ErrorCode == "RoleAssignmentExists" {
		return nil
	}
	return failed(err, "letting %s write %s", principal, zone)
}

func (p *provider) Revoke(ctx context.Context, zone, principal string) error {
	found, err := p.getZone(ctx, zone)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	assignments, err := p.assignments(ctx, zone, value(found.ID))
	if err != nil {
		return err
	}
	for _, assignment := range assignments {
		if !isOurs(value(found.ID), assignment) || !strings.EqualFold(value(assignment.Properties.PrincipalID), principal) {
			continue
		}
		_, err := p.roles.DeleteByID(ctx, strings.TrimPrefix(value(assignment.ID), "/"), nil)
		if err = failed(err, "taking %s's right to write %s back", principal, zone); err != nil && !isNotFound(err) {
			return err
		}
	}
	return nil
}
