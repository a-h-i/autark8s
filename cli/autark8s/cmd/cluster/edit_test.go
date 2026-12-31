// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import "testing"

func TestSaveAdvice(t *testing.T) {
	for _, c := range []struct {
		projectChanged bool
		identity, want string
	}{
		{false, "", ""},
		{true, "", "autark8s.yaml is changed already: run this command again to finish"},
		{false, "ci@example.com", "run this command again with --writer ci@example.com to finish"},
		{true, "ci@example.com", "autark8s.yaml is changed already: run this command again with --writer ci@example.com to finish"},
	} {
		if got := saveAdvice(c.projectChanged, c.identity); got != c.want {
			t.Errorf("saveAdvice(%t, %q) = %q, want %q", c.projectChanged, c.identity, got, c.want)
		}
	}
}
