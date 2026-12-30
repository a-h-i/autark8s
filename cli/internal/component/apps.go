// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var lgtm = Component{
	Name:    "app:lgtm",
	Summary: "LGTM: Mimir, Loki, Tempo, Grafana and Alertmanager, for the cluster that holds every cluster's signals",
	Starters: []Starter{
		{From: "lgtm", To: "apps/lgtm"},
		{From: "lgtm-monitoring", To: "configs/platform-monitoring/lgtm"},
	},
	Entries: map[string][]kustomization.Entry{
		"apps": {
			{List: "resources", Value: "lgtm"},
		},
		"configs/platform-monitoring": {
			{List: "resources", Value: "lgtm", Comment: "What only the cluster that runs LGTM holds: Watchdog, Mimir's alerts and the hosts'."},
		},
	},
	Secrets: []Secret{
		{File: "kubernetes/%s/apps/lgtm/observability-s3.sops.yaml", Name: "lgtm/observability-s3", Keys: "AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY"},
		{File: "kubernetes/%s/apps/lgtm/grafana-oidc.sops.yaml", Name: "lgtm/grafana-oidc", Keys: "client-secret"},
		{File: "kubernetes/%s/apps/lgtm/ingest-htpasswd.sops.yaml", Name: "lgtm/ingest-htpasswd", Keys: ".htpasswd"},
		{File: "kubernetes/%s/apps/lgtm/alertmanager-dead-mans-switch.sops.yaml", Name: "lgtm/alertmanager-dead-mans-switch", Keys: "url"},
	},
	Changes: []Change{
		{File: "kubernetes/%s/apps/lgtm/object-storage.yaml", What: "the object store's endpoint, region and three buckets; create the buckets first"},
		{File: "kubernetes/%s/apps/lgtm/object-storage-egress.yaml", What: "the same endpoint"},
		{File: "kubernetes/settings/operator-oidc-vars.yaml", What: "your OpenID Connect provider, and Grafana's client ID and endpoints at it"},
	},
}

var arcRunners = Component{
	Name:    "app:arc-runners",
	Summary: "GitHub Actions runner scale sets, a lite and a heavy one",
	Needs:   []string{"infra:actions-runner-controller"},
	Starters: []Starter{
		{From: "arc-runners", To: "apps/arc-runners"},
		{From: "arc-runners-monitoring", To: "configs/platform-monitoring/arc-runners"},
	},
	Entries: map[string][]kustomization.Entry{
		"apps": {
			{List: "resources", Value: "arc-runners"},
		},
		"configs/platform-monitoring": {
			{List: "patches", Value: "arc-runners/alloy-logs-stopped-patch.yaml", Target: &kustomization.Target{Kind: "PrometheusRule", Name: "alloy", Namespace: "monitoring"}},
			{List: "patches", Value: "arc-runners/pod-not-scheduled-patch.yaml", Target: &kustomization.Target{Kind: "PrometheusRule", Name: "pods", Namespace: "monitoring"}},
			{List: "patches", Value: "arc-runners/volume-filling-up-patch.yaml", Target: &kustomization.Target{Kind: "PrometheusRule", Name: "volumes", Namespace: "monitoring"}},
		},
	},
	Secrets: []Secret{
		{File: "kubernetes/%s/apps/arc-runners/arc-github-app.sops.yaml", Name: "arc-runners/arc-github-app", Keys: "github_app_id github_app_installation_id github_app_private_key"},
	},
	Changes: []Change{
		{File: "kubernetes/%s/apps/arc-runners/scale-set-patch.yaml", What: "githubConfigUrl: your organisation or repository"},
		{File: "kubernetes/%s/apps/arc-runners/{lite,heavy}/kustomization.yaml", What: "how many runners, and their memory and CPU, for your nodes"},
		{File: "topology/clusters/%s.yaml", What: "user_namespaces: true on the node pool the runners use"},
	},
}

var buildkit = Component{
	Name:     "app:buildkit",
	Summary:  "BuildKit: image builds for the runners, with a cache on a volume",
	Starters: []Starter{{From: "buildkit", To: "apps/buildkit"}},
	Entries: map[string][]kustomization.Entry{"apps": {
		{List: "resources", Value: "buildkit"},
	}},
	Changes: []Change{
		{File: "kubernetes/%s/apps/buildkit/kustomization.yaml", What: "the cache's volume size and the memory limit, for your node"},
		{File: "topology/clusters/%s.yaml", What: "user_namespaces: true on a worker pool, if none has it: https://autark8s.org/docs/latest/capabilities/ci-runners/#user-namespaces"},
	},
}

var zot = Component{
	Name:     "app:zot",
	Summary:  "Zot: a pull-through cache of the registries the cluster pulls from",
	Starters: []Starter{{From: "zot", To: "apps/zot"}},
	Entries: map[string][]kustomization.Entry{"apps": {
		{List: "resources", Value: "zot"},
	}},
	Secrets: []Secret{
		{File: "kubernetes/%s/apps/zot/zot-sync-credentials.sops.yaml", Name: "zot/zot-sync-credentials", Keys: "credentials.json"},
	},
	Changes: []Change{
		{File: "kubernetes/%s/apps/zot/helmrelease-patch.yaml", What: "the cache's volume size"},
		{File: "kubernetes/%s/apps/zot/registries-patch.yaml", What: "the registries it caches"},
	},
}

var radar = Component{
	Name:     "app:radar",
	Summary:  "Radar: a view of the cluster's resources and their health, behind single sign-on",
	Needs:    []string{"app:lgtm"},
	Starters: []Starter{{From: "radar", To: "apps/radar"}},
	Entries: map[string][]kustomization.Entry{"apps": {
		{List: "resources", Value: "radar"},
	}},
	Secrets: []Secret{
		{File: "kubernetes/%s/apps/radar/radar-oidc.sops.yaml", Name: "radar/radar-oidc", Keys: "client-secret"},
	},
	Changes: []Change{
		{File: "kubernetes/settings/operator-oidc-vars.yaml", What: "your OpenID Connect provider, and Radar's client ID at it"},
	},
}

var forgejo = Component{
	Name:     "app:forgejo",
	Summary:  "Forgejo: a git forge, with its Postgres database and the database's backups",
	Needs:    []string{"infra:cloudnative-pg", "infra:envoy-gateway", "infra:image-automation"},
	Starters: []Starter{{From: "forgejo", To: "apps/forgejo"}},
	Entries: map[string][]kustomization.Entry{"apps": {
		{List: "resources", Value: "forgejo"},
	}},
	Secrets: []Secret{
		{File: "kubernetes/%s/apps/forgejo/forgejo-admin.sops.yaml", Name: "forgejo/forgejo-admin", Keys: "username password"},
		{File: "kubernetes/%s/apps/forgejo/db-postgres/db-postgres-backup.sops.yaml", Name: "forgejo/db-postgres-backup", Keys: "access-key-id secret-access-key region"},
	},
	Changes: []Change{
		{File: "kubernetes/%s/apps/forgejo/hostname-patch.yaml", What: "the name Forgejo is served at, in place of git.example.com"},
		{File: "kubernetes/%s/apps/forgejo/kustomization.yaml", What: "the same name, in the listener's patch"},
		{File: "kubernetes/%s/apps/forgejo/db-postgres/objectstore.yaml", What: "the backups' bucket and its endpoint; create the bucket first"},
		{File: "kubernetes/%s/apps/forgejo/db-postgres/networkpolicy.yaml", What: "the same endpoint"},
	},
}
