Status: approved 2026-12-26

# `autark8s cluster sync` renders `ClusterIssuer`s from `certificates.issuers`

Iteration 2 of [the plan](../design.md#2-autark8s-cluster-sync-renders-clusterissuers-from-certificatesissuers).

## Scenarios

**A cluster writing DNS renders a `ClusterIssuer` for every declared ACME issuer**

- **Given** a cluster with DNS writer credentials in a project whose `certificates.issuers` declares one or more ACME DNS-01 issuers — including non-Let's-Encrypt `server` URLs (such as Let's Encrypt staging or a company ACME server), a project without `letsencrypt-dns01`, and an issuer with no `email`
- **When** I run `autark8s cluster sync <cluster> --files-only`
- **Then** `configs/generated/clusterissuers.yaml` renders one `ClusterIssuer/<name>` per declared issuer in name order, with `privateKeySecretRef` `<name>-account`, the declared `server`, `email` only when set, and the cluster's ADI-bridge DNS-01 solvers; `configs/generated/` keeps the `cert-manager`-to-`adi-bridge` network policy and removes any legacy `clusterissuer-patch.yaml`; `cluster-vars.yaml` sets `ACME_EMAIL` only when `letsencrypt-dns01.acme.email` is set; and `autark8s check` passes
- **Level:** unit and project check (`kustomize` with `kubeconform -strict`, `substitution`, `cluster-files`)

**A live cluster issues a DNS-01 certificate through a declared non-Let's-Encrypt ACME issuer**

- **Given** a dev-platform cluster with RFC 2136 DNS writer credentials, `certificates.issuers` declaring only a custom ACME DNS-01 issuer pointing at the namespace's `step-ca` ACME directory (no `letsencrypt-dns01`), and a test-only `caBundle` patch in `configs/kustomization.yaml` until [#147](https://github.com/a-h-i/autark8s/issues/147)
- **When** what `autark8s cluster sync` writes is pushed, Flux reconciles the cluster, and a `Certificate` referencing that `ClusterIssuer` is applied for a name in the cluster's DNS zone
- **Then** `infra-controllers`, `infra-configs`, and `ClusterIssuer/<name>` reconcile to `Ready`, and the `Certificate` reaches `Ready` with a TLS `Secret` signed by `step-ca`
- **Level:** live on the dev platform

**A cluster writing DNS with no ACME issuer renders `external-dns` without DNS-01 solver components**

- **Given** a cluster with DNS writer credentials in a project that omits `certificates` (including one whose `configs/kustomization.yaml` already lists `generated`)
- **When** I run `autark8s cluster sync <cluster> --files-only`
- **Then** `controllers/generated/` still renders `external-dns` and `bridge.yaml` without the standalone RFC 2136 `adi-bridge` Deployment or its patch, no new `adi-bridge-tsig.sops.yaml` secrets or `ClusterIssuer` manifests are written (and any previously generated `clusterissuers.yaml` or `clusterissuer-patch.yaml` is removed), `configs/generated/kustomization.yaml` stays valid with `resources: []` when `configs/kustomization.yaml` lists `generated`, and `autark8s check` passes
- **Level:** unit and project check (`kustomize`, `cluster-files`)

**A legacy `v0.1` cluster listing `configs/letsencrypt-dns01` keeps `ACME_EMAIL` alongside custom issuers**

- **Given** a `v0.1` cluster whose `configs/kustomization.yaml` lists `configs/letsencrypt-dns01`, in a project where `certificates.issuers.letsencrypt-dns01` sets Let's Encrypt's production server and an `email` and `certificates.issuers` also declares custom issuers for other clusters
- **When** I run `autark8s cluster sync <cluster> --files-only`
- **Then** `cluster-vars.yaml` gets `ACME_EMAIL` from `certificates.issuers.letsencrypt-dns01.acme.email`, no `configs/generated/clusterissuers.yaml` is written for that cluster, and `autark8s check` passes
- **Level:** unit and fixture check

**A legacy `v0.1` cluster listing `configs/letsencrypt-dns01` refuses a missing email or non-production server**

- **Given** a `v0.1` cluster whose `configs/kustomization.yaml` lists `configs/letsencrypt-dns01` when `certificates` is omitted, `letsencrypt-dns01.acme.email` is unset, or `letsencrypt-dns01.acme.server` is not `https://acme-v02.api.letsencrypt.org/directory` (or `kubernetes/settings/dns-vars.yaml` still sets `ACME_EMAIL`)
- **When** I run `autark8s cluster sync <cluster> --files-only`
- **Then** sync fails naming `certificates.issuers.letsencrypt-dns01`, and no cluster files are updated
- **Level:** unit

