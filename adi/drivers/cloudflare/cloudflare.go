// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package cloudflare is the ADI driver for Cloudflare DNS.
//
// The API token needs Zone Read and DNS Edit on the zone. Zones are made and deleted at Cloudflare, not by the driver.
package cloudflare

import (
	"context"
	"net/http"
	"strings"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type settings struct{}

type credentials struct {
	Token string `json:"api_token" help:"API token with Zone Read and DNS Edit on the zone; not the global API key"`
}

// Driver is the Cloudflare driver at a version.
func Driver(version string) sdk.Driver { return driver(version, http.DefaultTransport) }

// driver reaches Cloudflare over a transport.
func driver(version string, transport http.RoundTripper) sdk.Driver {
	return sdk.Driver{
		Name:         "cloudflare",
		Version:      version,
		Description:  sdk.Describe(settings{}, credentials{}, "API token"),
		Capabilities: func(map[string]any) ([]string, error) { return []string{sdk.AtomicBatch}, nil },
		Open: func(_ context.Context, given map[string]any, secrets map[string]string) (sdk.Provider, error) {
			var s settings
			if err := sdk.Decode(given, &s); err != nil {
				return nil, err
			}
			var c credentials
			if err := sdk.Decode(secrets, &c); err != nil {
				return nil, err
			}
			if c.Token == "" {
				return nil, sdk.Errorf(sdk.InvalidArgument, "the credential api_token is missing")
			}
			if strings.ContainsFunc(c.Token, func(r rune) bool { return r <= ' ' || r > '~' }) {
				return nil, sdk.Errorf(sdk.InvalidArgument, "the credential api_token holds a space, a line break or another character no token has")
			}
			return &provider{api: api{http: &http.Client{Transport: transport}, token: c.Token, agent: "autark8s-dns-cloudflare/" + version, page: pageSize}}, nil
		},
	}
}

type provider struct {
	sdk.Unimplemented
	api api
}
