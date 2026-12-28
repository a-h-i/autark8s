# Design

Status: draft

Outline: [outline.md](outline.md). Decisions: [decisions.md](decisions.md). Verified codebase facts: [findings.md](findings.md).

## Goals

- Shipped apps (`forgejo`, `lgtm`, `radar`) take their `Certificate`s from the `ClusterIssuer` their cluster selects, with no manual `issuerRef` patch on single-issuer clusters or clusters naming `certificates.default_issuer`.
- An adopter's Kustomize patch on an app's `spec.issuerRef` overrides the cluster's default issuer without touching other apps on that cluster.
- `autark8s cluster sync` and `autark8s check` refuse any cluster-scoped `Certificate` (shipped or adopter-written) that needs an unchosen default issuer or names a `ClusterIssuer` the cluster does not run, while counting waiting ACME issuers and adopter-defined `ClusterIssuer`s in the cluster's folder.
- Projects on `v0.1` and `v0.2` upgrading to `v0.3.0` via `autark8s update` keep their existing issuer on every running app with no manual edit and pass `autark8s check` immediately after the update.

## Architecture

```mermaid
flowchart LR
  topo["topology/clusters/&lt;cluster&gt;.yaml<br/>certificates.issuers<br/>certificates.default_issuer (optional)"]
  own["kubernetes/&lt;cluster&gt;/<br/>adopter overlays, patches &amp;<br/>custom ClusterIssuers"]
  sync["autark8s cluster sync<br/>(entail, offline Go)"]
  vars["kubernetes/&lt;cluster&gt;/cluster-vars.yaml<br/>CLUSTER_ISSUER (when resolved)"]
  apps["kubernetes/apps/{forgejo,lgtm,radar}<br/>issuerRef.name: ${CLUSTER_ISSUER}"]
  check["autark8s check<br/>cluster-files, substitution (per cluster),<br/>certificate-issuers (kustomize + envsubst)"]

  topo --> sync & check
  own --> sync & check
  sync -->|"writes"| vars
  vars -->|"Flux postBuild"| apps
  apps --> check
```

1. **Stating and resolving a cluster's default issuer (`topology` and schema):**
   - `cluster.schema.json` and `cli/internal/topology` accept optional `certificates.default_issuer` (a lower-case DNS-1123 label) alongside `certificates.issuers`.
   - When `default_issuer` is set, it must appear in that cluster's `certificates.issuers`; naming an issuer the cluster does not list (including when `issuers: []`) is refused where the topology file is read.
   - A cluster's resolved default issuer is:
     - the sole entry when `certificates.issuers` has length 1 (`default_issuer` optional);
     - `certificates.default_issuer` when `certificates.issuers` has length 2 or more and `default_issuer` is set;
     - empty (unresolved) when `certificates` is omitted, `issuers` is `[]`, or `issuers` has length 2 or more without `default_issuer`.
   - `autark8s cluster add` keeps seeding `certificates.issuers` with all declared ACME issuers and omits `default_issuer`; new clusters have no apps yet, so multi-issuer `cluster add` continues working without forcing an upfront choice.

