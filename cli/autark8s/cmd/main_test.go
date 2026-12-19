// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestMain(m *testing.M) {
	dnstest.Serve()
	tooltest.Main(m)
}
