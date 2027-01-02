// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
	"testing"
)

const testZone = "example.com"

func account(token string) *adiv1.Provider {
	return &adiv1.Provider{Credentials: map[string]string{"api_token": token}}
}
func TestConformance(t *testing.T) {
	conn := client.InProcess(driver("test", newCloud()))
	conformance.Run(t, conformance.Setup{Driver: conn, Provider: account("fixture"), Zone: testZone})
	conformance.Omissions(t, conn, account("fixture"))
	ownershipNames(t, conn, account("fixture"), testZone)
}
