// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"strings"
	"testing"
)

func TestInvalidProjectValuesArePrivate(t *testing.T) {
	for _, raw := range []string{"trust: {roots: [private-marker/../x]}", "dns: {default: {host: {primary: private-marker, secondary: ::1}}}", "1: private-marker", "trust: {roots: [private-marker", "dns: {infra: {zone: private-marker!}}"} {
		_, err := Validate("autark8s.yaml", []byte(raw))
		if err == nil || !strings.Contains(err.Error(), "autark8s.yaml") || strings.Contains(err.Error(), "private-marker") {
			t.Errorf("unsafe failure: %v", err)
		}
	}
}
