# Design

Status: approved 2026-12-29

Outline: [outline.md](outline.md). Decisions: [decisions.md](decisions.md). Verified codebase facts: [findings.md](findings.md).

## Goals

- Shipped apps (`forgejo`, `lgtm`, `radar`) take their `Certificate`s from the `ClusterIssuer` their cluster selects, with no manual `issuerRef` patch on clusters with one listed issuer or with `certificates.default_issuer`.
- An adopter's Kustomize override on an app's `spec.issuerRef` wins over the cluster's default issuer without touching other apps on that cluster.
- `autark8s check` refuses any cluster-scoped `Certificate` (shipped or adopter-written) that needs an unchosen default issuer or names a `ClusterIssuer` the cluster does not run, counting waiting ACME issuers and adopter-defined `ClusterIssuer`s built by `kustomize` while ignoring stale generated `configs/generated/clusterissuers.yaml`.
- Projects on `v0.1` and `v0.2` upgrading to `v0.3.0` via `autark8s update` keep every running app on `letsencrypt-dns01` (hand-written `ClusterIssuer/letsencrypt-dns01` included) and pass `autark8s check` immediately after the update.

## Architecture

```mermaid
flowchart LR
  topo["topology/clusters/&lt;cluster&gt;.yaml<br/>certificates.issuers<br/>certificates.default_issuer (optional)"]
  own["kubernetes/&lt;cluster&gt;/<br/>adopter overlays, patches &amp;<br/>custom ClusterIssuers"]
  sync["autark8s cluster sync (entail)<br/>writes CLUSTER_ISSUER only;<br/>no kustomize walk or Certificate refusal"]
  vars["kubernetes/&lt;cluster&gt;/cluster-vars.yaml<br/>CLUSTER_ISSUER (when resolved)"]
  apps["kubernetes/apps/{forgejo,lgtm,radar}<br/>issuerRef.name: ${CLUSTER_ISSUER}"]
  check["autark8s check (certificate-issuers)<br/>kustomize build + cluster_substitute:<br/>refuses missing or unchosen ClusterIssuers"]

  topo --> sync & check
  own --> check
  sync -->|"writes"| vars
  vars -->|"Flux postBuild"| apps
  vars --> check
  apps --> check
```

1. **Stating and resolving `CLUSTER_ISSUER` (`topology` and `entail`):**
   - `cluster.schema.json` and `cli/internal/topology` accept optional `certificates.default_issuer` (a lower-case DNS-1123 label) alongside required `certificates.issuers`.
   - `default_issuer` may name either an entry in `certificates.issuers` or a `ClusterIssuer` the adopter defines in the cluster's manifests (a cluster whose only issuer is adopter-made writes `certificates: { issuers: [], default_issuer: <name> }`). `topology` checks syntax only; `cluster sync` does not walk kustomizations and does not refuse `Certificate`s.
   - `entail` resolves `CLUSTER_ISSUER` from `topology/clusters/<cluster>.yaml` alone:
     - `certificates.default_issuer` when set (taking precedence even when `certificates.issuers` has 0 or 1 entry, so an adopter-made `ClusterIssuer` can override or stand alongside a single listed issuer such as `selfsigned`);
     - otherwise `certificates.issuers[0]` when `certificates.issuers` has length 1;
     - otherwise empty (omitted from `kubernetes/<cluster>/cluster-vars.yaml`).
   - `autark8s cluster add` keeps seeding `certificates.issuers` with all declared ACME issuers and omits `default_issuer`.

