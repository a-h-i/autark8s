# Decisions

## Cluster topology and default issuer

### Optional `certificates.default_issuer` across `certificates.issuers` and reached cluster `ClusterIssuer`s

- **Decided (Ahmed & Stacey, 2026-12-28; widened after plan review `design-2`, pending maintainer yes):** A cluster whose available `ClusterIssuer` set (`certificates.issuers` plus adopter-defined `kind: ClusterIssuer` manifests reached by the cluster's kustomizations outside `configs/generated/clusterissuers.yaml`) has one entry uses that issuer automatically; a cluster with several names `certificates.default_issuer: <name>` from that available set; omitting `default_issuer` with several issuers (or running zero issuers) is allowed unless an unpatched `Certificate` needs `${CLUSTER_ISSUER}`.
- **Why:** Single-issuer clusters (including a cluster whose sole issuer is an adopter-defined cert-manager `ca:` or `vault:` `ClusterIssuer`) need no extra setting, `autark8s cluster add` can keep seeding all declared ACME issuers without guessing a default, and apps on multi-issuer clusters never silently switch issuer when another issuer is added.
- **Rejected:** Restricting `default_issuer` and automatic resolution to `certificates.issuers` alone (breaks `v0.2` upgrades or `v0.3` clusters whose `ClusterIssuer` is a non-ACME manifest in `kubernetes/<cluster>/`, or silently switches a `selfsigned` + custom `ClusterIssuer/letsencrypt-dns01` cluster to `selfsigned`); picking the first entry in `certificates.issuers` (alphabetical sorting would silently move apps when adding `company-ca`); per-app issuer settings in topology (Kustomize patches handle per-app overrides).

### `autark8s update` preserves `letsencrypt-dns01` on multi-issuer clusters and updates `cluster-vars.yaml`

- **Decided (Ahmed & Stacey, 2026-12-28):** When `autark8s update` to `v0.3.0` finds 2 or more available `ClusterIssuer`s on a cluster (across seeded `certificates.issuers` and reached adopter-defined `ClusterIssuer`s) and `letsencrypt-dns01` is among them, it writes `default_issuer: letsencrypt-dns01`, and updates `CLUSTER_ISSUER` in place in `kubernetes/<cluster>/cluster-vars.yaml` for every cluster that has one.
- **Why:** Existing `v0.2` clusters running shipped apps took their certificates from `letsencrypt-dns01`, so upgrading to `v0.3.0` changes no running app's issuer and leaves `autark8s check` and `cluster sync --files-only` clean immediately after `autark8s update`.
- **Rejected:** Requiring upgraded multi-issuer clusters to edit `topology/clusters/<cluster>.yaml` and re-run `cluster sync` by hand after `autark8s update`.

## Substitution and manifest delivery

### `CLUSTER_ISSUER` in `kubernetes/<cluster>/cluster-vars.yaml`

- **Decided (lead, 2026-12-28, pending plan approval):** `entail` writes the cluster's resolved default issuer to `kubernetes/<cluster>/cluster-vars.yaml` as `CLUSTER_ISSUER` (`omitempty` when unresolved), refuses `CLUSTER_ISSUER` in `kubernetes/settings/dns-vars.yaml` (outside `HandSetDNSVars`), and the shipped apps (`forgejo`, `lgtm`, `radar`) set `spec.issuerRef.name: ${CLUSTER_ISSUER}`.
- **Why:** Flux's `apps` Kustomization already substitutes from `cluster-vars`, Kustomize overrides on `spec.issuerRef` run before Flux `postBuild` and win over `${CLUSTER_ISSUER}`, and `CLUSTER_ISSUER` names the exact Kubernetes kind (`ClusterIssuer`) without noise on single-issuer clusters.
- **Rejected:** `CERTIFICATE_ISSUER` (does not convey that the target must be a cluster-scoped `ClusterIssuer`), `DEFAULT_CLUSTER_ISSUER` (adds `DEFAULT_` noise when 1-issuer clusters never write `default_issuer`), and generating Kustomize patches in `apps/` (scatters generated files into `apps/` where `cluster sync` generates none today).

## Validation in `cluster sync` and `autark8s check`

### Hard error on missing `ClusterIssuer`, with conservative offline `cluster sync` and full `kustomize` in `autark8s check`

- **Decided (Ahmed & Stacey, 2026-12-28; scoped in plan review `design-1`/`cut-1`/`cut-2`):** Both `autark8s cluster sync` (dry run, `--apply`, `--files-only`, `--check`) and `autark8s check` (`certificate-issuers`) fail (not warn) when any cluster-scoped `Certificate` (`kind: ClusterIssuer`, `group: ""` or `"cert-manager.io"`) needs an unresolved `${CLUSTER_ISSUER}` or names a `ClusterIssuer` not in the cluster's available set. `observability`, `cluster signal`, and `cluster add` do not run `Certificate` validation, and `cluster sync` defers to `certificate-issuers` when an overlay uses Kustomize `components` or `replacements` that its offline walker does not evaluate, so `sync` never refuses what `check` accepts.
- **Why:** A missing `ClusterIssuer` fails silently in the cluster until issuance or renewal fails; scoping offline validation to `cluster sync` keeps unrelated commands unblocked and prevents false refusals in `cluster-files` on advanced Kustomize overlays while `certificate-issuers` evaluates the full `kustomize build`.
- **Rejected:** Warning only (misses the silent breakage `#1714` exists to prevent); counting `configs/generated/clusterissuers.yaml` on disk as an adopter-defined issuer (hides missing-issuer bugs before `sync` overwrites `clusterissuers.yaml`); running `Certificate` validation inside `entail.ForIngest` (blocks `observability set` across the whole project on one cluster's app mistake).

### Per-cluster `substitution` check

- **Decided (Stacey, 2026-12-28):** `cli/internal/check/home/check.d/substitution.sh` builds each cluster's known `${...}` variables from `kubernetes/<cluster>/cluster-vars.yaml` plus `kubernetes/settings/{,generated/}*-vars.yaml`, rather than unioning `kubernetes/*/cluster-vars.yaml` across all clusters.
- **Why:** A variable like `CLUSTER_ISSUER` (or `ACME_EMAIL`) present on `production` must not make `substitution` pass on another cluster whose `cluster-vars.yaml` omits it.
- **Rejected:** Keeping the cross-cluster union in `substitution.sh` (hides missing per-cluster variables whenever at least one other cluster in the project sets them).
