# Iteration 5: a cluster's domain comes from the infra zone

Status: draft.

Serves [outline.md](../outline.md): a cluster's DNS is stated. Tracker: none yet. Builds on iterations 2 and 4.

**The goal is one thing:** the domain a cluster's names are under is stated once, as `dns.infra.zone` in `autark8s.yaml`. `cluster sync` writes `DNS_DOMAIN` from it, and nobody sets `DNS_DOMAIN` by hand.

## What holds today

- **The domain is stated twice.** `dns.infra.zone` gives the cluster's zone, grants, external-dns filter and solver, as `<cluster>.<dns.infra.zone>` (`cli/internal/dns/want.go`, `wantInfra`). `DNS_DOMAIN`, hand-set in `kubernetes/settings/dns-vars.yaml`, gives the names the manifests ask for: `grafana.<cluster>.<DNS_DOMAIN>`, `radar.<cluster>.<DNS_DOMAIN>`, Radar's OIDC redirect, v0.1's external-dns filter (`kubernetes/apps/lgtm/`, `kubernetes/apps/radar/`, `kubernetes/controllers/external-dns/instance/helmrelease.yaml`).
- **Nothing compares the two.** When they differ, the cluster asks for names in one domain and may write only in the other.
- **Sync already writes `cluster-vars.yaml`** for each cluster, with `CLUSTER_NAME` and `NODE_CIDR` (`cli/internal/entail/vars.go`, `clusterVars`).
- **The platform's layers substitute from `cluster-vars` first, then `dns-vars`** (`kubernetes/cluster/infrastructure.yaml`, `apps.yaml`): where both hold a key, `dns-vars` wins. A project's own layer substitutes from `cluster-vars` and `repo-vars` only (`cli/internal/project/kubernetes/autark8s.yaml.tmpl`), so its apps get no `DNS_DOMAIN` today.
- **Three readers take `DNS_DOMAIN` as the fallback for the ingest address,** `https://observability.<DNS_DOMAIN>`: the CLI (`cli/internal/project/ingest.go`), `observability_remote_url` (`autark8s-tools/lib/lib.sh`), and the message of the hosts' Alloy role (`ansible/ansible_collections/autark8s/host/roles/alloy/tasks/main.yml`).
- **`dns.infra.zone` may be stated with no provider** (`cli/internal/project/dns.go`). Sync then makes nothing at a provider and prints the cluster's API record for the operator (`want.go`, `Manual`).
- **`fixture-projects/forgejo` and `examples/reference` state `dns.infra.zone`; `fixture-projects/small` does not.** All three set `DNS_DOMAIN` to the same domain.

## Done when

- `cluster sync <c>` writes `DNS_DOMAIN` into the cluster's `cluster-vars.yaml`, with the value of `dns.infra.zone`.
- A new project's `dns-vars.yaml` holds no `DNS_DOMAIN`, and `autark8s.yaml` asks for `dns.infra.zone`.
- A project with a cluster and no `dns.infra.zone` is refused by `check` and by sync, with the line to add.
- A `dns-vars.yaml` that still sets `DNS_DOMAIN` is refused by `check` and by sync, with the line to remove.
- The ingest address falls back to `https://observability.<dns.infra.zone>` in all three readers.
- A project from v0.1 takes the release by adding one line and removing one, and its clusters render the same names as before.
- The docs and the release note say so.

## Scenarios

