// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package google is the ADI driver for Google Cloud DNS's public zones.
//
// Its account needs the role roles/dns.admin on the project.
package google

import (
	"context"
	"net/http"

	"cloud.google.com/go/auth/httptransport"
	"google.golang.org/api/dns/v1"
	"google.golang.org/api/option"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type settings struct {
	ProjectID string `json:"project_id" help:"ID of the Google Cloud project that holds the zones"`
}

type credentials struct {
	JSON string `json:"credentials_json" adi:"multiline" help:"Text of a service account's JSON key, or of an external account's configuration that takes its token from a file"`
}

// Driver is the Google Cloud DNS driver at a version.
func Driver(version string) sdk.Driver { return driver(version, http.DefaultTransport) }

// driver reaches Google through transport.
func driver(version string, transport http.RoundTripper) sdk.Driver {
	return sdk.Driver{
		Name:        "google",
		Version:     version,
		Description: sdk.Describe(settings{}, credentials{}, "service account or external account JSON"),
		Capabilities: func(map[string]any) ([]string, error) {
			return []string{sdk.Zones, sdk.WriterGrants, sdk.AtomicBatch}, nil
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
			if s.ProjectID == "" {
				return nil, sdk.Errorf(sdk.InvalidArgument, "the setting project_id is missing")
			}
			return open(s, c, transport)
		},
	}
}

type provider struct {
	settings
	dns *dns.Service
}

func open(s settings, c credentials, transport http.RoundTripper) (*provider, error) {
	token, err := login(c.JSON, &http.Client{Transport: transport})
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: transport}
	if err := httptransport.AddAuthorizationMiddleware(client, token); err != nil {
		return nil, err
	}
	client.Transport = patience{client.Transport}
	service, err := dns.NewService(context.Background(), option.WithHTTPClient(client))
	if err != nil {
		return nil, err
	}
	return &provider{settings: s, dns: service}, nil
}
