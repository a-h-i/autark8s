# Certificate issuers in `autark8s.yaml`: design

Status: approved 2026-12-25

**Outline:** [outline.md](outline.md). **Decisions:** [decisions.md](decisions.md). **Findings:** [findings.md](findings.md).

## Goals

- A project declares one or more named ACME DNS-01 issuers under `certificates.issuers` in `autark8s.yaml`, independent of `dns:`, or omits `certificates` when it uses no ACME issuer.
- `autark8s init` writes `certificates.issuers.letsencrypt-dns01`, and `autark8s update` (`v0.2.2`) migrates `dns.acme_email` into `certificates.issuers.letsencrypt-dns01` automatically so the upgrade is non-breaking.
- `autark8s cluster sync` derives a `ClusterIssuer` for each declared issuer on every cluster that writes DNS through the ADI bridge, deploying the RFC 2136 solver bridge and TSIG secrets only when both a written DNS provider and an ACME issuer exist.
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
  - `dns.acme_email` is removed from `project.schema.json`, while `project.DNS` keeps unmarshaling `acme_email` solely to refuse a leftover key with an instruction to run `autark8s update` (rather than `yaml.Unmarshal` silently dropping it).
- **Starter, `autark8s update`, and `update-journey` (`cli/internal/project/autark8s.yaml`, `cli/internal/update/`, `tests/update-journey/`).** `autark8s init` writes `certificates.issuers.letsencrypt-dns01` in `autark8s.yaml`. Under the `"v0.2.2"` snapshot, `autark8s update` rewrites `v0.2.1`'s changed header lines with `RenameText` and migrates `dns.acme_email` with `yamledit` (appending `certificates` after `dns` to preserve the file's header `HeadComment`, carrying comments on `acme_email`, deleting null/empty `dns.acme_email` without adding `certificates`, and failing if non-empty `dns.acme_email` coexists with any `certificates` block). `cli/tests/updatejourney/main.go` selects `makeScript` using `r.Next` for `next`, paired with `tests/update-journey/make/v0.2.2` and `tests/update-journey/unreleased/` scripts matching the release notes.
- **Derived cluster manifests (`cli/internal/entail/`).** `external-dns` runs its own in-pod `adi-bridge webhook` sidecar, while the standalone `controllers/adi-bridge` RFC 2136 Deployment, `adi-bridge-tsig.sops.yaml`, and `configs/generated/` serve cert-manager's DNS-01 solvers alone:
  - When a cluster has written DNS providers **and** `certificates.issuers` is present (`hasSolvers`): `controllers/generated/` includes `controllers/adi-bridge` and `adi-bridge-patch.yaml`, `readTSIG` and `noteDNSEntries` manage `adi-bridge-tsig.sops.yaml` in `controllers/` and `configs/` plus `generated` in `configs/kustomization.yaml`, and `configs/generated/` holds `clusterissuers.yaml` (one `ClusterIssuer/<name>` per issuer in sorted name order, `privateKeySecretRef.name: <name>-account`, inline RFC 2136 `solvers` for the cluster's written providers) and `kustomization.yaml` (listing `clusterissuers.yaml` and `configs/letsencrypt-dns01/provider/adi`). Legacy `configs/generated/clusterissuer-patch.yaml` carries `absent: true` so upgraded `v0.2` clusters delete it.
  - When a cluster has no written DNS providers, or omits `certificates` (`!hasSolvers`): no RFC 2136 bridge, TSIG secrets, or `ClusterIssuer`s are added (`external-dns-<provider>` and `bridge.yaml` still render when written providers exist); if `configs/kustomization.yaml` already lists `generated` (`b.configsListed`), `configs/generated/kustomization.yaml` renders empty (`resources: []`) so `kustomize build` still succeeds.
  - `cluster-vars.yaml` populates `ACME_EMAIL` (`omitempty`) from `certificates.issuers.letsencrypt-dns01.acme.email` when present. Once Iteration 2 renders `clusterissuers.yaml`, `domain.go` requires an email only when a `v0.1` cluster's own `configs/kustomization.yaml` hand-lists `../../autark8s/configs/letsencrypt-dns01`, pointing both that refusal and the `dns-vars.yaml` `ACME_EMAIL` refusal to `certificates.issuers.letsencrypt-dns01`.
- **Trust boundaries.** `certificates.issuers` holds public configuration committed in clear in `autark8s.yaml`. Account private keys (`<name>-account`) are generated in-cluster by cert-manager in `cert-manager`, DNS-01 challenges reuse sops-encrypted `adi-bridge-tsig`, and URL/email validation forbids userinfo and Flux `${` substitution.
- **Reused.** `$defs/dnsProviderName` and `$defs/stateBackend`'s single-key union shape in `project.schema.json`; `entail`'s multi-document `render`, ADI solver builder, `readTSIG`, and `absent: true` cleanup; `configs/letsencrypt-dns01/provider/adi` and `cert-manager`'s `world` egress policy; `yamledit` and `RenameText` in `cli/internal/update/`; `cli/genflows`'s `ClusterIssuer` extraction from `addedFiles`; and the dev platform's `step-ca` and RFC 2136 services.
- **Costly-to-reverse choices not already in [decisions.md](decisions.md):**
  - **Rendering full `ClusterIssuer` manifests in `configs/generated/clusterissuers.yaml`** (Iteration 2) rather than Kustomize-patching `kubernetes/configs/letsencrypt-dns01`. _Alternative:_ per-issuer Kustomize overlays patching a base manifest. _Why not:_ Kustomize cannot instantiate one base multiple times under distinct names without a generated subfolder per issuer, whereas one multi-document `clusterissuers.yaml` matches `lb-pools.yaml` and `storage-classes.yaml`.

## Iterations

### 1. `certificates.issuers` schema, reader, `init`, and `autark8s update` migration

- **Outcome:** New and updated projects state their ACME DNS-01 issuers under `certificates.issuers` in `autark8s.yaml` instead of `dns.acme_email`, migrated automatically by `autark8s update` (`v0.2.2`) with zero cluster manifest churn.
- **Holds:** `certificates.issuers` in `project.schema.json` and `cli/internal/project/ReadCertificates` (retiring `dns.acme_email` with an actionable refusal); `cli/internal/entail/domain.go` reading `letsencrypt-dns01`'s email via `ReadCertificates` for `cluster-vars.yaml` (and refusing non-`letsencrypt-dns01` issuers/servers on bridged clusters until Iteration 2 renders `clusterissuers.yaml`, so no declared issuer is silently ignored); `autark8s init` starter and output; `"v0.2.2"` snapshot in `cli/internal/update/` (`RenameText` + `yamledit`, updated `left_behind_test.go`); `cli/tests/updatejourney/main.go` selecting `makeScript` by `r.Next` for `next`, `tests/update-journey/make/v0.2.2`, and `tests/update-journey/unreleased/02-state-the-domain.sh`; migrated `examples/reference/autark8s.yaml`, `fixture-projects/*/autark8s.yaml`, `web-docs/flows*`, `docs/project/settings.md`, `docs/runbooks/move-a-cluster-off-dns-tf.md`, and a `Changed` release note.
- **Shown by:** `mise run update-journey` passes both ways (`v0.1.0 -> v0.2.1 -> v0.2.2` and `v0.1.0 -> v0.2.2`), `mise run test`, `scripts/check-fixture`, and `mise run 'check:{landing-flows,release-notes,format,docs-fences,web-docs}'` pass. `Proven live: no` (workstation schema, CLI reader, and `autark8s update` file migration only; rendered cluster manifests are byte-for-byte unchanged).
- **Watch:**
  - Share URL and email regexes (forbidding `$` and `"`) between `project.schema.json` and Go.
  - Append `certificates` after `dns` in `yamledit` (preserving the 18-line header `HeadComment` on `dns`), check `node.Tag == "!!null"` before migrating `dns.acme_email`, and avoid settled `v0.1.0` comment lines as context in `RenameText`.
  - Keep `entail`'s refusal on custom issuers/servers explicit in Iteration 1 so a declared non-Let's-Encrypt issuer is never silently dropped before Iteration 2 lands.

### 2. `autark8s cluster sync` renders `ClusterIssuer`s from `certificates.issuers`

- **Outcome:** Clusters render a Ready `ClusterIssuer/<name>` wired to the ADI-bridge DNS-01 solvers for every issuer declared in `certificates.issuers` (any server URL, optional email, multiple issuers side by side), unblocking [#147](https://github.com/a-h-i/autark8s/issues/147).
- **Holds:** `cli/internal/entail/dns.go` and `domain.go` replacing `clusterissuer-patch.yaml` (`absent: true`) and Iteration 1's temporary guard with `configs/generated/clusterissuers.yaml` and gating the RFC 2136 `adi-bridge` Deployment/TSIG secrets on `hasSolvers`; re-synced `examples/reference/` and `web-docs/flows.json`; `tests/update-journey/unreleased/01-sync-clusters.sh`; updated `docs/{capabilities/dns-and-certificates.md,quickstart.md,project/dns.md,project/kubernetes.md}`, `design/{dns.md,ingress.md,settings-and-configuration.md,the-project-model.md}`, `mise-tasks/tests/manage-clusters/dns-components`, and an `Added` release note (noting `autark8s cluster sync` updates `configs/generated/`).
- **Shown by:**
  - _Checks:_ `mise run update-journey`, `mise run test`, `scripts/check-fixture`, and `mise run 'check:{landing-flows,release-notes,format,docs-fences,web-docs}'` pass (`kubeconform -strict` validates single, multiple, email-less, and zero issuers).
  - _Live:_ on the dev platform in an isolated namespace, a cluster with `rfc2136` writer credentials and a custom issuer under `certificates.issuers` pointing at the namespace's `step-ca` (with a test-only `caBundle` patch in `configs/kustomization.yaml` until [#147](https://github.com/a-h-i/autark8s/issues/147)) reconciles `infra-configs` and `ClusterIssuer/<name>` to `Ready=True` and issues a `Ready=True` DNS-01 `Certificate` signed by `step-ca`.
- **Watch:**
  - Omit `spec.acme.email` (`omitempty`) when unset, and keep `configs/letsencrypt-dns01/provider/adi` listed when `hasSolvers` is true so `cert-manager-to-adi-bridge` egress stays open.
  - Emit empty `configs/generated/kustomization.yaml` (`resources: []`) when `!hasSolvers && b.configsListed` so `kustomize build` never fails on an existing `- generated` entry.
  - In the live run: stamp `autark8s-dns-rfc2136` with `-ldflags "-X main.version=0.1.0"`, encrypt `controllers/dns-main.sops.yaml` as `v1/Secret` `external-dns/dns-main` under `.sops.yaml`'s cluster rule, put the test-only `caBundle` patch in `configs/kustomization.yaml` (never under `configs/generated/`), and request a `Certificate` name under `small.<suffix>`.

## Calls made without the user

1. Add a temporary refusal in Iteration 1's `entail` for issuers other than `letsencrypt-dns01` at Let's Encrypt production (removed in Iteration 2) so `cluster sync` never silently ignores a custom issuer before Iteration 2 lands.
2. Render `ClusterIssuer`s directly as `configs/generated/clusterissuers.yaml` in Iteration 2 (plus `configs/letsencrypt-dns01/provider/adi` for the network policy) instead of Kustomize-patching `kubernetes/configs/letsencrypt-dns01`.
3. Require `minProperties: 1` on `certificates.issuers` (projects with no ACME issuer omit `certificates`), and gate the RFC 2136 `adi-bridge` Deployment, TSIG secrets, and `configs/generated/` in Iteration 2 on having both a written DNS provider and at least one ACME issuer.
4. Reserve the issuer name `selfsigned` in `certificates.issuers` so an ACME issuer cannot collide with `kubernetes/configs/selfsigned-issuer`.
5. Keep deriving `ACME_EMAIL` in `cluster-vars.yaml` from `certificates.issuers.letsencrypt-dns01.acme.email` while `kubernetes/configs/letsencrypt-dns01` remains in the tree for `v0.1` clusters (`fixture-projects/forgejo/`).

## Left to the builder

- Exact Go type and file organisation under `cli/internal/project/`, `cli/internal/entail/`, and `cli/internal/update/`.
- Exact regexes for `acme.server` and `acme.email`, provided they are shared between `project.schema.json` and Go and enforce the rules above.
- Whether Iteration 2's live proof runs as an extension of `tests/e2e/cluster.sh` or on a kept dev-platform cluster in its own namespace, provided the exact commands and observed `ClusterIssuer`/`Certificate` readiness are recorded on [#1338](https://github.com/a-h-i/autark8s/issues/1338).