1. **Sync writes the domain.** Given a project that states `dns.infra.zone: infra.example.com` and a cluster `a`. When the person runs `autark8s cluster sync a`. Then `kubernetes/a/cluster-vars.yaml` holds `DNS_DOMAIN: infra.example.com`, and the cluster's layers build with `grafana.a.infra.example.com`.
2. **A new project sets no domain by hand.** Given an empty folder. When the person runs `autark8s init`. Then `kubernetes/settings/dns-vars.yaml` holds `ACME_EMAIL` and no `DNS_DOMAIN`.
3. **A project without an infra zone is told what to state.** Given a project with a cluster and no `dns.infra.zone`. When the person runs `check` or `cluster sync <c>`. Then it fails, writes nothing, and its message names `dns.infra.zone` in `autark8s.yaml`.
4. **A leftover `DNS_DOMAIN` is refused.** Given a project that states `dns.infra.zone` and whose `dns-vars.yaml` sets `DNS_DOMAIN`. When the person runs `check` or `cluster sync <c>`. Then it fails, and its message says to remove `DNS_DOMAIN` from `dns-vars.yaml`.
5. **A cluster from v0.1 keeps its names and its DNS.** Given a project whose cluster lists v0.1's external-dns and DNS-01 entries, has a `dns.tf`, and states no `dns`. When the person adds `dns.infra.zone` with the old `DNS_DOMAIN` value and no provider, removes `DNS_DOMAIN`, and runs `cluster sync <c>`. Then `dns.tf` and the OpenTofu state are untouched, no bridge is rendered, and the cluster's layers build to the same manifests as before, `cluster-vars.yaml` and `dns-vars.yaml` aside.
6. **The ingest address follows the infra zone.** Given a project with `dns.infra.zone: infra.example.com` and no `observability.base_remote_url`. Then the CLI, the hosts' inventory and `observability-vars.yaml` give `https://observability.infra.example.com`. With `observability.base_remote_url` set, they give that.
7. **A project's own apps can use the domain.** Given a project whose own layer has a manifest naming `${DNS_DOMAIN}`. When its layer builds. Then the name holds the infra zone.

## Decisions

- **A. `dns.infra.zone` is the one statement, and sync writes `DNS_DOMAIN` from it.** (Ahmed, 2026-12-21.) Why: with stated `dns`, sync already knows the cluster's domain; a second hand-set copy can only disagree. Rejected: a check that the two agree (still two statements); a new top-level setting (a new name in every project, no gain).
- **B. The variable keeps its name, `DNS_DOMAIN`.** (Ahmed, 2026-12-21.) Why: adopters' own manifests name it. Rejected: `CLUSTER_DOMAIN` for the whole `<cluster>.<zone>`: cleaner, but every such manifest would change.
- **C. It goes into `cluster-vars.yaml`.** (Lead, proposed.) Why: sync already writes that file per cluster, and every layer substitutes from it, the project's own included. Rejected: a generated `dns-vars.yaml` (it holds the hand-set `ACME_EMAIL`).
- **D. No fallback to a hand-set `DNS_DOMAIN`; a leftover one is refused.** (Lead, proposed.) Why: `dns-vars` is substituted after `cluster-vars`, so a leftover would silently win. A refusal with the line to remove is one rule; a fallback is two sources and an order. Cost: every project from v0.1 edits two lines to take v0.2.0. Rejected: reordering `substituteFrom` (hides the leftover instead of removing it).
- **E. A project with a cluster must state `dns.infra.zone`.** (Lead, proposed.) Why: the platform's apps name `<cluster>.<DNS_DOMAIN>` on every cluster. A zone with no provider is the form for a cluster whose DNS is made elsewhere.
- **F. `ACME_EMAIL` stays hand-set in `dns-vars.yaml`,** and `AWS_REGION` stays for v0.1's manifests until v0.3.0.
- **G. `autark8s update` gets no step.** The release note carries the two edits.

## Not here

- Deleting v0.1's manifests and `AWS_REGION`: v0.3.0.
- Stating `ACME_EMAIL` in `autark8s.yaml`.
- Nested zones at two providers: #814.

## Known unknowns

- **Does stating `dns.infra.zone` alone start the move off `dns.tf`?** Iteration 3 takes over a `dns.tf` "beside DNS that `autark8s.yaml` states". Scenario 5 must be shown before anything else is built. If sync takes over or refuses, the take-over is tied to a stated provider instead, and that is said in the report.
- **`api_hostname` must be below `<cluster>.<dns.infra.zone>`** once the zone is stated (`wantInfra`). A v0.1 cluster whose API name is elsewhere would be refused. Not known whether any project has one; the only confirmed adopter's does not need checking by us, but the message must say what to do.
- **A project with hosts and no cluster** (`fixture-projects/small`) reads the ingest fallback and has no cluster to refuse. It states `dns.infra.zone` with no provider, or `observability.base_remote_url`; with neither, there is no ingest address, as today.

## Risks

- **This breaks every v0.1 project's update,** by two lines. The refusals in scenarios 3 and 4 are what makes the break loud instead of silent, so they are built first.
- **The change of file for one variable can leave a cluster with none** if a person removes `DNS_DOMAIN` and commits without running sync. The `cluster-files` check fails such a pull request, since `cluster-vars.yaml` is stale.
- **It overlaps open work:** the starter's `dns-vars.yaml` (iteration 4) and `docs/project/dns.md` (#811). It is built after both merge.
