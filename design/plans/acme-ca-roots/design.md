# ACME issuer CA roots in `autark8s.yaml`: design

Status: approved 2026-12-27

**Outline:** [outline.md](outline.md). **Decisions:** [decisions.md](decisions.md). **Findings:** [findings.md](findings.md).

## Goals

- An ACME DNS-01 issuer in `autark8s.yaml` may optionally declare `ca_roots: [<pem-path>, ...]`, while issuers omitting `ca_roots` keep `cert-manager`'s public system roots (`caBundle` omitted).
- `trust.roots` and `certificates.issuers.<name>.acme.ca_roots` share one schema definition, one static `trust-roots` check, and one Go PEM/path/X.509 bundle reader with identical error formatting and YAML alias support.
- `autark8s cluster sync` renders base64-encoded `spec.acme.caBundle` in `configs/generated/clusterissuers.yaml` for issuers with `ca_roots`, requiring no hand-written Kustomize patch and no migration of existing settings or generated cluster files.

## Architecture

```text
autark8s.yaml
  trust.roots ──────────────────────┐
  certificates.issuers.<name>.acme  ├──► shared #/$defs/rootFiles (project.schema.json)
    └── ca_roots: [trust/root.pem] ─┤    shared check_trust_roots (trust-roots.sh, explode(.))
                                    └──► cli/internal/trustroots.Bundle(root, field, list)
                                           │
                                           ├──► trustroots.Read ──► controllers/generated/trust-roots.yaml
                                           └──► project.ReadCertificates (CABundle []byte)
                                                  └──► entail.RenderClusterIssuers
                                                         └──► configs/generated/clusterissuers.yaml
                                                                spec.acme.caBundle (base64 PEM, omitempty)
```

- **Schema and static check (`project.schema.json`, `cli/internal/check/home/check.d/trust-roots.sh`).** Extract `#/$defs/rootFiles` (`array`, `minItems: 1`, `uniqueItems: true`, non-empty relative path strings without `..`) and reference it from both `trust.roots` and `$defs/certificateIssuer`'s `acme.properties.ca_roots`. In `trust-roots.sh`, run `explode(.)` first so YAML aliases (`*roots`) are expanded, check every path in `trust.roots` and `certificates.issuers.*.acme.ca_roots`, report a missing file once per listing field (`<path>: <field> names it, but there is no such file`), and report file-content / symlink problems once per unique file. As with `trust.roots` today, `trust-roots.sh` checks path, UTF-8, and PEM syntax, while X.509 parsing runs in `cluster sync` (and `check --only cluster-files`).
- **Shared Go PEM/X.509 validator (`cli/internal/trustroots/`, `cli/internal/project/certificates.go`).** Remove `trustroots`'s import of `project` by decoding `struct{ Trust struct{ Roots any } }` directly with `yaml.Unmarshal` inside `trustroots.Read(root)` (which resolves YAML aliases automatically), and export `Bundle(root, field string, list any) ([]byte, error)` checking X.509 (keeping `verifyX509: false` internal to `Inventory` and keeping `listed`'s duplicate-dropping behaviour identical for both fields). Keep `parseCertificates` pure YAML (decoding optional `ca_roots` into `any` after `yamledit.Deref`, refusing an explicit `ca_roots:` `null` or empty/non-list value when the `ca_roots` key is present), and after `parseCertificates` succeeds, have `ReadCertificates(root)` call `trustroots.Bundle` for each issuer with `ca_roots` in `Names()` order, storing raw cleaned PEM bytes on `ACMEIssuer.CABundle` (`[]byte`) and returning any `trustroots` error unwrapped (stopping at the first failing issuer in sorted name order) so its error lines match `trust-roots.sh` and `trustroots.Read` verbatim.
- **Derived `ClusterIssuer` rendering and starter header (`cli/internal/entail/dns.go`, `cli/internal/project/autark8s.yaml`, `cli/internal/update/`).** `clusterIssuerDocs` adds `CABundle string` (`yaml:"caBundle,omitempty"`) to `spec.acme`, base64-encoding `a.CABundle` with `base64.StdEncoding.EncodeToString` when non-empty and omitting it otherwise. Update line 9 of `cli/internal/project/autark8s.yaml` (and `examples/reference/autark8s.yaml`, `fixture-projects/*/autark8s.yaml`) to mention optional `ca_roots`, paired with a `RenameText` step under `"v0.2.5"` in `cli/internal/update/snapshot.go` (since `v0.2.4` is already tagged) so `mise run update-journey` stays at zero differences.
- **Trust boundaries.** `ca_roots` files are public CA certificates committed in clear inside the project repository; `trustroots` and `trust-roots.sh` reject absolute paths, `..` traversal, symlinks resolving outside the project root, non-UTF-8 files, and any non-`CERTIFICATE` PEM block without printing key contents. Base64 output contains `[A-Za-z0-9+/=]` only, so Flux `postBuild` variable substitution in `infra-configs` cannot alter it, and `gitleaks` does not flag base64 CA certificates in `ClusterIssuer`.
- **Reused.** `cli/internal/trustroots` PEM/X.509 parser, `cli/internal/check/home/check.d/trust-roots.sh`, `cli/internal/yamledit.Deref`, `entail.RenderClusterIssuers`, `RenameText` in `cli/internal/update/`, and `dev-platform`'s `step-ca` and RFC 2136 services.

