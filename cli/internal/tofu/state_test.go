// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"strings"
	"testing"
)

func TestParseStateOfAnEmptyState(t *testing.T) {
	if got, err := parseState(nil); err != nil || got != nil {
		t.Errorf("%v, %v", got, err)
	}
}

func TestParseStateNeverRepeatsTheState(t *testing.T) {
	_, err := parseState([]byte(`{"secret":"s3cret"`))
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("got %v", err)
	}
}
