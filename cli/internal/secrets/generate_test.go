// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package secrets

import (
	"regexp"
	"testing"
)

// No message here holds a value.
func TestAPasswordIs64HexCharactersAndNewEachTime(t *testing.T) {
	hex64 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	var made [2]string
	for i := range made {
		value, err := Password()
		if err != nil {
			t.Fatal(err)
		}
		if !hex64.MatchString(value) {
			t.Errorf("value %d is %d characters, or holds one outside 0-9a-f", i, len(value))
		}
		made[i] = value
	}
	if made[0] == made[1] {
		t.Error("two values are the same")
	}
}
