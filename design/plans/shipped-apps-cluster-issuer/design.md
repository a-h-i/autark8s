# Design

Status: draft

Outline: [outline.md](outline.md). Decisions: [decisions.md](decisions.md). Verified codebase facts: [findings.md](findings.md).

## Goals

- Shipped apps (`forgejo`, `lgtm`, `radar`) take their `Certificate`s from the `ClusterIssuer` their cluster runs, with no manual `issuerRef` patch when the cluster runs one issuer or names `certificates.default_issuer`.
- An adopter's Kustomize override on an app's `spec.issuerRef` wins over the cluster's default issuer without touching other apps on that cluster, and `cluster sync` never refuses an override that `autark8s check` accepts.
- `autark8s cluster sync` and `autark8s check` refuse any cluster-scoped `Certificate` (shipped or adopter-written) that needs an unchosen default issuer or names a `ClusterIssuer` the cluster does not run, while counting waiting ACME issuers and adopter-defined `ClusterIssuer`s the cluster's kustomizations reach.
- Projects on `v0.1` and `v0.2` upgrading to `v0.3.0` via `autark8s update` keep their existing issuer on every running app (adopter-defined `ClusterIssuer/letsencrypt-dns01` included) with no manual edit and pass `autark8s check` immediately after the update.

## Architecture

```mermaid
flowchart LR
  topo["topology/clusters/&lt;cluster&gt;.yaml<br/>certificates.issuers<br/>certificates.default_issuer (optional)"]
  own["kustomizations of kubernetes/&lt;cluster&gt;/<br/>adopter overlays, patches &amp;<br/>reached ClusterIssuers"]
  entail["entail<br/>resolves CLUSTER_ISSUER from<br/>issuers U reached ClusterIssuers"]
  vars["kubernetes/&lt;cluster&gt;/cluster-vars.yaml<br/>CLUSTER_ISSUER (when resolved)"]
  sync["autark8s cluster sync<br/>checks Certificates before<br/>DNS, file writes or OpenTofu"]
  apps["kubernetes/apps/{forgejo,lgtm,radar}<br/>issuerRef.name: ${CLUSTER_ISSUER}"]
  check["autark8s check<br/>cluster-files, substitution (per cluster),<br/>certificate-issuers (kustomize + envsubst)"]

  topo --> entail & sync & check
  own --> entail & sync & check
  entail -->|"renders"| vars
  vars -->|"Flux postBuild"| apps
  apps --> check
```

1. **A cluster's `ClusterIssuer` set and its default issuer (`topology` and `entail`):**
   - `cluster.schema.json` and `cli/internal/topology` accept optional `certificates.default_issuer` (a lower-case DNS-1123 label) alongside required `certificates.issuers`.
   - A cluster's available `ClusterIssuer` set is the union of:
     - `topology/clusters/<cluster>.yaml`'s `certificates.issuers` (including ACME issuers still waiting for their DNS writer file); and
     - `kind: ClusterIssuer` manifests that the cluster's kustomizations (`kubernetes/<cluster>` and its `controllers`, `configs`, `apps` layers) reach outside autark8s-generated `configs/generated/clusterissuers.yaml` (so shared folders like `../../settings/` count when listed, unreferenced files in `kubernetes/<cluster>/` do not, and stale entries in an unsynced `configs/generated/clusterissuers.yaml` never count).
   - When `certificates.default_issuer` is set, it must belong to that cluster's available `ClusterIssuer` set (checked in `entail`, which sees both `certificates.issuers` and reached `ClusterIssuer` manifests, and in `certificate-issuers`; if the cluster's kustomizations use opaque `components` or `replacements` that `entail` does not expand, `entail` defers that membership check to `certificate-issuers`).
   - A cluster's resolved default issuer is:
     - `certificates.default_issuer` when set;
     - the sole entry when the cluster's available `ClusterIssuer` set has length 1 (covering both a single `certificates.issuers` entry and a cluster with `issuers: []` or no `certificates` block that defines one `ClusterIssuer` of its own, such as a cert-manager `ca:` or `vault:` issuer);
     - empty (unresolved) when the available set has 0 entries, or 2 or more entries without `default_issuer`.
   - `autark8s cluster add` keeps seeding `certificates.issuers` with all declared ACME issuers and omits `default_issuer`.

