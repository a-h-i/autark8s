// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s-dns-hetzner is the ADI driver for Hetzner DNS.
package main

import (
	"github.com/a-h-i/autark8s/adi/drivers/hetzner"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// version is the release's, set by the linker.
var version = "dev"

func main() { sdk.Main(hetzner.Driver(version)) }
