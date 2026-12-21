# Iteration 5: a cluster's domain and ACME address are stated in `autark8s.yaml`

Status: built, in review.

Serves [outline.md](../outline.md): a cluster's DNS is stated. Tracker: [#868](https://github.com/a-h-i/autark8s/issues/868). Builds on iterations 2 and 4.

**The goal is one thing:** the domain a cluster's names are under is stated once, as `dns.infra.zone` in `autark8s.yaml`. The address Let's Encrypt writes to is stated beside it, as `dns.acme_email`. `cluster sync` writes `DNS_DOMAIN` and `ACME_EMAIL` from them, nobody sets either by hand, and a new project has no `dns-vars.yaml`.

## What holds today

- **The domain is stated twice.** `dns.infra.zone` gives the cluster's zone, grants, external-dns filter and solver, as `<cluster>.<dns.infra.zone>` (`cli/internal/dns/want.go`, `wantInfra`). `DNS_DOMAIN`, hand-set in `kubernetes/settings/dns-vars.yaml`, gives the names the manifests ask for: `grafana.<cluster>.<DNS_DOMAIN>`, `radar.<cluster>.<DNS_DOMAIN>`, Radar's OIDC redirect, v0.1's external-dns filter (`kubernetes/apps/lgtm/`, `kubernetes/apps/radar/`, `kubernetes/controllers/external-dns/instance/helmrelease.yaml`).
- **Nothing compares the two.** When they differ, the cluster asks for names in one domain and may write only in the other.
- **Sync already writes `cluster-vars.yaml`** for each cluster, with `CLUSTER_NAME` and `NODE_CIDR` (`cli/internal/entail/vars.go`, `clusterVars`).
- **The platform's layers substitute from `cluster-vars` first, then `dns-vars`** (`kubernetes/cluster/infrastructure.yaml`, `apps.yaml`): where both hold a key, `dns-vars` wins. A project's own layer substitutes from `cluster-vars` and `repo-vars` only (`cli/internal/project/kubernetes/autark8s.yaml.tmpl`), so its apps get no `DNS_DOMAIN` today.
- **`ACME_EMAIL` is hand-set in the same file,** and one manifest reads it: the DNS-01 issuer (`kubernetes/configs/letsencrypt-dns01/clusterissuer.yaml`), which both v0.1's entry and sync's rendered issuer build on.
- **The layers already take `azure-dns-vars` as optional** (`kubernetes/cluster/infrastructure.yaml`); `dns-vars` is required.
- **Three readers take `DNS_DOMAIN` as the fallback for the ingest address,** `https://observability.<DNS_DOMAIN>`: the CLI (`cli/internal/project/ingest.go`), `observability_remote_url` (`autark8s-tools/lib/lib.sh`), and the message of the hosts' Alloy role (`ansible/ansible_collections/autark8s/host/roles/alloy/tasks/main.yml`).
- **`dns.infra.zone` may be stated with no provider** (`cli/internal/project/dns.go`). Sync then makes nothing at a provider and prints the cluster's API record for the operator (`want.go`, `Manual`).
- **`fixture-projects/forgejo` and `examples/reference` state `dns.infra.zone`; `fixture-projects/small` does not.** All three set `DNS_DOMAIN` to the same domain.

## Done when

- `cluster sync <c>` writes `DNS_DOMAIN` into the cluster's `cluster-vars.yaml`, with the value of `dns.infra.zone`.
- `cluster sync <c>` writes `ACME_EMAIL` there too, with the value of `dns.acme_email`.
- A new project has no `kubernetes/settings/dns-vars.yaml`, and its `autark8s.yaml` asks for `dns.infra.zone` and `dns.acme_email`. The platform's layers build without a `dns-vars` ConfigMap.
- A cluster that has an ACME issuer, rendered by sync or listed from v0.1, and no `dns.acme_email` is refused by `check` and by sync, with the line to add. A cluster with only the self-signed issuer needs none.
- A project with a cluster and no `dns.infra.zone` is refused by `check` and by sync, with the line to add.
- A `dns-vars.yaml` that still sets `DNS_DOMAIN` or `ACME_EMAIL` is refused by `check` and by sync, with the line to remove.
- The ingest address falls back to `https://observability.<dns.infra.zone>` in all three readers.
- A project from v0.1 takes the release by stating the two values and removing them from `dns-vars.yaml`, which it keeps for `AWS_REGION`. Its clusters render the same names and the same issuer as before.
- The docs and the release note say so.

## Scenarios