2. **Passing the issuer to the apps (`cluster-vars.yaml` and `kubernetes/apps/`):**
   - `entail` writes `CLUSTER_ISSUER: <name>` to `kubernetes/<cluster>/cluster-vars.yaml` whenever the cluster has a resolved default issuer, and omits `CLUSTER_ISSUER` when unresolved.
   - **Costly choice — the variable name in `cluster-vars.yaml`:** `CLUSTER_ISSUER`. It sits directly under `kind: ClusterIssuer` in manifests (`name: ${CLUSTER_ISSUER}`), matches `CLUSTER_NAME` in `cluster-vars.yaml`, and avoids ambiguity with `OIDC_ISSUER_URL`. _Turned down:_ `CERTIFICATE_ISSUER` (hides that the target must be a cluster-scoped `ClusterIssuer`, since one variable serves multiple app namespaces) and `DEFAULT_CLUSTER_ISSUER` (`DEFAULT_` is noise on single-issuer clusters where `default_issuer` is never written).
   - Setting `CLUSTER_ISSUER` by hand in `kubernetes/settings/dns-vars.yaml` is refused in `entail`'s domain reader with its own message pointing to `certificates` in `topology/clusters/<cluster>.yaml` (kept separate from `HandSetDNSVars` so `v0.3.0`'s legacy `dns.tf` gate does not treat it as a `v0.1` variable), because Flux's `apps` layer substitutes from `dns-vars` after `cluster-vars`.
   - The four `Certificate` manifests in `kubernetes/apps/forgejo/certificate.yaml`, `kubernetes/apps/lgtm/certificates.yaml`, and `kubernetes/apps/radar/certificate.yaml` set `spec.issuerRef.name: ${CLUSTER_ISSUER}` (keeping `kind: ClusterIssuer`). Kustomize runs before Flux `postBuild`, so an adopter's patch or replacement on `spec.issuerRef` wins before substitution.

