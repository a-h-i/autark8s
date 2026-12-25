# Certificate issuers in `autark8s.yaml`: design

Status: draft

**Outline:** [outline.md](outline.md). **Decisions:** [decisions.md](decisions.md). **Findings:** [findings.md](findings.md).

## Goals

- A project declares one or more named ACME DNS-01 issuers under `certificates.issuers` in `autark8s.yaml`, independent of `dns:`, or omits `certificates` when it uses no ACME issuer.
- `autark8s cluster sync` derives a `ClusterIssuer` for each declared issuer on every cluster that writes DNS through the ADI bridge, deploying the RFC 2136 solver bridge and TSIG secrets only when both a written DNS provider and an ACME issuer exist.
- `autark8s init` and `autark8s update` (`v0.3.0`) move projects onto `certificates.issuers` as the single ACME issuer model, with no parallel `dns.acme_email` path.
- Clusters still on `v0.1`'s hand-listed `configs/letsencrypt-dns01` keep working until `v0.1` DNS manifests retire.

## Architecture

```text
autark8s.yaml
  certificates.issuers.<name>.acme ──┐
  dns.{infra,providers,zones} ───────┼──► autark8s cluster sync (CLI)
  <cluster>/controllers/dns-*.sops ──┘      │
                                            ├──► <cluster>/controllers/generated/
                                            │      external-dns-<provider> + bridge.yaml (when providers > 0)
                                            │      adi-bridge + adi-bridge-patch.yaml   (when providers > 0 and issuers > 0)
                                            ├──► <cluster>/configs/generated/
                                            │      clusterissuers.yaml + ADI policy     (when providers > 0 and issuers > 0)
                                            └──► <cluster>/cluster-vars.yaml
                                                   ACME_EMAIL from letsencrypt-dns01.acme.email (for v0.1 clusters)
```

