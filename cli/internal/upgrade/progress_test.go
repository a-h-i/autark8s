// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import "testing"

func TestOnlyAStepsStartOrEndStartsTheLimitAgain(t *testing.T) {
	for line, starts := range map[string]bool{
		` > "10.32.1.10": pre-pulling registry.k8s.io/kube-apiserver:v1.37.4`: true,
		` > "10.32.1.10": starting update`:                                    true,
		` < "10.32.1.10": successfully updated`:                               true,
		`updating manifests`:                                                  true,
		`updating manifests (dry run)`:                                        true,
		`updating "kube-apiserver" to version "1.37.4"`:                       false,
		` > update kube-apiserver: 1.37.3 -> 1.37.4`:                          false,
		` > "10.32.1.10": machine configuration patched`:                      false,
		` > "10.32.1.10": waiting for kube-apiserver pod update`:              false,
		` > "10.32.1.10": kube-apiserver: pod is not ready, waiting`:          false,
	} {
		p := newProgress()
		if got := p.read(line); got != starts {
			t.Errorf("%s: starts the limit again: %t, not %t", line, got, starts)
		}
	}
}
