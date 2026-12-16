// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import (
	"fmt"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

var openBao = Component{
	Name:     "infra:openbao",
	Summary:  "OpenBao: a secret store on Raft, unsealed through KMIP, with daily snapshots and its alerts",
	Requires: requireDataDisks,
	Needs:    []string{"infra:external-secrets"},
	Starters: []Starter{{From: "openbao", To: "controllers/openbao"}},
	Entries: map[string][]kustomization.Entry{
		"controllers": {{List: "resources", Value: "openbao"}},
		"configs":     {{List: "resources", Value: "../../autark8s/configs/openbao"}},
	},
	Secrets: []Secret{
		{File: "kubernetes/%s/controllers/openbao/openbao-kmip.sops.yaml", Name: "openbao/openbao-kmip", Keys: "client.crt client.key"},
		{File: "kubernetes/%s/controllers/openbao/openbao-oidc.sops.yaml", Name: "openbao/openbao-oidc", Keys: "client-secret"},
		{File: "kubernetes/%s/controllers/openbao/openbao-snapshot-s3.sops.yaml", Name: "openbao/openbao-snapshot-s3", Keys: "access-key-id secret-access-key"},
	},
	Changes: []Change{
		{File: "kubernetes/%s/controllers/openbao/cluster.yaml", What: "your KMS endpoint and key id, and the snapshots' object store and bucket"},
		{File: "kubernetes/%s/controllers/openbao/egress.yaml", What: "the same two hosts"},
		{File: "kubernetes/settings/operator-oidc-vars.yaml", What: "OpenBao's client ID at your OpenID Connect provider"},
	},
}

func requireDataDisks(root, cluster string) error {
	c, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return err
	}
	if !c.HasDataDisks {
		return fmt.Errorf("no node of %s has a data disk: give one `data_disks` in topology/clusters/%s.yaml first", cluster, cluster)
	}
	return nil
}
