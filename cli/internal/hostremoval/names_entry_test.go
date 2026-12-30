// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/hostremoval"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func projectOf(t *testing.T, files map[string]string) *removalProject {
	t.Helper()
	p := &removalProject{root: t.TempDir()}
	p.write(t, "autark8s.yaml", "{}\n")
	for path, text := range files {
		p.write(t, path, text)
	}
	return p
}

func says(name, inside string) (string, string) {
	return "topology/hosts/" + name + ".yaml", "name: " + inside + "\naddress: 192.0.2.1\n"
}

const another = ": name is other, but the file is "

func TestLookRefusesAWrongNameBeforeItReadsAState(t *testing.T) {
	atlas, atlasText := says("atlas", "atlas")
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"the host says another name, with no cluster": {map[string]string{atlas: "name: other\n"},
			"topology/hosts/atlas.yaml" + another + "atlas.yaml: correct the one that is wrong"},
		"a cluster says another name": {map[string]string{atlas: atlasText,
			"topology/clusters/ci.yaml": "name: ci\n", "topology/clusters/obs.yaml": "name: other\n"},
			"topology/clusters/obs.yaml" + another + "obs.yaml: correct the one that is wrong"},
	} {
		p := projectOf(t, c.files)
		if _, err := hostremoval.Look(context.Background(), tool.Plain(p.root), model.Open(p.root), "atlas"); err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
	}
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
			[]string{"--move", "ci/cp-1=castor"}, "topology/hosts/castor.yaml" + another + "castor.yaml: correct the one that is wrong"},
		"a bad cluster in --destroy": {map[string]string{atlas: atlasText},
			[]string{"--destroy", "Cd/cp-1"}, "\"Cd\" is not a cluster's name: " + grammar},
		"a bad destination, before any file is opened": {map[string]string{atlas: "name: [", capital: capitalText},
			[]string{"--move", "ci/cp-1=Castor"}, "\"Castor\" is not a host's name: " + grammar},
	} {
		c.files["topology/clusters/ci.yaml"] = "name: ci\n"
		p := projectOf(t, c.files)
		var out bytes.Buffer
		err := p.remove(context.Background(), strings.NewReader(""), &out, append([]string{"--apply"}, c.args...)...)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
	}
}

// A misspelt region does not stop a repair.
func TestLookTakesAHostWithAMisspeltRegion(t *testing.T) {
	p := projectOf(t, map[string]string{"topology/hosts/atlas.yaml": "name: atlas\nregoin: fsn1.hetzner\naddress: 192.0.2.1\n"})
	if _, err := hostremoval.Look(context.Background(), tool.Plain(p.root), model.Open(p.root), "atlas"); err != nil {
		t.Error(err)
	}
}
