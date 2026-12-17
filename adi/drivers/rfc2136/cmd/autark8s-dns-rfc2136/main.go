// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s-dns-rfc2136 is the ADI driver for DNS servers that take dynamic updates.
package main

import (
	"github.com/a-h-i/autark8s/adi/drivers/rfc2136"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// version is the release's, set by the linker.
var version = "dev"

func main() { sdk.Main(rfc2136.Driver(version)) }
