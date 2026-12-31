// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package azure is the ADI driver for Azure DNS's public zones.
//
// Its service principal needs the role DNS Zone Contributor on the resource group, and for the writer grants a role that
// can assign roles there, such as Role Based Access Control Administrator.
package azure

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v2"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type settings struct {
	SubscriptionID string `json:"subscription_id" help:"Azure subscription that holds the zones"`
	ResourceGroup  string `json:"resource_group" help:"Resource group that holds the zones"`
}

// Driver is the Azure DNS driver at a version.
func Driver(version string) sdk.Driver { return driver(version, nil) }

var retries = policy.RetryOptions{MaxRetries: 2, RetryDelay: 500 * time.Millisecond, MaxRetryDelay: time.Minute}

// lastCall is how long before an operation's time limit the last retry may start.
const lastCall = 2 * time.Second

// patience waits as long as Azure asks, unless the operation's time limit comes first: the call then fails at once, with
// the throttling itself.
type patience struct{}

func (patience) Do(request *policy.Request) (*http.Response, error) {
	ctx := request.Raw().Context()
	options := retries
	options.ShouldRetry = func(response *http.Response, err error) bool {
		if err == nil && !isTemporary(response.StatusCode) {
			return false
		}
		limit, limited := ctx.Deadline()
		return !limited || time.Until(limit) > retryAfter(response)+lastCall
	}
	return request.WithContext(policy.WithRetryOptions(ctx, options)).Next()
}

// retryAfter is how long a response asks to wait, or 0.
func retryAfter(response *http.Response) time.Duration {
	if response == nil {
		return 0
	}
	seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
	return time.Duration(seconds) * time.Second
}

// driver reaches Azure and Microsoft Entra ID through transport, or through the Azure SDK's own when it is nil.
func driver(version string, transport policy.Transporter) sdk.Driver {
	options := policy.ClientOptions{Retry: retries, Transport: transport, PerCallPolicies: []policy.Policy{patience{}}}
	return sdk.Driver{
		Name:        "azure",
		Version:     version,
		Description: sdk.Describe(settings{}, credentials{}, "client secret", "federated token"),
		Capabilities: func(map[string]any) ([]string, error) {
			return []string{sdk.Zones, sdk.WriterGrants}, nil
		},
		Open: func(_ context.Context, given map[string]any, secrets map[string]string) (sdk.Provider, error) {
			var s settings
			if err := sdk.Decode(given, &s); err != nil {
				return nil, err
			}
			var c credentials
			if err := sdk.Decode(secrets, &c); err != nil {
				return nil, err
			}
			for _, key := range []struct{ name, value string }{
				{"the setting subscription_id", s.SubscriptionID},
				{"the setting resource_group", s.ResourceGroup},
				{"the credential tenant_id", c.TenantID},
				{"the credential client_id", c.ClientID},
			} {
				if key.value == "" {
					return nil, sdk.Errorf(sdk.InvalidArgument, "%s is missing", key.name)
				}
			}
			token, err := login(c, options)
			if err != nil {
				return nil, err
			}
			return open(s, token, &arm.ClientOptions{ClientOptions: options})
		},
	}
}

type provider struct {
	settings
	zones   *armdns.ZonesClient
	records *armdns.RecordSetsClient
	roles   *armauthorization.RoleAssignmentsClient
}

func open(s settings, token azcore.TokenCredential, options *arm.ClientOptions) (*provider, error) {
	dns, err := armdns.NewClientFactory(s.SubscriptionID, token, options)
	if err != nil {
		return nil, err
	}
	roles, err := armauthorization.NewRoleAssignmentsClient(s.SubscriptionID, token, options)
	if err != nil {
		return nil, err
	}
	return &provider{settings: s, zones: dns.NewZonesClient(), records: dns.NewRecordSetsClient(), roles: roles}, nil
}
