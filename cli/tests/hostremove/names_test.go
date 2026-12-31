// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremove

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func says(name, inside string) (string, string) {
	return "topology/hosts/" + name + ".yaml", "name: " + inside + "\naddress: 192.0.2.1\n"
}

func TestHostRemoveRefusesAWrongNameInItsFlagsBeforeItReadsAState(t *testing.T) {
	atlas, atlasText := says("atlas", "atlas")
	castor, castorText := says("castor", "other")
	capital, capitalText := says("Castor", "Castor")
	const grammar = "lower-case letters, digits and dashes, starting with a letter"
	for name, c := range map[string]struct {
		files map[string]string
		args  []string
		want  string
	}{
		"a destination says another name": {map[string]string{atlas: atlasText, castor: castorText},
			[]string{"--move", "ci/cp-1=castor"}, "topology/hosts/castor.yaml: name is other, but the file is castor.yaml: correct the one that is wrong"},
		"a bad cluster in --destroy": {map[string]string{atlas: atlasText},
			[]string{"--destroy", "Cd/cp-1"}, "\"Cd\" is not a cluster's name: " + grammar},
		"a bad destination, before any file is opened": {map[string]string{atlas: "name: [", capital: capitalText},
			[]string{"--move", "ci/cp-1=Castor"}, "\"Castor\" is not a host's name: " + grammar},
	} {
		c.files["topology/clusters/ci.yaml"] = "name: ci\n"
		p := &removalProject{root: t.TempDir()}
		p.write(t, "autark8s.yaml", "{}\n")
		for path, text := range c.files {
			p.write(t, path, text)
		}
		var out bytes.Buffer
		err := p.remove(context.Background(), strings.NewReader(""), &out, append([]string{"--apply"}, c.args...)...)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
	}
}