2. **Passing the issuer to the apps (`cluster-vars.yaml` and `kubernetes/apps/`):**
   - `cluster sync` writes `CLUSTER_ISSUER: <name>` to `kubernetes/<cluster>/cluster-vars.yaml` whenever the cluster has a resolved default issuer, and omits `CLUSTER_ISSUER` when unresolved.
   - **Costly choice — the variable name in `cluster-vars.yaml`:** `CLUSTER_ISSUER`. It sits directly under `kind: ClusterIssuer` in manifests (`name: ${CLUSTER_ISSUER}`), matches `CLUSTER_NAME` in `cluster-vars.yaml`, and avoids ambiguity with `OIDC_ISSUER_URL`. _Turned down:_ `CERTIFICATE_ISSUER` (hides that the target must be a cluster-scoped `ClusterIssuer`, since one variable serves multiple app namespaces) and `DEFAULT_CLUSTER_ISSUER` (`DEFAULT_` is noise on single-issuer clusters where `default_issuer` is never written).
   - Setting `CLUSTER_ISSUER` by hand in `kubernetes/settings/dns-vars.yaml` is refused alongside `DNS_DOMAIN` and `ACME_EMAIL`, because Flux's `apps` layer substitutes from `dns-vars` after `cluster-vars` and a leftover key there would silently shadow `cluster-vars.yaml`.
   - The four `Certificate` manifests in `kubernetes/apps/forgejo/certificate.yaml`, `kubernetes/apps/lgtm/certificates.yaml`, and `kubernetes/apps/radar/certificate.yaml` set `spec.issuerRef.name: ${CLUSTER_ISSUER}` (keeping `kind: ClusterIssuer`). Kustomize patches run before Flux `postBuild`, so an adopter's patch replacing `spec.issuerRef.name` (or switching `kind: Issuer`) replaces `${CLUSTER_ISSUER}` before substitution and still wins.