**Upgrading a `v0.2` project replaces `clusterissuer-patch.yaml` with `clusterissuers.yaml` automatically**

- **Given** an existing `v0.2` project with a cluster writing DNS whose `configs/generated/` holds `clusterissuer-patch.yaml`
- **When** I run `autark8s update`
- **Then** `configs/generated/clusterissuer-patch.yaml` is deleted, `configs/generated/clusterissuers.yaml` and the updated `configs/generated/kustomization.yaml` are written automatically, `autark8s check` passes immediately without needing a manual `autark8s cluster sync` step, and a `v0.1.0` project upgraded either straight to the current version or via the latest release converges to the same files as a newly initialized project with the same edits
- **Level:** unit for the `"v0.2.4"` `configs/generated/` update migration and `entail`'s `absent: true` cleanup; end-to-end file journey (`mise run update-journey`) for both upgrade paths

## How they are shown

Each file-level scenario's outcome fits in a direct assertion on rendered cluster manifests, `autark8s check`, or CLI refusal output, and no repository hook or permission protects a separate acceptance-test path from builder edits yet (`docs/contributing/test-writing-guide.md` §1–§2). No standalone acceptance test files are written: duplicating CLI or check suites would test the same behaviour twice without enforcing independence. Instead, the builder's outer-interface tests, `mise run update-journey`, and the live dev-platform `step-ca` proof demonstrate each outcome, and review reads them directly against these scenarios:

- **Unit, script, and project-check tests (`mise run test`, `scripts/check-fixture`):** run `autark8s cluster sync --files-only`, `autark8s update`, and `autark8s check` (`kustomize` with `kubeconform -strict`, `substitution`, `cluster-files`) across single, multiple, custom-URL, email-less, and zero issuers, upgraded `v0.2` `configs/generated/` folders, and legacy `v0.1` clusters (`fixture-projects/forgejo/`).
- **Two-way upgrade journey (`mise run update-journey`):** takes a seeded `v0.1.0` project along both `v0.1.0 -> latest -> current` and `v0.1.0 -> current`, runs the release notes' manual steps, and verifies zero file differences (with `"v0.2.4"`'s `autark8s update` automatically migrating `configs/generated/clusterissuer-patch.yaml` to `clusterissuers.yaml` on the `latest -> current` leg) against a newly initialized project with the same edits.
- **Docs, landing-flow, and release-note checks (`mise run 'check:{landing-flows,release-notes,format,docs-fences,web-docs}'`):** verify the re-synced `examples/reference/` manifests, `web-docs/flows.json`, updated adopter and design pages (removing Iteration 1's temporary production-only limit from `docs/project/settings.md` and `docs/releases/unreleased/certificate-issuers.yaml`), and the `unreleased/` release notes.
- **Live (`dev-platform` in an isolated namespace):** reconciles a cluster with RFC 2136 DNS writer credentials and a custom `step-ca` ACME DNS-01 issuer (with a test-only `caBundle` patch in `configs/kustomization.yaml` and no `letsencrypt-dns01`) to `Ready` on `infra-controllers`, `infra-configs`, and `ClusterIssuer/<name>`, and issues a `Ready` DNS-01 `Certificate` whose TLS `Secret` is signed by `step-ca`.

## Not covered

- **Trusting a private ACME server's CA without a manual `caBundle` patch (`spec.acme.caBundle` / `trust.roots`):** stays in [#147](https://github.com/a-h-i/autark8s/issues/147), which Iteration 2 unblocks.
- **Shipped apps' hardcoded `letsencrypt-dns01` `issuerRef`s (`kubernetes/apps/{forgejo,lgtm,radar}/certificate.yaml`) and HTTP-01 solvers:** out of scope ([outline](../outline.md#out-of-scope); [decisions](../decisions.md#leave-shipped-apps-issuerref-and-http-01-out-of-scope)).
- **Settings schema validation, `autark8s init`, and `autark8s update`'s `autark8s.yaml` migration:** specified and proven in [Iteration 1](1-schema-reader-and-update-scenarios.md).
- **Per-provider DNS zone nesting and exclusion rules inside solver selectors:** unchanged existing DNS solver behaviour already covered by the cluster sync unit suites.
