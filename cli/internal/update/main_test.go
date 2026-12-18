// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestMain(m *testing.M) {
	remove, err := tooltest.Mise()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	remove()
	os.Exit(code)
}