3. **Validating `Certificate` issuers in `cluster sync` and `autark8s check`:**
   - **Where validation runs:** `cluster sync` (dry run, `--apply`, `--files-only`, and `--check`, which `cluster-files` runs) and `autark8s check` (`certificate-issuers`). Other callers of `entail` (`observability set/unset`, `cluster signal`, `cluster add`) do **not** run `Certificate` validation, so an app's issuer mistake on one cluster never blocks telemetry or cluster creation commands.
   - **Costly choice — conservative offline check in `cluster sync` paired with full `kustomize build` in `autark8s check`:**
     - `cluster sync` runs offline before `cluster-vars.yaml` and `configs/generated/clusterissuers.yaml` are written to disk, and without `kubernetes/autark8s/` present in an adopter's checkout. Its Go checker walks the kustomizations of `kubernetes/<cluster>/{controllers,configs,apps}` (skipping `generated/`), seeds the platform's four known `Certificate`s whenever an overlay reaches `autark8s/apps/{forgejo,lgtm,radar}` (locked to `kubernetes/**` by a Go unit test), reads adopter `Certificate`s and direct strategic-merge or JSON-6902 `spec.issuerRef` patches (ignoring patches that do not touch `issuerRef`, such as Forgejo's `hostname-patch.yaml`), and substitutes `${...}` from the _planned_ `cluster-vars` and `kubernetes/settings/{,generated/}*-vars.yaml`.
     - **Soundness rule (`sync` never refuses what `check` accepts):** if a kustomization chain reaching a `Certificate` uses Kustomize features the Go walker does not evaluate (`replacements`, `components` other than `trust-roots/callers`, `$patch: delete`, or non-exact `target` selectors that could match `Certificate`), `sync` leaves that `Certificate`'s verdict to `autark8s check` instead of guessing.
     - In `autark8s check`, `check.d/certificate-issuers.sh` runs `kustomize build` (read-only against `$CHECK_TREES/<cluster>`) on each Flux cluster's layers (`kubernetes/<cluster>`, `controllers`, `configs`, `apps`) and evaluates `Certificate`s before and after `cluster_substitute`. When `topology/clusters/<cluster>.yaml` exists, it computes the cluster's available `ClusterIssuer`s as `(certificates.issuers in topology) ∪ (ClusterIssuers built outside configs) ∪ (ClusterIssuers built in configs minus the names in autark8s-generated configs/generated/clusterissuers.yaml)`. Without a topology file, every `ClusterIssuer` the layers build counts.
     - _Turned down:_ running `platform.Compose` + `kustomize` in `cluster sync` (triggers network OCI pulls on offline `--files-only` / unit tests and reads stale pre-sync files on disk); full Kustomize engine in Go (`cli/go.mod` carries none); checking only in `autark8s check` (`outline.md` requires `sync` to refuse before anything reaches the cluster).
   - **Which `Certificate`s are checked:** `cert-manager.io/v1` `Certificate`s whose effective `spec.issuerRef.kind` is `"ClusterIssuer"` and `spec.issuerRef.group` is empty or `"cert-manager.io"`. Omitted `kind` or `kind: Issuer` (namespace-scoped `Issuer`s) and external issuer groups are ignored.
   - **Refusal messages:**
     - Unpatched `${CLUSTER_ISSUER}` with 2+ available `ClusterIssuer`s and no `default_issuer`: names the `Certificate` and instructs setting `certificates.default_issuer` in `topology/clusters/<cluster>.yaml` (or patching `spec.issuerRef`).
     - Unpatched `${CLUSTER_ISSUER}` with 0 available `ClusterIssuer`s: names the `Certificate` and instructs adding an issuer under `certificates.issuers` in `topology/clusters/<cluster>.yaml` (or defining a `ClusterIssuer` / patching `spec.issuerRef`).
     - Explicit `ClusterIssuer` name not in the cluster's available set: names the `Certificate`, the missing `ClusterIssuer`, and the issuers the cluster runs.
   - **Per-cluster `substitution` check (`check.d/substitution.sh`):** computes known `${...}` keys per cluster from `kubernetes/<cluster>/cluster-vars.yaml` plus `kubernetes/settings/{,generated/}*-vars.yaml`, instead of unioning `kubernetes/*/cluster-vars.yaml` across all clusters.

4. **Migrating projects in `v0.3.0` (`autark8s update`):**
   - Extends `v0.3.0`'s `ClusterCertificateIssuers` step (`cli/internal/update/cluster_certificate_issuers.go`):
     - Counts any adopter-defined `kind: ClusterIssuer` reached by the cluster's kustomizations alongside the seeded `certificates.issuers`. When the combined available set has 2 or more issuers and `letsencrypt-dns01` is among them (including a cluster combining `selfsigned` with an adopter-defined `ClusterIssuer/letsencrypt-dns01`), writes `default_issuer: letsencrypt-dns01` under `certificates:` (writing `issuers: []` if `certificates.issuers` had none). Single-issuer clusters omit `default_issuer`.
     - For **every** cluster entry that has both `topology/clusters/<cluster>.yaml` and an autark8s-generated `kubernetes/<cluster>/cluster-vars.yaml` — before the early return for clusters without `configs/selfsigned-issuer`, and also when `certificates:` was already present — updates only the `CLUSTER_ISSUER` key in `cluster-vars.yaml` (setting it when resolved, removing it when unresolved, keeping `cluster sync`'s exact formatting without invoking `readDomain` or DNS drivers).

## Iterations

### 1. Shipped apps follow the cluster's certificate issuer

- **Outcome:** Any cluster running one `ClusterIssuer` (ACME, `selfsigned`, or adopter-defined) or naming `certificates.default_issuer` among several runs shipped apps (`forgejo`, `lgtm`, `radar`) with zero `issuerRef` patches; `cluster sync` and `autark8s check` block missing or unchosen `ClusterIssuer` references; `autark8s update` migrates existing projects into `v0.3.0` cleanly. Resolves [#1714](https://github.com/a-h-i/autark8s/issues/1714); updates [#1707](https://github.com/a-h-i/autark8s/issues/1707).
- **Holds:** `certificates.default_issuer` in `cluster.schema.json`, `cli/internal/topology`, and `cli/internal/entail`; `CLUSTER_ISSUER` in `cluster-vars.yaml` (and `dns-vars.yaml` refusal); `${CLUSTER_ISSUER}` in `kubernetes/apps/{forgejo,lgtm,radar}`; `Certificate` `ClusterIssuer` validation in `cluster sync` and `cli/internal/check/home/check.d/certificate-issuers.sh`; per-cluster `substitution.sh`; `v0.3.0` `ClusterCertificateIssuers` update step extension; updated `examples/reference`, `fixture-projects/{forgejo,small}`, `web-docs/flows.json`, `docs/{capabilities/dns-and-certificates,project/topology,project/dns,project/settings}.md`, `design/{dns,settings-and-configuration,ingress}.md`, `docs/releases/unreleased/shipped-apps-cluster-issuer.yaml`, and [#1707](https://github.com/a-h-i/autark8s/issues/1707).
- **Shown by:**
  - Live proof on `barn` using an isolated `autark8s-dev` namespace (no `sudo`): push the branch's unreleased `kubernetes/` folder to the namespace's local OCI `registry` (as `tests/e2e/cluster.sh` does), configure a cluster whose only issuer is `company-ca` backed by the namespace's `acme` (`step-ca`, via `ca_roots`) and `dns` (RFC 2136) services, add `app:forgejo` (using the namespace's `s3` and `oidc` services) with **zero** `issuerRef` patches, reconcile Flux, and verify `Certificate/forgejo-tls` reaches `Ready=True` signed by `company-ca`.
  - Go and script tests proving multi-issuer `autark8s update` preserves `default_issuer: letsencrypt-dns01` (adopter-defined `ClusterIssuer/letsencrypt-dns01` included), adopter overrides (`patches`, `components`, `replacements`) win without false refusals in `sync` or `check`, and both `sync` and `check` refuse missing and unchosen `ClusterIssuer`s.
  - Uncached `mise run -f update-journey` from `v0.1.0` along both routes (release-by-release via `v0.2.4` to `v0.3.0`, and in one update stopping cleanly at `v0.2.4` for the `v0.1` DNS migration and continuing to `v0.3.0`) passes with 0 differences against `tests/update-journey/make/v0.3.0`.
- **Watch:**
  - Subtract names in autark8s-generated `configs/generated/clusterissuers.yaml` when computing adopter-defined `ClusterIssuer`s so editing `issuers` from `[letsencrypt-dns01]` to `[selfsigned]` fails before `sync` overwrites `clusterissuers.yaml`.
  - `kubernetes/autark8s/` does not exist in an adopter's checkout on disk: `sync`'s Go checker must recognize `.../autark8s/apps/{forgejo,lgtm,radar}` offline, locked against every `kind: Certificate` in `kubernetes/` by a Go unit test, and must ignore non-`issuerRef` patches like Forgejo's `hostname-patch.yaml`.
  - `cert-manager.io/v1` defaults omitted `spec.issuerRef.kind` to namespace-scoped `Issuer`, not `ClusterIssuer`.
  - Embedded checks under `cli/internal/check/home/check.d/` must pass `mise run lint:embedded-check-tools` (POSIX/BSD tools, no `rg` or `fd`) and never mutate shared `$CHECK_TREES` directories in place.
  - Two existing script suites change expectations for `v0.3.0` and belong in the PR's `merging.md` table (alongside `cluster_certificate_issuers_test.go`): `mise-tasks/tests/manage-clusters/dns-components` (multi-issuer `observability` runs `lgtm` and `radar`, so it now sets `default_issuer`) and `mise-tasks/tests/manage-projects/ingest-update-acceptance` (`ConfigMap/cluster-vars` gains `CLUSTER_ISSUER: letsencrypt-dns01`, while test 8's single-issuer `ci.yaml` stays byte-for-byte unchanged).
  - Leave `docs/runbooks/{add-an-app,create-a-cluster,update-a-project}.md` and `docs/project/kubernetes.md` untouched while open PRs edit them, and add a line to [#1707](https://github.com/a-h-i/autark8s/issues/1707) (`v0.3 checklist`) so those pages' `letsencrypt-dns01` / `cluster-vars.yaml` lines are reconciled before `v0.3.0` tags.

## Calls made without the user

1. **Name the `cluster-vars.yaml` key `CLUSTER_ISSUER`** (omitted when unresolved), and refuse `CLUSTER_ISSUER` in `kubernetes/settings/dns-vars.yaml` outside `HandSetDNSVars`.
2. **Allow `certificates.default_issuer` (and single-issuer resolution) to count adopter-defined `ClusterIssuer`s reached by the cluster's kustomizations** as well as `certificates.issuers` (flagged for maintainer confirmation in review item `design-2`).
3. **Run `Certificate` validation in `cluster sync` and `autark8s check` (`certificate-issuers`) only,** not in `observability`, `cluster signal`, or `cluster add`, and defer to `certificate-issuers` when an overlay uses Kustomize `components` or `replacements` that `sync`'s offline walker does not evaluate.
4. **Update `CLUSTER_ISSUER` in place in existing `kubernetes/<cluster>/cluster-vars.yaml` files during `v0.3.0`'s `ClusterCertificateIssuers` update step** for every cluster with a topology file, so upgraded projects pass `autark8s check` immediately without pulling in unrelated unsynced edits.
5. **Keep `autark8s cluster component add` free of issuer refusals, and leave `cert-manager.io/cluster-issuer` Gateway/ListenerSet annotations out of scope** (no platform manifest uses annotation-triggered certificates; only `kind: Certificate` objects with `spec.issuerRef.kind: ClusterIssuer` and `group: ""` / `"cert-manager.io"` are checked).

## Left to the builder

- Exact Go file/function layout inside `cli/internal/topology`, `cli/internal/entail`, `cli/autark8s/cmd/cluster`, and `cli/internal/update`.
- Exact shell structure of `cli/internal/check/home/check.d/certificate-issuers.sh` and `substitution.sh`.
