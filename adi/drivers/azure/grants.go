// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v2"
	"github.com/google/uuid"

	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	// zoneContributor is the built-in role DNS Zone Contributor.
	zoneContributor = "befefa01-2a29-4197-83a8-272ff33ce314"
	// grantMark is the description that tells the driver's role assignments from anyone else's.
	grantMark = "autark8s-dns-azure: writer grant"
)

func isOurs(assignment *armauthorization.RoleAssignment) bool {
	return value(assignment.Properties.Description) == grantMark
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

func (p *provider) Grants(ctx context.Context, zone string) ([]string, error) {
	found, err := p.getZone(ctx, zone)
	if err != nil {
		return nil, err
	}
	assignments, err := p.assignments(ctx, zone, value(found.ID))
	if err != nil {
		return nil, err
	}
	var principals []string
	for _, assignment := range assignments {
		if isOurs(assignment) {
			principals = append(principals, value(assignment.Properties.PrincipalID))
		}
	}
	return principals, nil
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
		if !strings.EqualFold(value(assignment.Properties.PrincipalID), principal) {
			continue
		}
		if isOurs(assignment) {
			return nil
		}
		return sdk.Errorf(sdk.Conflict, "%s can write %s already, by the role assignment %s, which this driver did not make", principal, zone, value(assignment.Name))
	}
	// One name for one grant, so two calls at once can't make two.
	name := uuid.NewSHA1(uuid.NameSpaceURL, []byte(strings.ToLower(zoneID+"/"+zoneContributor+"/"+principal))).String()
	_, err = p.roles.Create(ctx, strings.TrimPrefix(zoneID, "/"), name, armauthorization.RoleAssignmentCreateParameters{
		Properties: &armauthorization.RoleAssignmentProperties{
			PrincipalID:      &principal,
			PrincipalType:    to.Ptr(armauthorization.PrincipalTypeServicePrincipal),
			RoleDefinitionID: to.Ptr("/subscriptions/" + p.SubscriptionID + "/providers/Microsoft.Authorization/roleDefinitions/" + zoneContributor),
			Description:      to.Ptr(grantMark),
		},
	}, nil)
	var response *azcore.ResponseError
	if errors.As(err, &response) && response.StatusCode == http.StatusConflict {
		made := sdk.Errorf(sdk.Conflict, "someone else gave %s a role on %s during the call", principal, zone)
		made.Retryable = true
		return made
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
		if !isOurs(assignment) || !strings.EqualFold(value(assignment.Properties.PrincipalID), principal) {
			continue
		}
		_, err := p.roles.DeleteByID(ctx, strings.TrimPrefix(value(assignment.ID), "/"), nil)
		if err = failed(err, "taking %s's right to write %s back", principal, zone); err != nil && !isNotFound(err) {
			return err
		}
	}
	return nil
}