3. **Validating `Certificate` issuers in both `cluster sync` and `autark8s check`:**
   - **Costly choice — validating in both offline `entail` and composed `autark8s check`:**
     - `entail` runs during `cluster sync` (dry run, `--apply`, `--files-only`, `--check`), `cluster signal`, and `observability`, before `cluster-vars.yaml` and `configs/generated/clusterissuers.yaml` are written to disk and without pulling the platform OCI artifact (`kubernetes/autark8s/` is absent on disk in an adopter's repository). `entail` inspects the cluster's overlays (`controllers`, `configs`, `apps`, excluding `generated/`), seeds the platform's known `Certificate`s for any `autark8s/apps/*` part the overlay reaches (held in lockstep with `kubernetes/**` by a Go unit test, following `alloy_test.go`), applies local strategic-merge and JSON-6902 `issuerRef` / deletion patches, substitutes `${...}` against the _planned_ `cluster-vars` and `kubernetes/settings/{,generated/}*-vars.yaml`, and refuses before any DNS call, file write, or OpenTofu run.
     - `autark8s check` lays out `$CHECK_TREES/<cluster>` with `platform.Compose`. A new `certificate-issuers` check runs `kustomize build` on each Flux cluster's layers (`kubernetes/<cluster>` and `controllers`, `configs`, `apps`) and evaluates `Certificate`s before and after `cluster_substitute`, catching Kustomize `components`, `replacements`, selector patches, and Flux clusters without a topology file.
     - _Turned down:_ running `platform.Compose` + `kustomize` inside `entail` (breaks offline syncs and unit tests with OCI pulls, and reads stale pre-sync files on disk); validating only in `entail` (misses Kustomize `replacements`/`components` and topology-less Flux clusters); validating only in `autark8s check` (violates the outline's requirement that `sync` also refuses before anything reaches the cluster).
   - **Which `ClusterIssuer`s count as available on a cluster:**
     - Every entry in `topology/clusters/<cluster>.yaml`'s `certificates.issuers` (when the topology file exists), **including ACME issuers still waiting for their DNS writer file**; plus
     - Every `kind: ClusterIssuer` defined by the adopter's own manifests in `kubernetes/<cluster>/` outside autark8s-generated `configs/generated/clusterissuers.yaml`. Stale `ClusterIssuer`s in an unsynced `configs/generated/clusterissuers.yaml` never count as available once removed from `topology/clusters/<cluster>.yaml`.
     - On a Flux cluster with no `topology/clusters/<cluster>.yaml`, the available set is every `kind: ClusterIssuer` built by that cluster's layers.
   - **Which `Certificate`s are checked:** `cert-manager.io/v1` `Certificate`s whose effective `spec.issuerRef.kind` is `"ClusterIssuer"` and `spec.issuerRef.group` is empty or `"cert-manager.io"`. Omitted `kind` or `kind: Issuer` (namespace-scoped `Issuer`s, as used by `trust-manager`, `cloudnative-pg`, and `topolvm`) and external issuer groups are ignored.
   - **Refusal messages:**
     - Unpatched `${CLUSTER_ISSUER}` when `issuers` has 2+ entries and no `default_issuer`: names the `Certificate` and instructs setting `certificates.default_issuer` in `topology/clusters/<cluster>.yaml` (or patching `spec.issuerRef`).
     - Unpatched `${CLUSTER_ISSUER}` when the cluster runs 0 issuers: names the `Certificate` and instructs adding an issuer under `certificates.issuers` in `topology/clusters/<cluster>.yaml` (or patching `spec.issuerRef` to an adopter-defined issuer).
     - Explicit `ClusterIssuer` name not in the cluster's available set: names the `Certificate`, the missing `ClusterIssuer`, and the issuers the cluster runs.
   - **Per-cluster `substitution` check (`check.d/substitution.sh`):** computes known `${...}` keys per cluster from `kubernetes/<cluster>/cluster-vars.yaml` plus `kubernetes/settings/{,generated/}*-vars.yaml`, instead of unioning `kubernetes/*/cluster-vars.yaml` across all clusters.

4. **Migrating projects in `v0.3.0` (`autark8s update`):**
   - Extends `v0.3.0`'s `ClusterCertificateIssuers` step (`cli/internal/update/cluster_certificate_issuers.go`):
     - When seeding `certificates:` on a cluster that gets 2 or more issuers and `letsencrypt-dns01` is among them, also writes `default_issuer: letsencrypt-dns01`. Single-issuer clusters and multi-issuer clusters without `letsencrypt-dns01` omit `default_issuer`.
     - When `kubernetes/<cluster>/cluster-vars.yaml` exists (as written by `cluster sync`), updates it in `cluster sync`'s exact format to add `CLUSTER_ISSUER` when resolved (or omit it when unresolved), without invoking DNS drivers. Thus `autark8s check` and `cluster sync --files-only` produce zero diff immediately after `autark8s update`, and merging the update branch gives Flux `${CLUSTER_ISSUER}` alongside the `v0.3.0` platform artifact.

## Iterations

### 1. Shipped apps follow the cluster's certificate issuer

- **Outcome:** Any cluster running a single issuer (such as a private CA or `selfsigned`) or naming `certificates.default_issuer` among several runs shipped apps (`forgejo`, `lgtm`, `radar`) with zero `issuerRef` patches; `cluster sync` and `autark8s check` block missing or unchosen `ClusterIssuer` references; `autark8s update` migrates existing projects into `v0.3.0` cleanly. Resolves [#1714](https://github.com/a-h-i/autark8s/issues/1714); updates [#1707](https://github.com/a-h-i/autark8s/issues/1707).
- **Holds:** `certificates.default_issuer` in `cluster.schema.json` and `cli/internal/topology`; `CLUSTER_ISSUER` in `cluster-vars.yaml` (and `dns-vars.yaml` shadowing refusal); `${CLUSTER_ISSUER}` in `kubernetes/apps/{forgejo,lgtm,radar}`; `Certificate` `ClusterIssuer` validation in `cli/internal/entail` and `cli/internal/check/home/check.d/certificate-issuers.sh`; per-cluster `substitution.sh`; `v0.3.0` `ClusterCertificateIssuers` update step extension; updated `examples/reference`, `fixture-projects/{forgejo,small}`, `web-docs/flows.json`, `docs/{capabilities/dns-and-certificates,project/topology,project/dns,project/settings}.md`, `design/{dns,settings-and-configuration,ingress}.md`, `docs/releases/unreleased/shipped-apps-cluster-issuer.yaml`, and [#1707](https://github.com/a-h-i/autark8s/issues/1707).
- **Shown by:**
  - Live proof on `barn`'s `dev-platform` in an isolated namespace: a cluster configured with only a private ACME issuer (`company-ca` backed by the namespace's `step-ca` and `ca_roots`) adds `app:forgejo` with **zero** `issuerRef` patches, reconciles via Flux, and `Certificate/forgejo-tls` reaches `Ready=True` signed by `company-ca`.
  - Uncached two-way `mise run -f update-journey` (`v0.1.0 -> v0.3.0` via `v0.2` and one-shot `v0.2 -> v0.3.0`) passes with 0 differences against `tests/update-journey/make/v0.3.0`.
- **Watch:**
  - Never count stale `configs/generated/clusterissuers.yaml` on disk as an adopter-defined `ClusterIssuer` in either `entail` or `certificate-issuers.sh` (editing `issuers` from `[letsencrypt-dns01]` to `[selfsigned]` must fail before `sync` overwrites `clusterissuers.yaml` when an app asks for `letsencrypt-dns01`).
  - `kubernetes/autark8s/` does not exist in an adopter's repository on disk: `entail` must recognize `.../autark8s/apps/{forgejo,lgtm,radar}` without requiring `AUTARK8S_PLATFORM`, with a Go test locking that table against every `kind: Certificate` in `kubernetes/`.
  - `cert-manager.io/v1` defaults omitted `spec.issuerRef.kind` to namespace-scoped `Issuer`, not `ClusterIssuer`.
  - Embedded checks under `cli/internal/check/home/check.d/` run on macOS/BSD tools as well as Linux and must pass `mise run lint:embedded-check-tools` (no `rg`, `fd`, or GNU-only flags) and never mutate shared `$CHECK_TREES` directories in place.
  - Two existing tests change expectations for `v0.3.0` and belong in the PR's `merging.md` replacement table: `mise-tasks/tests/manage-clusters/dns-components` (its multi-issuer `observability` case runs `lgtm` and `radar`, so adding a second issuer now requires `default_issuer`) and `mise-tasks/tests/manage-projects/ingest-update-acceptance` (`ConfigMap/cluster-vars` gains `CLUSTER_ISSUER: letsencrypt-dns01` across the `v0.3.0` step, while test 8's single-issuer `ci.yaml` stays byte-for-byte unchanged).
  - Leave `docs/runbooks/{add-an-app,create-a-cluster,update-a-project}.md` and `docs/project/kubernetes.md` untouched because open pull requests already edit them.

## Calls made without the user

1. **Name the `cluster-vars.yaml` key `CLUSTER_ISSUER`** (omitted when the cluster has no resolved default issuer), and refuse `CLUSTER_ISSUER` in `kubernetes/settings/dns-vars.yaml` so Flux's `substituteFrom` order cannot shadow `cluster-vars.yaml`.
2. **Extend `v0.3.0`'s `ClusterCertificateIssuers` update step to also update `kubernetes/<cluster>/cluster-vars.yaml`** with `CLUSTER_ISSUER` when that file exists, so upgraded projects pass `autark8s check` and reconcile `v0.3.0`'s shipped apps on merge without needing an extra `cluster sync --files-only` first.
3. **Keep `autark8s cluster component add` free of issuer refusals:** adding an app component writes starter files before the operator edits topology or adds patches; `cluster sync` and `autark8s check` enforce issuer availability before anything reaches the cluster.
4. **Ignore non-`ClusterIssuer` references (`kind` omitted or `"Issuer"`, or `group` other than `""` / `"cert-manager.io"`):** namespace-scoped `Issuer`s and external issuer CRDs are outside `certificates.issuers`.

## Left to the builder

- Exact Go file/function layout inside `cli/internal/topology`, `cli/internal/entail`, and `cli/internal/update`.
- How `entail` applies local Kustomize overlay patches (`patches`, `patchesStrategicMerge`, JSON-6902 ops, `$patch: delete`) to `Certificate` objects, provided both shipped apps and adopter `Certificate`s/patches behave identically between `cluster sync` and `autark8s check`.
- Exact shell structure of `cli/internal/check/home/check.d/certificate-issuers.sh`.