- **Project settings and schema (`cli/internal/project/`, `project.schema.json`).** Optional top-level `certificates` requires `issuers` (`minProperties: 1`, matching `trust.roots`'s `minItems: 1`; projects with no ACME issuer omit `certificates`). Each map key is a DNS-1123 label (1–63 characters, reusing `$defs/dnsProviderName`; `selfsigned` is reserved so an ACME issuer cannot collide with `configs/selfsigned-issuer`). Each value is a single-mechanism object (`minProperties: 1`, `maxProperties: 1`, matching `$defs/stateBackend`) whose one v1 key is `acme`: required `server` (`https://` URL with host and optional `:port` and `/path`, forbidding userinfo, `?`, `#`, whitespace, `"`, and `$`), optional `email` (forbidding whitespace, `"`, and `$` so Flux `postBuild` never substitutes inside `clusterissuers.yaml`), and required `challenge: dns01`.
  - Validation runs in a dedicated `project.ReadCertificates` called by `entail.For` and `cluster add` (`checkNewCluster`), keeping `Settings.Certificates` raw in `ReadSettings` so unrelated commands (`admin add`, `repo set`, `secret sync`) stay isolated.
  - `dns.acme_email` is removed from `project.schema.json`, while `project.DNS` keeps unmarshaling `acme_email` solely to refuse a leftover key with an instruction to run `autark8s update` (rather than `yaml.Unmarshal` silently dropping it as zero issuers).
- **Derived cluster manifests (`cli/internal/entail/`).** `external-dns` runs its own in-pod `adi-bridge webhook` sidecar, while the standalone `controllers/adi-bridge` RFC 2136 Deployment, `adi-bridge-tsig.sops.yaml`, and `configs/generated/` serve cert-manager's DNS-01 solvers alone:
  - When a cluster has written DNS providers **and** `certificates.issuers` is present (`hasSolvers`): `controllers/generated/` includes `controllers/adi-bridge` and `adi-bridge-patch.yaml`, `readTSIG` and `noteDNSEntries` manage `adi-bridge-tsig.sops.yaml` in `controllers/` and `configs/` plus `generated` in `configs/kustomization.yaml`, and `configs/generated/` holds `clusterissuers.yaml` (one `ClusterIssuer/<name>` per issuer in sorted name order, `privateKeySecretRef.name: <name>-account`, inline RFC 2136 `solvers` for the cluster's written providers) and `kustomization.yaml` (listing `clusterissuers.yaml` and `configs/letsencrypt-dns01/provider/adi`). Legacy `configs/generated/clusterissuer-patch.yaml` carries `absent: true` so upgraded `v0.2` clusters delete it.
  - When a cluster has no written DNS providers, or omits `certificates` (`!hasSolvers`): no RFC 2136 bridge, TSIG secrets, or `ClusterIssuer`s are added (`external-dns-<provider>` and `bridge.yaml` still render when written providers exist); if `configs/kustomization.yaml` already lists `generated` (`b.configsListed`), `configs/generated/kustomization.yaml` renders empty (`resources: []`) so `kustomize build` still succeeds.
  - `cluster-vars.yaml` populates `ACME_EMAIL` (`omitempty`) from `certificates.issuers.letsencrypt-dns01.acme.email` when present. `domain.go` requires an email only when a `v0.1` cluster's own `configs/kustomization.yaml` hand-lists `../../autark8s/configs/letsencrypt-dns01`, pointing both that refusal and the `dns-vars.yaml` `ACME_EMAIL` refusal to `certificates.issuers.letsencrypt-dns01`.
- **Starter, `autark8s update`, and `update-journey` (`cli/internal/project/autark8s.yaml`, `cli/internal/update/`, `tests/update-journey/`).** `autark8s init` writes `certificates.issuers.letsencrypt-dns01` in `autark8s.yaml`. Under the `"v0.3.0"` snapshot, `autark8s update` rewrites `v0.2.1`'s changed header lines with `RenameText` and migrates `dns.acme_email` with `yamledit` (appending `certificates` after `dns` to preserve the file's header `HeadComment`, carrying comments on `acme_email`, deleting null/empty `dns.acme_email` without adding `certificates`, and failing if non-empty `dns.acme_email` coexists with any `certificates` block). `cli/tests/updatejourney/main.go` selects `makeScript` using `r.Next` for `next`, paired with `tests/update-journey/make/v0.3.0` and `tests/update-journey/unreleased/{01-sync-clusters.sh,02-state-the-domain.sh}` matching the `Breaking` release note's actions.
- **Trust boundaries.** `certificates.issuers` holds public configuration committed in clear in `autark8s.yaml`. Account private keys (`<name>-account`) are generated in-cluster by cert-manager in `cert-manager`, DNS-01 challenges reuse sops-encrypted `adi-bridge-tsig`, and URL/email validation forbids userinfo and Flux `${` substitution.
- **Reused.** `$defs/dnsProviderName` and `$defs/stateBackend`'s single-key union shape in `project.schema.json`; `entail`'s multi-document `render`, ADI solver builder, `readTSIG`, and `absent: true` cleanup; `configs/letsencrypt-dns01/provider/adi` and `cert-manager`'s `world` egress policy; `yamledit` and `RenameText` in `cli/internal/update/`; `cli/genflows`'s `ClusterIssuer` extraction from `addedFiles`; and the dev platform's `step-ca` and RFC 2136 services.
- **Costly-to-reverse choices not already in [decisions.md](decisions.md):**
  - **One `v0.3.0` iteration retiring `dns.acme_email` immediately** rather than an additive `v0.2.x` iteration with a temporary `dns.acme_email` fallback followed by a `v0.3.0` removal iteration. _Alternative:_ two iterations so `release/v0.2` keeps fast-forward patches after the first merges. _Why not:_ a dual-mode fallback rebuilds the parallel issuer model [decisions.md](decisions.md) rejected, leaves `autark8s init` and `examples/reference/` disagreeing with the updated docs in Iteration 1, collides with [#147](https://github.com/a-h-i/autark8s/issues/147) if Iteration 2 waits unmerged, and lands two conflicting release notes in `v0.3.0` if no `v0.2.2` tag cuts between them.
  - **Rendering full `ClusterIssuer` manifests in `configs/generated/clusterissuers.yaml`** rather than Kustomize-patching `kubernetes/configs/letsencrypt-dns01`. _Alternative:_ per-issuer Kustomize overlays patching a base manifest. _Why not:_ Kustomize cannot instantiate one base multiple times under distinct names without a generated subfolder per issuer, whereas one multi-document `clusterissuers.yaml` matches `lb-pools.yaml` and `storage-classes.yaml`.

## Iteration

### 1. Named ACME DNS-01 issuers in `autark8s.yaml`

- **Outcome:** Projects declare one or more named ACME DNS-01 issuers under `certificates.issuers` in `autark8s.yaml`, `autark8s cluster sync` renders each as `ClusterIssuer/<name>` with ADI-bridge solvers, `autark8s init` writes the new format, and `autark8s update` migrates `dns.acme_email` (`v0.3.0`), unblocking [#147](https://github.com/a-h-i/autark8s/issues/147).
- **Holds:** `certificates.issuers` in `project.schema.json` and `cli/internal/project/` (retiring `dns.acme_email` with an actionable refusal); `cli/internal/entail/` rendering `configs/generated/clusterissuers.yaml`, gating the RFC 2136 solver bridge/TSIG on `hasSolvers`, removing `clusterissuer-patch.yaml`, and keeping `ACME_EMAIL` in `cluster-vars.yaml` from `letsencrypt-dns01` for `v0.1` clusters; `autark8s init` starter and message; `"v0.3.0"` `autark8s update` migration (`RenameText` + `yamledit`, updated `left_behind_test.go`) and `update-journey` updates (`main.go` `makeScript`, `make/v0.3.0`, `unreleased/{01-sync-clusters.sh,02-state-the-domain.sh}`); migrated `examples/reference/`, `fixture-projects/`, `web-docs/flows*`, `mise-tasks/tests/manage-clusters/dns-components`, affected `docs/` and `design/` pages, and a `Breaking` release note.
- **Shown by:**
  - _Checks:_ `mise run update-journey` passes both ways (`v0.1.0 -> v0.2.1 -> v0.3.0` and `v0.1.0 -> v0.3.0`), `mise run test`, `scripts/check-fixture`, and `mise run 'check:{landing-flows,release-notes,format,docs-fences,web-docs}'` pass.
  - _Live:_ on the dev platform in an isolated namespace, a cluster with `rfc2136` writer credentials and a custom issuer under `certificates.issuers` pointing at the namespace's `step-ca` (with a test-only `caBundle` patch in `configs/kustomization.yaml` until [#147](https://github.com/a-h-i/autark8s/issues/147)) reconciles `infra-configs` and `ClusterIssuer/<name>` to `Ready=True` and issues a `Ready=True` DNS-01 `Certificate` signed by `step-ca`.
- **Watch:**
  - Omit `spec.acme.email` (`omitempty`) when unset, and share URL/email regexes (forbidding `$` and `"`) between `project.schema.json` and Go.
  - Append `certificates` after `dns` in `yamledit` (preserving the 18-line header `HeadComment` on `dns`), check `node.Tag == "!!null"` before migrating `dns.acme_email`, and avoid settled `v0.1.0` comment lines as context in `RenameText`.
  - The `Breaking` release note's `custom.Action` must explicitly ask `v0.2` projects to run `autark8s cluster sync <cluster> --files-only` after `autark8s update` and `v0.1` single-jump projects to move `dns-vars.yaml`'s `ACME_EMAIL` into `certificates.issuers.letsencrypt-dns01` (`docs/contributing/update-journey.md:45`).
  - In the live run: stamp `autark8s-dns-rfc2136` with `-ldflags "-X main.version=0.1.0"`, encrypt `controllers/dns-main.sops.yaml` as `v1/Secret` `external-dns/dns-main` under `.sops.yaml`'s cluster rule, put the test-only `caBundle` patch in `configs/kustomization.yaml` (never under `configs/generated/`), and request a `Certificate` name under `small.<suffix>`.

## Calls made without the user

1. Deliver in one `v0.3.0` iteration rather than a temporary dual-mode `v0.2.x` iteration followed by a `v0.3.0` cleanup iteration (flagged at plan approval because merging a `v0.3.0` breaking change to `main` ends fast-forward patches onto `release/v0.2`).
2. Render `ClusterIssuer`s directly as `configs/generated/clusterissuers.yaml` (plus `configs/letsencrypt-dns01/provider/adi` for the network policy) instead of Kustomize-patching `kubernetes/configs/letsencrypt-dns01`.
3. Require `minProperties: 1` on `certificates.issuers` (projects with no ACME issuer omit `certificates`), and gate the RFC 2136 `adi-bridge` Deployment, TSIG secrets, and `configs/generated/` on having both a written DNS provider and at least one ACME issuer.
4. Reserve the issuer name `selfsigned` in `certificates.issuers` so an ACME issuer cannot collide with `kubernetes/configs/selfsigned-issuer`.
5. Keep deriving `ACME_EMAIL` in `cluster-vars.yaml` from `certificates.issuers.letsencrypt-dns01.acme.email` while `kubernetes/configs/letsencrypt-dns01` remains in the tree for `v0.1` clusters (`fixture-projects/forgejo/`).

## Left to the builder

- Exact Go type and file organisation under `cli/internal/project/`, `cli/internal/entail/`, and `cli/internal/update/`.
- Exact regexes for `acme.server` and `acme.email`, provided they are shared between `project.schema.json` and Go and enforce the rules above.
- Whether the live proof runs as an extension of `tests/e2e/cluster.sh` or on a kept dev-platform cluster in its own namespace, provided the exact commands and observed `ClusterIssuer`/`Certificate` readiness are recorded on [#1338](https://github.com/a-h-i/autark8s/issues/1338).
