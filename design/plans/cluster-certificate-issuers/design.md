# Per-cluster certificate issuers in `topology/clusters/<cluster>.yaml`: design

Status: approved 2026-12-28

**Outline:** [outline.md](outline.md). **Decisions:** [decisions.md](decisions.md). **Findings:** [findings.md](findings.md).

## Goals

- Each cluster chooses which `ClusterIssuer`s it runs via `certificates.issuers` in `topology/clusters/<cluster>.yaml` — any ACME issuer from `autark8s.yaml`'s `certificates.issuers` and/or predefined `selfsigned`, or none (`[]` / omitted).
- `autark8s cluster sync` renders `ClusterIssuer/selfsigned` without DNS writer infrastructure, renders opted-in ACME DNS-01 issuers and `adi-bridge` only when the cluster also has a written DNS provider, and refuses unknown issuer names or hand-listed `configs/selfsigned-issuer` entries.
- `autark8s cluster add` seeds `certificates.issuers` from `autark8s.yaml`'s declared issuers, `infra:cert-manager:selfsigned` retires cleanly through `component/removed.go`, and `autark8s update` (`"v0.3.0"`, moving `acmeCARootsHeader` from `"v0.2.5"` to `"v0.3.0"` as well) migrates `v0.1` and `v0.2` projects automatically with zero differences in `mise run update-journey`.

## Architecture

```text
autark8s.yaml                         topology/clusters/<cluster>.yaml
  certificates.issuers.<name>.acme      certificates.issuers: [letsencrypt-dns01, selfsigned]
        │                                       │
        ▼                                       ▼
  project.ReadCertificates ──────────► entail (validates names against certs.Issuers ∪ {"selfsigned"})
                                         ├── hasACMESolvers (written DNS provider && opted-in ACME issuers)
                                         │     └── controllers/adi-bridge + TSIG + provider/adi network policy
                                         └── hasIssuers (hasACMESolvers || opted-in "selfsigned")
                                               └── configs/generated/clusterissuers.yaml
                                                     (sorted ClusterIssuer docs: ACME + selfsigned)
```

