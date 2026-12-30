// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"strings"
	"testing"
)

func TestKubernetesCASaysWhatIsWrongWithTheBundle(t *testing.T) {
	for bundle, says := range map[string]string{
		"certs: [":                       "is not YAML: yaml:",
		"certs: {}":                      "certs.k8s.crt is empty",
		"certs:\n  k8s:\n    crt: '!!!'": "is not base64: illegal base64",
	} {
		if _, err := kubernetesCA([]byte(bundle)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want %q", bundle, err, says)
		}
	}
}
