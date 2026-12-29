# Decisions

## Scope and ownership (2026-12-29 narrowing)

### `cluster sync` only writes `CLUSTER_ISSUER`; `autark8s check` owns all `Certificate` and `default_issuer` refusals

- **Decided (Ahmed & Stacey, 2026-12-29):** `cluster sync` (`entail`) computes `CLUSTER_ISSUER` from `topology/clusters/<cluster>.yaml` alone (`certificates.default_issuer` when set, else the sole entry in `certificates.issuers`, else omitted) and neither walks kustomizations nor refuses `Certificate`s. `autark8s check` (`certificate-issuers.sh`, running real `kustomize build` + `cluster_substitute`) does all `Certificate` and `default_issuer` validation.
- **Reverses:** The earlier decision in #1786 (`09ee7ac9`) to run an offline Go Kustomize overlay/patch walker in `cluster sync` and to auto-discover a cluster's sole adopter-defined `ClusterIssuer` without `default_issuer`.
- **Why:** Apps reach a cluster by a Git push rather than `cluster sync`, so `autark8s check` before push and in CI is early enough; maintaining a second Kustomize reader in Go duplicates one rule in two places (against `design/plans/cli-project-rules`) and accounted for over half of the iteration's code and edge cases. An operator who skips `autark8s check` learns of a missing issuer when cert-manager does not issue the certificate.
- **Rejected:** Duplicating Kustomize resource/patch evaluation in Go inside `cluster sync`; running `platform.Compose` + `kustomize` inside `cluster sync` (pulls OCI artifacts during offline `--files-only` runs and reads stale pre-sync files on disk).

### `certificates.default_issuer` may name an adopter-made `ClusterIssuer`, and is required when no single `certificates.issuers` entry applies

- **Decided (Ahmed & Stacey, 2026-12-29):** A cluster with one entry in `certificates.issuers` and no `default_issuer` uses that entry; a cluster with several issuers, or whose chosen issuer is an adopter-made `ClusterIssuer` manifest in `kubernetes/<cluster>/`, sets `certificates.default_issuer: <name>` (with `issuers: []` when no topology-rendered issuer is used). Omitting `default_issuer` when `CLUSTER_ISSUER` cannot be inferred is allowed unless an unpatched `Certificate` uses `${CLUSTER_ISSUER}`.
- **Reverses:** Automatic discovery of a sole adopter-made `ClusterIssuer` when `default_issuer` is omitted (`#1786` `design-2` widening).
- **Why:** Keeps `cluster sync`'s `CLUSTER_ISSUER` derivation a pure function of `topology/clusters/<cluster>.yaml` with zero filesystem kustomization traversal, while still letting an adopter with a hand-written cert-manager `ca:` or `vault:` `ClusterIssuer` name it in one line (`default_issuer`) instead of patching every shipped app.
- **Rejected:** Auto-discovering adopter-made `ClusterIssuer`s without `default_issuer` (requires `entail` to walk kustomizations on every sync); picking the first entry in `certificates.issuers` (alphabetical sorting would silently switch apps when adding `company-ca`); per-app topology settings.

### Per-cluster `substitution` check split to its own bug-fix pull request

- **Decided (Ahmed & Stacey, 2026-12-29):** Fixing `cli/internal/check/home/check.d/substitution.sh` so a variable defined only in one cluster's `cluster-vars.yaml` is not accepted in another cluster moves to its own small pull request outside #1714 / #1846.
- **Reverses:** Bundling the `substitution.sh` bug fix into #1714 (#1786 `decisions.md`).
- **Why:** Cross-cluster variable leakage in `substitution.sh` is an existing bug independent of certificate issuers; `certificate-issuers.sh` already enforces `CLUSTER_ISSUER` per cluster, and `docs/contributing/changes.md` keeps fixes separate from features.

## Migration and manifest delivery

### `autark8s update` keeps every running app on `letsencrypt-dns01` and updates `cluster-vars.yaml`

- **Decided (Ahmed & Stacey, 2026-12-28 & 2026-12-29):** Upgrading to `v0.3.0` changes no running app's issuer and leaves `autark8s check` passing immediately after `autark8s update`.
- **Why:** Existing `v0.1` and `v0.2` clusters running shipped apps took their certificates from `letsencrypt-dns01`, whether rendered from `autark8s.yaml` or written by hand.
- **Rejected:** Letting a single seeded issuer like `[selfsigned]` silently override a hand-written `ClusterIssuer/letsencrypt-dns01`, or requiring manual edits and `cluster sync` runs after `autark8s update`.

### Plain YAML scan in `autark8s update` for hand-written `ClusterIssuer/letsencrypt-dns01`

- **Decided (Ahmed, Stacey & lead, 2026-12-29):** `ClusterCertificateIssuers` detects a hand-written `ClusterIssuer/letsencrypt-dns01` by scanning YAML files under `kubernetes/<cluster>/` (leaving out `generated/` folders) for a document with `kind: ClusterIssuer` and `metadata.name: letsencrypt-dns01` (writing `default_issuer: letsencrypt-dns01` whenever `letsencrypt-dns01` is not the cluster's sole entry in `certificates.issuers`, and updating `CLUSTER_ISSUER` in place in `cluster-vars.yaml`).
- **Why:** Avoids building a Kustomize graph/prefix walker in Go for a one-time migration step, and scoping to `kubernetes/<cluster>/` (since `kubernetes/settings/` reconciles in `flux-system` before `cert-manager` CRDs exist) avoids false matches onto unrelated `[selfsigned]` clusters. If an unused file inside `kubernetes/<cluster>/` triggers a false match, `autark8s check` refuses `default_issuer` and names the line; names constructed via Kustomize `namePrefix`/`nameSuffix` are accepted as not matched.
- **Rejected:** Following Kustomize `resources`, `components`, `namePrefix`, and `nameSuffix` in Go inside `autark8s update`; scanning shared folders outside `kubernetes/<cluster>/` (risks false matches onto `[selfsigned]` clusters like `ci`).

### `CLUSTER_ISSUER` in `kubernetes/<cluster>/cluster-vars.yaml`

- **Decided (Ahmed, 2026-12-29):** `entail` writes the cluster's resolved default issuer to `kubernetes/<cluster>/cluster-vars.yaml` as `CLUSTER_ISSUER` (`omitempty` when unresolved), refuses `CLUSTER_ISSUER` in `kubernetes/settings/dns-vars.yaml`, and the shipped apps (`forgejo`, `lgtm`, `radar`) set `spec.issuerRef.name: ${CLUSTER_ISSUER}`.
- **Why:** Flux's `apps` Kustomization already substitutes from `cluster-vars`, Kustomize overrides on `spec.issuerRef` run before Flux `postBuild` and win over `${CLUSTER_ISSUER}`, and `CLUSTER_ISSUER` names the exact Kubernetes kind (`ClusterIssuer`) without noise on single-issuer clusters.
- **Rejected:** `CERTIFICATE_ISSUER`, `DEFAULT_CLUSTER_ISSUER`, and generating Kustomize patches in `apps/`.
