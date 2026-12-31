// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func ociRepository(last string) string {
	return "apiVersion: source.toolkit.fluxcd.io/v1\nkind: OCIRepository\nmetadata:\n  name: autark8s\nspec:\n  url: oci://ghcr.io/a-h-i/autark8s/kubernetes\n  " + last + "\n"
}

func TestTheSignatureCheckFollowsASpecThatEndsInAnEmptyFlowValueOnOneLine(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"layerSelector: {}", "layerSelectors: []"} {
		out, err := withSignatureCheck([]byte(ociRepository(last)))
		if err != nil {
			t.Fatalf("%s: %v", last, err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(out, &doc); err != nil {
			t.Fatalf("%s: the result is not YAML: %v\n%s", last, err, out)
		}
		if strings.Index(string(out), "verify:") < strings.Index(string(out), last)+len(last) {
			t.Errorf("%s: the check is not after the value:\n%s", last, out)
		}
	}
}

func TestTheSignatureCheckRefusesASpecThatEndsInAFlowValueOverSeveralLines(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"layerSelector: {\n  }", "layerSelectors: [\n  ]"} {
		if out, err := withSignatureCheck([]byte(ociRepository(last))); err == nil {
			t.Errorf("%q: accepted:\n%s", last, out)
		}
	}
}
