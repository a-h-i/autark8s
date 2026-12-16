// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package azure is the ADI driver for Azure DNS's public zones.
//
// Settings: subscription_id and resource_group, which holds the zones. Credentials: tenant_id, client_id and
// client_secret of a service principal. It needs the role DNS Zone Contributor on the resource group, and for the
// writer grants a role that can assign roles there, such as Role Based Access Control Administrator.
package azure

import (
	"context"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v2"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type settings struct {
	SubscriptionID string `json:"subscription_id"`
	ResourceGroup  string `json:"resource_group"`
}

type credentials struct {
	TenantID     string `json:"tenant_id"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// Driver is the Azure DNS driver at a version.
func Driver(version string) sdk.Driver { return driver(version, nil) }

// retries end well inside an operation's time limit. A Retry-After over MaxRetryDelay is not waited for: the call fails
// with the throttling itself.
var retries = policy.RetryOptions{MaxRetries: 2, RetryDelay: 500 * time.Millisecond, MaxRetryDelay: 2 * time.Second}

// driver reaches Azure and Microsoft Entra ID through transport, or through the Azure SDK's own when it is nil.
func driver(version string, transport policy.Transporter) sdk.Driver {
	options := policy.ClientOptions{Retry: retries, Transport: transport}
	return sdk.Driver{
		Name:    "azure",
		Version: version,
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
				{"the credential client_secret", c.ClientSecret},
			} {
				if key.value == "" {
					return nil, sdk.Errorf(sdk.InvalidArgument, "%s is missing", key.name)
				}
			}
			token, err := azidentity.NewClientSecretCredential(c.TenantID, c.ClientID, c.ClientSecret,
				&azidentity.ClientSecretCredentialOptions{ClientOptions: options})
			if err != nil {
				return nil, sdk.Errorf(sdk.InvalidArgument, "the credentials: %v", err)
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