## Iterations

### 1. ACME issuer `ca_roots` renders `ClusterIssuer.spec.acme.caBundle`

- **Outcome:** Projects with a private ACME DNS-01 server declare `ca_roots` on that issuer in `autark8s.yaml`, and `autark8s cluster sync` renders a `Ready` `ClusterIssuer` with `spec.acme.caBundle` and issues certificates without any manual Kustomize patch, closing [#147](https://github.com/a-h-i/autark8s/issues/147).
- **Holds:** Shared `#/$defs/rootFiles` and optional `acme.ca_roots` in `project.schema.json`; `trust-roots.sh` checking `ca_roots` and YAML aliases (`explode(.)`); `cli/internal/trustroots.Bundle` decoupled from `project` and called by `project.ReadCertificates`; `spec.acme.caBundle` (`omitempty`) in `cli/internal/entail/dns.go`; updated `autark8s.yaml` starter header comment + `"v0.2.5"` `RenameText` step in `cli/internal/update/` (and `raise_test.go`); updated `docs/{project/settings.md,project/dns.md,capabilities/dns-and-certificates.md,capabilities/trusted-roots.md}`, `design/{dns.md,trusted-roots.md,dev-platform.md,research/private-ca-callers.md,research/cert-manager.md}`, `design/plans/trusted-roots/outline.md:37`, and an `Added` release note in `docs/releases/unreleased/`.
- **Shown by:**
  - _Checks:_ `mise run check`, `mise run test` (including `unit:cli`, `manage-projects:check`, `manage-projects:inventory`, `manage-clusters:dns-components`), `scripts/check-fixture`, and `mise run update-journey` pass (`kubeconform -strict` validates `ClusterIssuer` with and without `caBundle`).
  - _Live:_ on the dev platform in an isolated namespace, a cluster with RFC 2136 DNS writer credentials, `trust.roots: &roots [trust/dev-root.pem]`, and `certificates.issuers.dev-ca` setting `ca_roots: *roots` pointing at the namespace's `step-ca` ACME directory (with **no** manual patch in `configs/kustomization.yaml`) reconciles `infra-controllers`, `infra-configs`, and `ClusterIssuer/dev-ca` to `Ready=True` and issues a `Ready=True` DNS-01 `Certificate` signed by `step-ca`.
- **Watch:**
  - Return `trustroots.Bundle` errors from `ReadCertificates` **unwrapped** (outside `parseCertificates`'s `"autark8s.yaml: %w"` wrapper) so multi-line file errors and `"autark8s.yaml: <field> must be a list of paths"` match `trust-roots.sh` and `trustroots.Read` verbatim.
  - Deduplicate content checks in `trust-roots.sh` when `trust.roots` and `ca_roots` reference the same file (`ca_roots: *roots`), while reporting a missing file once per field that names it; include a test with an aliased list naming a bad file.
  - Tighten `docs/capabilities/trusted-roots.md` so it states `trust.roots` (not any root in `autark8s.yaml`) deploys `trust-manager`, cross-referencing `certificates.issuers.<name>.acme.ca_roots` for `cert-manager`, and note in `docs/capabilities/dns-and-certificates.md` and `docs/project/settings.md` that `ca_roots` works on any ACME issuer key (`letsencrypt-dns01` included, when pointed at a private ACME server for the shipped apps).
  - In the dev-platform live proof: build `autark8s-dns-rfc2136` with `-ldflags "-X main.version=0.1.0"`, encrypt `controllers/dns-main.sops.yaml` as `v1/Secret` `external-dns/dns-main` under `.sops.yaml`'s cluster rule, and request a `Certificate` name under `small.<suffix>`.

## Calls made without the user

1. Decouple `cli/internal/trustroots` from `cli/internal/project` (decoding `trust.roots` directly with `yaml.Unmarshal`) and call `trustroots.Bundle` inside `project.ReadCertificates(root)` after `parseCertificates`, storing raw PEM bytes on `ACMEIssuer.CABundle` and base64-encoding in `entail` so `cluster add`, `cluster sync`, `check --only cluster-files`, and `update` all validate `ca_roots` identically without changing `entail.RenderClusterIssuers`'s signature.
2. Keep `trustroots`'s duplicate-dropping behaviour identical across `trust.roots` and `acme.ca_roots` in Go (relying on `#/$defs/rootFiles`'s `uniqueItems: true` in `topology-schema` for both) so `ca_roots: *roots` never behaves differently between the two fields.
3. Update the `autark8s.yaml` starter header comment to mention optional `ca_roots` and add a `"v0.2.5"` `RenameText` update step (`v0.2.4` is already tagged); existing settings values and generated cluster manifests require no migration.

## Left to the builder

- Exact internal helper names in `cli/internal/trustroots/` and `cli/internal/project/certificates.go`.
- Exact `yq` pipeline in `cli/internal/check/home/check.d/trust-roots.sh` to expand aliases (`explode(.)`), report missing files per field, and check each existing file's content once.