1. **Sync writes the domain.** Given a project that states `dns.infra.zone: infra.example.com` and a cluster `a`. When the person runs `autark8s cluster sync a`. Then `kubernetes/a/cluster-vars.yaml` holds `DNS_DOMAIN: infra.example.com`, and the cluster's layers build with `grafana.a.infra.example.com`.
2. **A new project sets no domain by hand.** Given an empty folder. When the person runs `autark8s init`. Then there is no `kubernetes/settings/dns-vars.yaml`, the settings' `kustomization.yaml` does not list one, and the project passes `check`.
3. **A project without an infra zone is told what to state.** Given a project with a cluster and no `dns.infra.zone`. When the person runs `check` or `cluster sync <c>`. Then it fails, writes nothing, and its message names `dns.infra.zone` in `autark8s.yaml`.
4. **A leftover hand-set value is refused.** Given a project that states `dns.infra.zone` and whose `dns-vars.yaml` sets `DNS_DOMAIN`. When the person runs `check` or `cluster sync <c>`. Then it fails, and its message says to remove `DNS_DOMAIN` from `dns-vars.yaml`. The same for `ACME_EMAIL`.
5. **A cluster from v0.1 keeps its names and its DNS.** Given a project whose cluster lists v0.1's external-dns and DNS-01 entries, has a `dns.tf`, and states no `dns`. When the person adds `dns.infra.zone` and `dns.acme_email` with the old values and no provider, removes `DNS_DOMAIN` and `ACME_EMAIL` and keeps `AWS_REGION`, and runs `cluster sync <c>`. Then `dns.tf` and the OpenTofu state are untouched, no bridge is rendered, and the cluster's layers build to the same manifests as before, `cluster-vars.yaml` and `dns-vars.yaml` aside.
6. **The ingest address follows the infra zone.** Given a project with `dns.infra.zone: infra.example.com` and no `observability.base_remote_url`. Then the CLI, the hosts' inventory and `observability-vars.yaml` give `https://observability.infra.example.com`. With `observability.base_remote_url` set, they give that.
7. **A project's own apps can use the domain.** Given a project whose own layer has a manifest naming `${DNS_DOMAIN}`. When its layer builds. Then the name holds the infra zone.
8. **Sync writes the ACME address.** Given a project that states `dns.acme_email: admin@example.com` and a cluster whose DNS-01 issuer sync renders. When the person runs `cluster sync <c>`. Then `cluster-vars.yaml` holds `ACME_EMAIL: admin@example.com` and the issuer builds with it. Without `dns.acme_email`, sync and `check` fail and name the line to add.
9. **A self-signed cluster needs no ACME address.** Given a project with no `dns.acme_email` and a cluster with only `infra:cert-manager:selfsigned`. Then `check` and sync pass.

## Decisions