- **Cluster schema and topology reader (`cluster.schema.json`, `cli/internal/topology/`).** Add optional `certificates` (`type: object`, `additionalProperties: false`, `required: ["issuers"]`) to `cluster.schema.json`, where `issuers` is an array of unique DNS-1123 label strings (`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`, `uniqueItems: true`, empty array `[]` allowed). Store the raw `certificates` `yaml.Node` on `topology.Cluster` (mirroring `telemetry` in `cli/internal/topology/signals.go`) and expose a reader returning the cluster's validated issuer list (empty when omitted), refusing malformed shapes or duplicate entries.
- **`autark8s cluster add` (`cli/internal/project/cluster.yaml.tmpl`, `cli/internal/project/clusteradd.go`).** Pass the sorted issuer names from `ReadCertificates(root)` into `NewCluster`'s topology template; when non-empty, render the `#` comment and `certificates:\n  issuers: [...]` below `telemetry:` in `topology/clusters/<name>.yaml`, and omit the block when `autark8s.yaml` declares no `certificates.issuers`.
- **Derived manifests, notes, and refusals (`cli/internal/entail/`, `cli/autark8s/cmd/cluster/sync.go`, `cli/internal/component/`).**
  - Run `refuseMissingACMEEmail` first (keeping `ACME_EMAIL` in `cluster-vars.yaml` project-wide for legacy `v0.1` `configs/letsencrypt-dns01` clusters), then validate that every name in `c.CertificateIssuers()` is `"selfsigned"` (`project.ReservedIssuer`) or exists in `d.certs.Issuers`; otherwise fail naming the cluster's topology file and unknown issuer.
  - Split `b.hasSolvers` into `hasACMESolvers` (`len(b.providers) > 0 && len(selectedACME) > 0`) and `hasIssuers` (`hasACMESolvers || selectedSelfSigned`). `hasACMESolvers` gates `controllers/adi-bridge`, `adi-bridge-patch.yaml`, `adi-bridge-tsig.sops.yaml` (in `controllers/` and `configs/`), and `components: [../../../autark8s/configs/letsencrypt-dns01/provider/adi]` in `configs/generated/kustomization.yaml`. `hasIssuers` gates `configs/generated/clusterissuers.yaml` (rendering active ACME issuers and/or `ClusterIssuer/selfsigned` in sorted name order) and `generatedEntry` (`- generated`) in `configs/kustomization.yaml` (added even when `len(b.providers) == 0`). When `len(selectedACME) > 0`, `len(b.all) == 0` (no DNS provider covers the cluster, so `p.Unwritten` is empty), and the cluster does not list legacy `v0.1` `configs/letsencrypt-dns01`, `cluster sync` prints one note naming the unrendered ACME issuers and why.
  - Always refuse `../../autark8s/configs/selfsigned-issuer` in `configs/kustomization.yaml` (pointing at `certificates.issuers: [selfsigned]` in `topology/clusters/<cluster>.yaml` and `autark8s update`), and keep today's `len(b.providers) > 0 && len(d.certs.Issuers) > 0` trigger for refusing legacy `v0.1` `../../autark8s/configs/letsencrypt-dns01` so only a `v0.1` cluster without a v0.2 writer file may keep it until [#968](https://github.com/a-h-i/autark8s/issues/968) removes `v0.1` DNS manifests in `v0.3.0`.
  - Delete `cli/internal/component/cert_manager.go`, register `"infra:cert-manager:selfsigned"` in `cli/internal/component/removed.go` (and `cli/internal/project/component.go` `instead`) pointing to `certificates.issuers` in the cluster's topology file, and list `"configs/selfsigned-issuer"` in `cli/internal/component/platform_test.go`'s `notComponents` while `kubernetes/configs/selfsigned-issuer/` remains in the artifact alongside [#968](https://github.com/a-h-i/autark8s/issues/968).
- **`"v0.3.0"` `autark8s update` migration and `update-journey` (`cli/internal/update/`, `tests/update-journey/make/v0.3.0`).** Move `acmeCARootsHeader` in `cli/internal/update/snapshot.go` (and `raise_test.go`, `certificate_issuers_test.go`) from `"v0.2.5"` to `"v0.3.0"` (removing `"v0.2.5"` since `origin/release/v0.2` has diverged onto cherry-picks) and register `#1508`'s step under `"v0.3.0"`, iterating `topology.EntryFiles(env.Root)` (tolerating a missing topology file or `configs/kustomization.yaml`):
  - If `topology/clusters/<cluster>.yaml` does not yet have `certificates`, compute its sorted issuers from: `certs.Names()` from `autark8s.yaml` **unless** `configs/kustomization.yaml` lists `../../autark8s/configs/selfsigned-issuer` and the cluster has no `controllers/dns-*.sops.yaml` writer file; plus `"letsencrypt-dns01"` if `configs/kustomization.yaml` lists `../../autark8s/configs/letsencrypt-dns01`; plus `"selfsigned"` if `configs/kustomization.yaml` lists `../../autark8s/configs/selfsigned-issuer`. When non-empty, append the `cluster.yaml.tmpl` comment and `certificates:\n  issuers: [...]` to `topology/clusters/<cluster>.yaml`.
  - When `configs/kustomization.yaml` lists `../../autark8s/configs/selfsigned-issuer`, remove that entry, ensure `generatedEntry` is in `configs/kustomization.yaml`, and write `configs/generated/clusterissuers.yaml` (including `ClusterIssuer/selfsigned` alongside any existing rendered ACME solvers parsed from `clusterissuers.yaml`, without running DNS driver binaries) and `configs/generated/kustomization.yaml`.
  - Add `tests/update-journey/make/v0.3.0` replacing `components_ci=(infra:cert-manager:selfsigned)` with `yq -i '.certificates.issuers = ["selfsigned"]' topology/clusters/ci.yaml`.
- **Trust boundaries and reuse.** Issuer selection lives in git-tracked `topology/clusters/<cluster>.yaml` (same trust boundary as `autark8s.yaml` and `configs/`). Reuses `yamledit`, `kustomization.{Add,Remove,Values}`, `project.ReadCertificates`, `component.Removed`, `entail` renderers, and `dev-platform`'s `step-ca` + RFC 2136 services.

## Iterations

### 1. Per-cluster `certificates.issuers` selection, predefined `selfsigned`, and `"v0.3.0"` migration

- **Outcome:** Multi-cluster projects select per-cluster ACME and/or `selfsigned` `ClusterIssuer`s in `topology/clusters/<cluster>.yaml`, `infra:cert-manager:selfsigned` retires with a clear pointer to `certificates.issuers`, and `autark8s update` migrates `v0.1` and `v0.2` projects automatically in `"v0.3.0"`, closing [#1508](https://github.com/a-h-i/autark8s/issues/1508).
- **Holds:** `certificates.issuers` in `cluster.schema.json` and `cli/internal/topology/`; `cluster add` template seeding in `cli/internal/project/`; per-cluster filtering, `selfsigned` rendering, `hasACMESolvers` / `hasIssuers` split, and no-DNS-provider note in `cli/internal/entail/` and `cli/autark8s/cmd/cluster/sync.go`; retirement of `infra:cert-manager:selfsigned` via `cli/internal/component/{removed.go,platform_test.go}` and `cli/internal/project/component.go` (plus `mise run gen:cli-docs`); `"v0.3.0"` update snapshot in `cli/internal/update/` (moving `acmeCARootsHeader` from `"v0.2.5"` to `"v0.3.0"` as well) + `tests/update-journey/make/v0.3.0`; updated `examples/reference/`, `fixture-projects/{forgejo,small}/`, `web-docs/flows/{03-use-another-dns-provider.yaml,../flows.json}`, and tests (`cli/internal/entail/{dns_test.go,domain_test.go}`, `cli/internal/project/component_test.go`, `cli/autark8s/cmd/`, `mise-tasks/tests/manage-clusters/dns-components`); updated `docs/{project/topology.md,project/settings.md,project/dns.md,project/kubernetes.md,capabilities/dns-and-certificates.md,runbooks/create-a-cluster.md,runbooks/move-a-cluster-off-dns-tf.md,cli/autark8s.md}`, `design/{dns.md,ingress.md,settings-and-configuration.md,the-project-model.md}`, and release note(s) in `docs/releases/unreleased/`.
- **Shown by:**
  - _Checks:_ `mise run check` (`check:landing-flows`, `check:cli-docs`, `check-platform`), `mise run test` (`unit:cli`, `manage-projects:check`, `manage-clusters:dns-components`, component tests, including a test asserting the `"v0.3.0"` step's comment/block matches `cluster.yaml.tmpl` per `release-flow.md` §6), `scripts/check-fixture`, and two-way `mise run update-journey` pass with zero differences.
  - _Live:_ on the dev platform in an isolated namespace, (1) a cluster with **no** DNS writer and `certificates: { issuers: [selfsigned] }` reconciles `infra-controllers` and `infra-configs` to `Ready=True` (with no `adi-bridge`) and issues a `Ready=True` `Certificate` from `ClusterIssuer/selfsigned`, and (2) adding a DNS writer with two project ACME issuers (`dev-ca` pointing at `step-ca` with `ca_roots`, and `unused-ca`) and setting `certificates: { issuers: [dev-ca, selfsigned] }` reconciles only `ClusterIssuer/dev-ca` and `ClusterIssuer/selfsigned` (`Ready=True`, omitting `ClusterIssuer/unused-ca`) and issues a `Ready=True` DNS-01 `Certificate` from `dev-ca`.
- **Watch:**
  - Keep `v0.2.4`'s `ClusterIssuers` update step (`cli/internal/update/cluster_issuers.go`) rendering all `certs.Issuers` unchanged, and preserve the exact header and field order of `configs/generated/{clusterissuers.yaml,kustomization.yaml}` so `obs` and `edge` need no re-render on the `v0.2.4 -> v0.3.0` leg of `update-journey`.
  - Add `generatedEntry` (`- generated`) to `configs/kustomization.yaml` for `selfsigned`-only clusters outside `noteDNSEntries`'s `len(b.providers) > 0` branch, omitting `components: [../../../autark8s/configs/letsencrypt-dns01/provider/adi]` and `adi-bridge-tsig.sops.yaml`.
  - Update `web-docs/flows/03-use-another-dns-provider.yaml` (`yaml_merge` for `topology/clusters/ci.yaml`), regenerate `web-docs/flows.json` and `docs/cli/autark8s.md`, and note the `"v0.3.0"` update step for the next release's live checklist (`docs/contributing/release-flow.md` §6).

## Calls made without the user

1. Deliver in a single vertical iteration rather than splitting schema/update from `entail`: migrating `ci` to `certificates: { issuers: [selfsigned] }` only converges `update-journey` once `entail` renders `ClusterIssuer/selfsigned` and retires `configs/selfsigned-issuer` in the same `"v0.3.0"` snapshot.
2. Keep `ClusterIssuer` documents in `configs/generated/clusterissuers.yaml` sorted by `metadata.name` regardless of the order names appear in `topology/clusters/<cluster>.yaml`'s `certificates.issuers`.
3. In `"v0.3.0"`'s `autark8s update` step, seed `certificates.issuers` with `certs.Names()` from `autark8s.yaml` on existing clusters too (except a non-DNS-writing cluster that listed `configs/selfsigned-issuer`, which gets `[selfsigned]`, plus `"letsencrypt-dns01"` on legacy `v0.1` clusters listing `configs/letsencrypt-dns01`), so an existing cluster without a DNS writer yet (`fixture-projects/small`) keeps the issuers it would receive upon adding its writer and matches `cluster add`.

## Left to the builder

- Exact function signatures in `cli/internal/topology/` and `cli/internal/entail/` shared with `cli/internal/update/`.
- Exact comment wording above `certificates:` in `cli/internal/project/cluster.yaml.tmpl` (shared verbatim with the `"v0.3.0"` update step and asserted by test).
