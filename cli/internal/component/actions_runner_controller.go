// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var actionsRunnerController = Component{
	Name:    "infra:actions-runner-controller",
	Summary: "Actions Runner Controller: the controller for GitHub Actions runner sets, with its metrics",
	Entries: map[string][]kustomization.Entry{
		"controllers": {{List: "resources", Value: "../../autark8s/controllers/actions-runner-controller"}},
		"configs":     {{List: "resources", Value: "../../autark8s/configs/actions-runner-controller"}},
	},
}
