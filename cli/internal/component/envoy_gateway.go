// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var envoyGateway = Component{
	Name:     "infra:envoy-gateway",
	Summary:  "Envoy Gateway: the cluster's Gateway for HTTPS routes, on addresses from its load-balancer pool",
	Mark:     "controllers",
	Starters: []Starter{{From: "gateway", To: "configs/gateway"}},
	Entries: map[string][]kustomization.Entry{
		"controllers": {{List: "resources", Value: "../../autark8s/controllers/envoy-gateway"}},
		"configs": {
			{List: "resources", Value: "../../autark8s/configs/lb-ipam"},
			{List: "resources", Value: "gateway"},
		},
	},
}
