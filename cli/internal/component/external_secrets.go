// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var externalSecrets = Component{
	Name:    "infra:external-secrets",
	Summary: "External Secrets Operator, with its alerts",
	Entries: map[string][]kustomization.Entry{
		"controllers": {{List: "resources", Value: "../../autark8s/controllers/external-secrets"}},
		"configs":     {{List: "resources", Value: "../../autark8s/configs/external-secrets"}},
	},
}