- **A. `dns.infra.zone` is the one statement, and sync writes `DNS_DOMAIN` from it.** (Ahmed, 2026-12-21.) Why: with stated `dns`, sync already knows the cluster's domain; a second hand-set copy can only disagree. Rejected: a check that the two agree (still two statements); a new top-level setting (a new name in every project, no gain).
- **B. The variable keeps its name, `DNS_DOMAIN`.** (Ahmed, 2026-12-21.) Why: adopters' own manifests name it. Rejected: `CLUSTER_DOMAIN` for the whole `<cluster>.<zone>`: cleaner, but every such manifest would change.
- **C. It goes into `cluster-vars.yaml`.** (Lead, 2026-12-21; approved with the plan.) Why: sync already writes that file per cluster, and every layer substitutes from it, the project's own included. Rejected: a generated `dns-vars.yaml` (it holds the hand-set `ACME_EMAIL`).
- **D. No fallback to a hand-set `DNS_DOMAIN`; a leftover one is refused.** (Lead, 2026-12-21; approved with the plan.) Why: `dns-vars` is substituted after `cluster-vars`, so a leftover would silently win. A refusal with the line to remove is one rule; a fallback is two sources and an order. Cost: every project from v0.1 edits two lines to take v0.2.0. Rejected: reordering `substituteFrom` (hides the leftover instead of removing it).
- **E. A project with a cluster must state `dns.infra.zone`.** (Lead, 2026-12-21; approved with the plan.) Why: the platform's apps name `<cluster>.<DNS_DOMAIN>` on every cluster. A zone with no provider is the form for a cluster whose DNS is made elsewhere.
- **F. `ACME_EMAIL` is stated as `dns.acme_email` and written the same way.** (Ahmed, 2026-12-21.) Why: with `DNS_DOMAIN` gone it was the only value left in `dns-vars.yaml` for a new project. The file leaves the starter; the layers take `dns-vars` as optional, as they do `azure-dns-vars`. Rejected: a top-level `acme.email` (the only ACME issuer is the DNS-01 one, whose solvers `dns` already states).
- **H. `AWS_REGION` stays in a v0.1 project's `dns-vars.yaml`** until v0.3.0: only v0.1's manifests read it.
- **I. The take-over starts only when `dns.infra.provider` is stated.** (Lead, 2026-12-21; review of #873, R-1.) Why: a project whose infra zone sits at a provider with no driver keeps `dns.tf` for it and still states app zones; taking `dns.tf` off then would leave the API record to nobody. Rejected: starting it on any app zone (leaves the infra zone and API record unmanaged).
- **G. `autark8s update` gets no step.** The release note carries the two edits.

## Not here

- Deleting v0.1's manifests and `AWS_REGION`: v0.3.0.
- Nested zones at two providers: #814.

## Known unknowns

- **Does stating `dns.infra.zone` alone start the move off `dns.tf`?** Answered, yes: sync printed "would take ci off dns.tf" and planned to remove its resources from the state, because the take-over ran whenever the cluster had any DNS to make, the operator's manual records included. It is now tied to `dns.infra.provider`: it runs only when that is stated (`cluster/takeover.go`, `readTakeover`, from `dns.Cluster.MakesInfra`). An app zone at a provider is not enough: sync does not make the API record then, so `dns.tf` keeps it. Sync adopts a zone and a record that exist, and marks an equal one, so app zones that `dns.tf` also made are not made twice.
- **`api_hostname` must be below `<cluster>.<dns.infra.zone>`** once the zone is stated (`wantInfra`). A v0.1 cluster whose API name is elsewhere would be refused. Not known whether any project has one; the only confirmed adopter's does not need checking by us, but the message must say what to do.
- **A project with hosts and no cluster** (`fixture-projects/small`) reads the ingest fallback and has no cluster to refuse. It states `dns.infra.zone` with no provider, or `observability.base_remote_url`; with neither, there is no ingest address, as today.

## Risks

- **This breaks every v0.1 project's update,** by four lines. The refusals in scenarios 3 and 4 are what makes the break loud instead of silent, so they are built first.
- **The change of file for one variable can leave a cluster with none** if a person removes `DNS_DOMAIN` and commits without running sync. The `cluster-files` check fails such a pull request, since `cluster-vars.yaml` is stale.
- **It overlaps open work:** the starter's `dns-vars.yaml` (iteration 4) and `docs/project/dns.md` (#811). It is built after both merge.

## Built

- **`cluster-vars.yaml`** holds `DNS_DOMAIN` from `dns.infra.zone` and, when stated, `ACME_EMAIL` from `dns.acme_email` (`cli/internal/entail/vars.go`, `domain.go`). The platform's layers take `dns-vars` as optional (`kubernetes/cluster/`).
- **Refusals,** in `entail.For`, so `cluster sync` and `check` (its `cluster-files` check runs `sync --check`) give them before anything is written: no `dns.infra.zone`, a `dns-vars.yaml` that sets `DNS_DOMAIN` or `ACME_EMAIL`, and a cluster with an ACME issuer (rendered by sync, or `letsencrypt-dns01` listed in its configs) and no `dns.acme_email`.
- **`dns.acme_email`** is read and checked beside `dns.infra` (`cli/internal/project/dns.go`) and is in the project schema.
- **The starter** has no `dns-vars.yaml`; its `autark8s.yaml` states placeholder values for both. `init` tells the person to change them.
- **The ingest fallback** is `https://observability.<dns.infra.zone>` in `project.IngestURL`, `observability_remote_url` and the Alloy role's message.
- **The take-over** needs `dns.infra.provider` (see the first known unknown); without it sync says in one line that `dns.tf` is left because no `dns.infra.provider` is stated. `api_hostname`'s refusal says what to do.
- **Moved:** `examples/reference`, `fixture-projects/forgejo` and `small` state both values, keep `AWS_REGION` in `dns-vars.yaml` (forgejo, small) or have no file (reference), and are re-rendered with sync. `small`'s API name moved under `infra.example.com`.
- **Pages:** `docs/capabilities/dns-and-certificates.md`, the quickstart, `docs/project/{settings,kubernetes,hosts}.md`, the observability pages, the runbooks, `design/ingress.md`, `design/settings-and-configuration.md`; the release note `domain-and-acme-address-in-autark8s-yaml.yaml`.
