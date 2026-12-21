// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var certManagerSelfSigned = Component{
	Name:    "infra:cert-manager:selfsigned",
	Summary: "A self-signed issuer, for a cluster that serves nothing to the outside",
	Entries: map[string][]kustomization.Entry{"configs": {
		{List: "resources", Value: "../../autark8s/configs/selfsigned-issuer"},
	}},
}
