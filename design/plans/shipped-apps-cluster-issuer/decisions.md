# Decisions

## Cluster topology and default issuer

### Optional `certificates.default_issuer` on clusters with several issuers

- **Decided (Ahmed & Stacey, 2026-12-28):** A cluster with one entry in `certificates.issuers` uses that issuer automatically; a cluster with several names `certificates.default_issuer: <name>` (which must be in `certificates.issuers`); omitting `default_issuer` with several issuers (or listing zero issuers) is allowed unless an unpatched `Certificate` needs the cluster's default issuer.
- **Why:** Single-issuer clusters need no extra setting, `autark8s cluster add` can keep seeding all declared ACME issuers on a new cluster without guessing a default, and apps on multi-issuer clusters never silently switch issuer when a new issuer is added.
- **Rejected:** Picking the first entry in `certificates.issuers` (the list is sorted alphabetically, so adding `company-ca` beside `letsencrypt-dns01` would silently move every app to `company-ca`); per-app issuer settings in topology (a Kustomize patch on `spec.issuerRef` already handles the rare app that uses a different issuer).

### `autark8s update` preserves `letsencrypt-dns01` on multi-issuer clusters

- **Decided (Ahmed & Stacey, 2026-12-28):** When `autark8s update` to `v0.3.0` seeds `certificates.issuers` with several issuers and `letsencrypt-dns01` is among them, it sets `default_issuer: letsencrypt-dns01` (and writes `CLUSTER_ISSUER` into `kubernetes/<cluster>/cluster-vars.yaml` whenever a default issuer resolves).
- **Why:** Existing `v0.2` clusters running shipped apps took their certificates from `letsencrypt-dns01`, so upgrading to `v0.3.0` changes no running app's issuer and leaves `autark8s check` green immediately after `autark8s update`.
- **Rejected:** Requiring every upgraded multi-issuer cluster to edit `topology/clusters/<cluster>.yaml` and re-run `cluster sync` by hand after `autark8s update`.

## Substitution and manifest delivery

### `CLUSTER_ISSUER` in `kubernetes/<cluster>/cluster-vars.yaml`

- **Decided (lead, 2026-12-28, pending plan approval):** `cluster sync` writes the cluster's resolved default issuer to `kubernetes/<cluster>/cluster-vars.yaml` as `CLUSTER_ISSUER` (`omitempty` when unresolved), refuses `CLUSTER_ISSUER` in `kubernetes/settings/dns-vars.yaml`, and the shipped apps (`forgejo`, `lgtm`, `radar`) set `spec.issuerRef.name: ${CLUSTER_ISSUER}`.
- **Why:** Flux's `apps` Kustomization already substitutes from `cluster-vars`, Kustomize patches on `spec.issuerRef` run before Flux `postBuild` and naturally override `${CLUSTER_ISSUER}`, and `CLUSTER_ISSUER` names the exact Kubernetes kind (`ClusterIssuer`) without noise on single-issuer clusters.
- **Rejected:** `CERTIFICATE_ISSUER` (does not convey that the target must be a cluster-scoped `ClusterIssuer`), `DEFAULT_CLUSTER_ISSUER` (adds `DEFAULT_` noise when 1-issuer clusters never write `default_issuer`), and generating Kustomize patches in `apps/` (scatters generated files into `apps/` where `cluster sync` generates none today).

## Validation in `cluster sync` and `autark8s check`

### Hard error on missing `ClusterIssuer`, counting waiting ACME issuers and cluster-folder `ClusterIssuer`s

- **Decided (Ahmed & Stacey, 2026-12-28):** Both `autark8s cluster sync` and `autark8s check` fail (not warn) when any cluster-scoped `Certificate` (`kind: ClusterIssuer`, `group: ""` or `"cert-manager.io"`) needs an unresolved `${CLUSTER_ISSUER}` or names a `ClusterIssuer` not in `(topology certificates.issuers) ∪ (adopter-defined ClusterIssuers in kubernetes/<cluster>/ outside configs/generated/)`.
- **Why:** A missing `ClusterIssuer` fails silently in the cluster until certificate issuance or renewal fails weeks later; counting `topology/clusters/<cluster>.yaml` entries treats ACME issuers waiting for DNS writer files as chosen rather than missing, and counting non-generated `ClusterIssuer` manifests respects custom issuers committed to the repo while rejecting out-of-band manual `kubectl` issuers that a cluster rebuild would lose.
- **Rejected:** Warning only (misses the silent breakage `#1714` exists to prevent); counting `configs/generated/clusterissuers.yaml` on disk as an adopter-defined issuer (hides missing-issuer bugs after editing `topology/clusters/<cluster>.yaml` before `sync` overwrites `clusterissuers.yaml`).

### Per-cluster `substitution` check

- **Decided (Stacey, 2026-12-28):** `cli/internal/check/home/check.d/substitution.sh` builds each cluster's known `${...}` variables from `kubernetes/<cluster>/cluster-vars.yaml` plus `kubernetes/settings/{,generated/}*-vars.yaml`, rather than unioning `kubernetes/*/cluster-vars.yaml` across all clusters.
- **Why:** A variable like `CLUSTER_ISSUER` (or `ACME_EMAIL`) present on `production` must not make `substitution` pass on another cluster whose `cluster-vars.yaml` omits it.
- **Rejected:** Keeping the cross-cluster union in `substitution.sh` (hides missing per-cluster variables whenever at least one other cluster in the project sets them).
