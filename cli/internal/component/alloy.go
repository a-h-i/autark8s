// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var alloyWriteLocal = Component{
	Name:          "infra:alloy:write-local",
	Summary:       "Alloy writes metrics and logs to the backends in this cluster: for the cluster that runs them",
	ConflictsWith: []string{"infra:alloy:write-remote"},
	Entries: map[string][]kustomization.Entry{"controllers": {
		{List: "components", Value: "../../autark8s/controllers/alloy/write/local"},
	}},
}

var alloyWriteRemote = Component{
	Name:          "infra:alloy:write-remote",
	Summary:       "Alloy writes metrics and logs to the observability cluster's ingest address, with a credential",
	ConflictsWith: []string{"infra:alloy:write-local"},
	Entries: map[string][]kustomization.Entry{"controllers": {
		{List: "resources", Value: "alloy/alloy-ingest.sops.yaml", Comment: "The credential Alloy writes to the observability cluster with."},
		{List: "components", Value: "../../autark8s/controllers/alloy/write/remote"},
	}},
	Secrets: []Secret{{File: "kubernetes/%s/controllers/alloy/alloy-ingest.sops.yaml", Name: "alloy/alloy-ingest", Keys: "username password"}},
}

var alloyTraces = Component{
	Name:    "infra:alloy:traces",
	Summary: "Alloy takes OpenTelemetry traces and logs from the cluster's pods, on each node",
	Entries: map[string][]kustomization.Entry{"controllers": {
		{List: "components", Value: "../../autark8s/controllers/alloy/signals/traces", Comment: "The OpenTelemetry intake: any pod may send its traces to the node's Alloy."},
	}},
}