2. **Passing the issuer to the apps (`cluster-vars.yaml` and `kubernetes/apps/`):**
   - `entail` writes `CLUSTER_ISSUER: <name>` (`omitempty`) to `kubernetes/<cluster>/cluster-vars.yaml`.
   - **Costly choice — the variable name in `cluster-vars.yaml`:** `CLUSTER_ISSUER`, matching `kind: ClusterIssuer` right above `name: ${CLUSTER_ISSUER}` and `CLUSTER_NAME` (_turned down:_ `CERTIFICATE_ISSUER` and `DEFAULT_CLUSTER_ISSUER`).
   - Setting `CLUSTER_ISSUER` by hand in `kubernetes/settings/dns-vars.yaml` is refused (outside `HandSetDNSVars`, so `v0.3.0`'s legacy `dns.tf` gate is unaffected), because Flux's `apps` layer substitutes `dns-vars` after `cluster-vars`.
   - The four `Certificate` manifests in `kubernetes/apps/forgejo/certificate.yaml`, `kubernetes/apps/lgtm/certificates.yaml`, and `kubernetes/apps/radar/certificate.yaml` set `spec.issuerRef.name: ${CLUSTER_ISSUER}` (keeping `kind: ClusterIssuer`). Kustomize runs before Flux `postBuild`, so any adopter patch, `component`, or `replacements` rule on `spec.issuerRef` wins before substitution.

3. **Refusing missing or unchosen `ClusterIssuer`s in `autark8s check` (`check.d/certificate-issuers.sh`):**
   - **Costly choice — validating in `autark8s check` only, on real `kustomize build`:** apps reach a cluster by a Git push rather than `cluster sync`, so `autark8s check` (before push and in CI) catches every mistake without maintaining a second Kustomize evaluator in Go (aligning with `design/plans/cli-project-rules`). _Accepted cost:_ an operator who skips `autark8s check` and pushes sees the mistake when cert-manager does not issue the certificate.
   - **Available `ClusterIssuer` set for each Flux cluster `<c>`:**
     - When `topology/clusters/<c>.yaml` exists: `(certificates.issuers in topology/clusters/<c>.yaml, including ACME issuers waiting for DNS writer credentials) ∪ (ClusterIssuers built outside configs) ∪ (ClusterIssuers built in configs minus the names in autark8s-generated configs/generated/clusterissuers.yaml)`. Subtracting autark8s-generated `clusterissuers.yaml` prevents a stale generated file on disk from hiding a removed issuer before `sync` runs.
     - Without `topology/clusters/<c>.yaml`: every `kind: ClusterIssuer` built across the cluster's layers.
   - **What `certificate-issuers.sh` checks (read-only against `$CHECK_TREES/<c>`):**
     - `certificates.default_issuer` (when set in `topology/clusters/<c>.yaml`) belongs to `<c>`'s available `ClusterIssuer` set.
     - Every `cert-manager.io/v1` `Certificate` whose effective `spec.issuerRef.kind` is `"ClusterIssuer"` and `spec.issuerRef.group` is empty or `"cert-manager.io"` (ignoring omitted `kind`, `kind: Issuer`, and external issuer groups):
       - If pre-substitution `spec.issuerRef.name` is `${CLUSTER_ISSUER}` (with substitution not disabled) and `CLUSTER_ISSUER` is unset for `<c>`: refuses naming the `Certificate` and says what to add (`certificates.default_issuer` in `topology/clusters/<c>.yaml` when `<c>` already has available `ClusterIssuer`s, or an issuer under `certificates.issuers` / a custom `ClusterIssuer` with `default_issuer` when `<c>` has none).
       - If post-substitution `spec.issuerRef.name` is not in `<c>`'s available `ClusterIssuer` set: refuses naming the `Certificate`, the requested issuer, and the `ClusterIssuer`s `<c>` runs.

4. **Migrating projects in `v0.3.0` (`autark8s update`):**
   - Extends `v0.3.0`'s `ClusterCertificateIssuers` step (`cli/internal/update/cluster_certificate_issuers.go`):
     - Detects whether the cluster has a hand-written `kind: ClusterIssuer` named `letsencrypt-dns01` with a plain YAML read under `kubernetes/<cluster>/` (leaving out `generated/` folders) rather than walking Kustomize graphs. `kubernetes/settings/` reconciles in `flux-system` before `cert-manager` CRDs exist (so no `ClusterIssuer` can live there), and scoping to `kubernetes/<cluster>/` prevents a file in one cluster or a shared folder from false-matching onto a `[selfsigned]` cluster. If an unreferenced file inside `kubernetes/<cluster>/` matches, `autark8s check` safely refuses `default_issuer` and names the line; names constructed via Kustomize `namePrefix`/`nameSuffix` are intentionally not matched.
     - Writes `default_issuer: letsencrypt-dns01` under `certificates:` when `letsencrypt-dns01` is not the cluster's sole entry in `certificates.issuers` and either `letsencrypt-dns01` is among 2+ seeded `certificates.issuers` entries or that plain YAML read finds `ClusterIssuer/letsencrypt-dns01` (writing `issuers: []` when `certificates.issuers` has no entries, or keeping seeded entries such as `[selfsigned]` beside `default_issuer: letsencrypt-dns01`).
     - Single-issuer clusters without a separate hand-written `ClusterIssuer/letsencrypt-dns01` omit `default_issuer`.
     - For **every** cluster entry that has both `topology/clusters/<cluster>.yaml` and an autark8s-generated `kubernetes/<cluster>/cluster-vars.yaml` — before the early return for clusters without `configs/selfsigned-issuer`, and also when `certificates:` was already present — updates `CLUSTER_ISSUER` in place in `cluster-vars.yaml` so `autark8s check` and `cluster sync --files-only` pass with zero diff right after `autark8s update`.

## Iterations

### 1. Shipped apps follow the cluster's certificate issuer

- **Outcome:** Shipped apps (`forgejo`, `lgtm`, `radar`) use their cluster's `ClusterIssuer` with zero `issuerRef` patches; `autark8s check` refuses missing or unchosen `ClusterIssuer`s; `autark8s update` migrates existing projects into `v0.3.0` with no app changing issuer and `autark8s check` passing right away. Resolves [#1714](https://github.com/a-h-i/autark8s/issues/1714) and [#1846](https://github.com/a-h-i/autark8s/issues/1846); updates [#1707](https://github.com/a-h-i/autark8s/issues/1707).
- **Holds:** `certificates.default_issuer` in `cluster.schema.json`, `cli/internal/topology`, and `cli/internal/entail`; `CLUSTER_ISSUER` in `cluster-vars.yaml` (and `dns-vars.yaml` refusal); `${CLUSTER_ISSUER}` in `kubernetes/apps/{forgejo,lgtm,radar}`; `cli/internal/check/home/check.d/certificate-issuers.sh`; `v0.3.0` `ClusterCertificateIssuers` update step extension; updated `examples/reference`, `fixture-projects/{forgejo,small}`, `web-docs/flows.json`, `docs/{capabilities/dns-and-certificates,project/topology,project/dns,project/settings}.md`, `design/{dns,settings-and-configuration,ingress}.md`, `docs/releases/unreleased/shipped-apps-cluster-issuer.yaml`, and [#1707](https://github.com/a-h-i/autark8s/issues/1707).
- **Shown by:**
  - The 6 acceptance scenarios and live `barn` `autark8s-dev` proof in [iterations/1-shipped-apps-cluster-issuer-scenarios.md](iterations/1-shipped-apps-cluster-issuer-scenarios.md) (`company-ca` on `step-ca` + `app:forgejo` with zero `issuerRef` patches -> `Certificate/forgejo-tls` `Ready=True`).
  - Uncached `mise run -f update-journey` from `v0.1.0` along both upgrade routes passing with 0 differences against `tests/update-journey/make/v0.3.0`.
- **Watch:**
  - Precedence in `entail`: check `default_issuer` _before_ `len(certificates.issuers) == 1`, so `issuers: [selfsigned]` + `default_issuer: letsencrypt-dns01` resolves to `letsencrypt-dns01`.
  - Subtract autark8s-generated `configs/generated/clusterissuers.yaml` names in `certificate-issuers.sh` so an unsynced generated file on disk never masks a removed issuer; keep `$CHECK_TREES` read-only and pass `mise run lint:embedded-check-tools` (POSIX/BSD tools, no `rg` or `fd`).
  - `cert-manager.io/v1` defaults omitted `spec.issuerRef.kind` to namespace-scoped `Issuer`, not `ClusterIssuer`.
  - Builder unit/script edge tests to include (kept out of acceptance scenarios): see [findings.md](findings.md#builder-edge-test-list).
  - Existing tests changing expectations for `v0.3.0` (`merging.md` table): `mise-tasks/tests/manage-clusters/dns-components` (`observability` multi-issuer test sets `default_issuer: letsencrypt-dns01`), `mise-tasks/tests/manage-projects/ingest-update-acceptance` (`ConfigMap/cluster-vars` gains `CLUSTER_ISSUER: letsencrypt-dns01`, while test 8's `ci.yaml` stays byte-for-byte unchanged), and `cli/internal/update/cluster_certificate_issuers_test.go`.
  - Leave `docs/runbooks/{add-an-app,create-a-cluster,update-a-project}.md` and `docs/project/kubernetes.md` untouched while open PRs edit them (tracked on [#1707](https://github.com/a-h-i/autark8s/issues/1707)), and leave `check.d/substitution.sh`'s cross-cluster variable bug for its own separate bug-fix pull request.

## Calls made without the user

1. **`default_issuer` takes precedence over `len(certificates.issuers) == 1` in `entail`** so `issuers: [selfsigned]` paired with `default_issuer: letsencrypt-dns01` (or another adopter-made `ClusterIssuer`) resolves to `default_issuer`.
2. **`autark8s update` detects hand-written `ClusterIssuer/letsencrypt-dns01` with a plain YAML read under `kubernetes/<cluster>/`** (leaving out `generated/` folders), writing `default_issuer: letsencrypt-dns01` whenever `letsencrypt-dns01` is not the cluster's sole entry in `certificates.issuers` (approved 2026-12-29).
3. **Refuse hand-set `CLUSTER_ISSUER` in `kubernetes/settings/dns-vars.yaml`** (outside `HandSetDNSVars`) in `entail` and `certificate-issuers.sh`.
4. **Check only `cert-manager.io/v1` `Certificate`s with `spec.issuerRef.kind: ClusterIssuer` and `group: ""` or `"cert-manager.io"`** (`cert-manager.io/cluster-issuer` annotations and namespace `Issuer`s are out of scope).

## Left to the builder

- Exact Go file/function layout in `cli/internal/topology`, `cli/internal/entail`, and `cli/internal/update`.
- Exact shell structure of `cli/internal/check/home/check.d/certificate-issuers.sh`.
