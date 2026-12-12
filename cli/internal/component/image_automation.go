// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var imageAutomation = Component{
	Name:    "infra:image-automation",
	Summary: "Flux image automation: Flux commits new image tags to the project's repository",
	Entries: map[string][]kustomization.Entry{"configs": {
		{List: "resources", Value: "../../autark8s/configs/image-automation"},
		{List: "resources", Value: "flux-image-automation.sops.yaml", Comment: "The GitHub App Flux pushes as."},
	}},
	Flux:    []string{"flux-system/image-automation"},
	Secrets: []Secret{{File: "kubernetes/%s/configs/flux-image-automation.sops.yaml", Name: "flux-system/flux-image-automation", Keys: "githubAppID githubAppInstallationID githubAppPrivateKey"}},
}
