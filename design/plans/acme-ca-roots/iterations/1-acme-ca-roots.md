# Iteration 1 working plan: ACME issuer `ca_roots`

- **Files:**
  - `cli/internal/check/home/share/schemas/project.schema.json`: extract `#/$defs/rootFiles` and reference from `trust.roots` and `$defs/certificateIssuer.properties.acme.properties.ca_roots`.
  - `cli/internal/check/home/check.d/trust-roots.sh`: run `explode(.)`, check both `trust.roots` and `certificates.issuers.*.acme.ca_roots`, report missing files per field and existing-file problems once per path.
  - `cli/internal/trustroots/trustroots.go`: decouple from `cli/internal/project` (`yaml.Unmarshal` directly in `Read`), export `Bundle(root, field string, list any) ([]byte, error)` with X.509 checking (`verifyX509: false` internal to `Inventory`).
  - `cli/internal/project/certificates.go`: add `ACMEIssuer.CABundle []byte`, decode optional `ca_roots` in `parseACMEIssuer` (refusing explicit `null`, `[]`, non-list via `yamledit.Deref`), call `trustroots.Bundle` in `ReadCertificates` in `Names()` order with unwrapped errors.
  - `cli/internal/entail/dns.go`: add `CABundle string` (`yaml:"caBundle,omitempty"`) to `spec.acme` in `clusterIssuerDocs`, base64-encoding non-empty `a.CABundle`.
  - `cli/internal/project/autark8s.yaml`, `examples/reference/autark8s.yaml`, `fixture-projects/{small,forgejo}/autark8s.yaml`: update the `certificates.issuers.<name>.acme:` header line to mention optional `ca_roots`.
  - `cli/internal/update/snapshot.go`, `cli/internal/update/certificate_issuers.go` (unchanged), `cli/internal/update/certificate_issuers_test.go`: add `"v0.2.5"` `RenameText` step for the header line; update `TestUpdateV023MigratesV022HeaderAndMatchesInitHeader` to apply `"v0.2.5"` too.
  - Tests: `cli/internal/trustroots/trustroots_test.go`, `cli/internal/project/certificates_test.go`, `cli/internal/entail/dns_test.go`, `cli/internal/update/certificate_issuers_test.go`, `mise-tasks/tests/manage-projects/check`, `mise-tasks/tests/manage-projects/inventory`, `mise-tasks/tests/manage-clusters/dns-components`.
  - Docs & design: `docs/{project/settings.md,project/dns.md,capabilities/dns-and-certificates.md,capabilities/trusted-roots.md}`, `design/{dns.md,trusted-roots.md,dev-platform.md,research/private-ca-callers.md,research/cert-manager.md}`, `design/plans/trusted-roots/outline.md`, `docs/releases/unreleased/acme-ca-roots.yaml`.
- **Steps (in build order):**
  1. Schema + `trust-roots.sh` + bats tests (`manage-projects/check`), commit, push, open draft PR against `main`.
  2. `trustroots.Bundle` decoupling + `project.ReadCertificates` + Go/bats tests (`unit:cli`, `manage-projects/inventory`).
  3. `ClusterIssuer.spec.acme.caBundle` + starter header + `"v0.2.5"` update step + Go/bats tests (`unit:cli`, `manage-clusters/dns-components`).
  4. Docs, design pages, `design/plans/trusted-roots/outline.md`, and `docs/releases/unreleased/acme-ca-roots.yaml`.
  5. Full verification (`mise run check`, `unit:cli`, touched bats suites, `scripts/check-fixture`, `update-journey`) and comment proof on `#147`.
  6. Live dev-platform `step-ca` DNS-01 proof (zero Kustomize patches), comment proof on `#147`, remove namespace and temp files.
  7. Graduate plan folder (delete `design/plans/acme-ca-roots/`), verify zero `acme-ca-roots` matches, rebase onto `origin/main` if moved, mark PR ready.
- **What could bite:**
  - `ca_roots:` (explicit YAML `null`), `ca_roots: []`, non-list, scalar/alias to non-list, duplicate items in `ca_roots`, `[1]`, `[""]`.
  - `yq` in `trust-roots.sh` with YAML aliases (`&roots` / `*roots`), missing files (reported per field), bad existing files (reported once per unique path), paths with `|` / `&` / spaces, omitted/null/non-mapping `certificates` or `acme`.
  - `trustroots.Bundle` error prefix parity (`<path>: <problem>` bare and `autark8s.yaml: <field> must be a list of paths`, unwrapped outside `parseCertificates`).
  - Multiple issuers with failing `ca_roots`: `ReadCertificates` fails on the first failing issuer in sorted `Names()` order.
  - Private key material sentinel check in failure outputs.
  - `update-journey` header check and `TestUpdateV023MigratesV022HeaderAndMatchesInitHeader`.
  - `tests/scripts/fixtures/ingest-update/project/autark8s.yaml` must stay at its historical header (do not edit).
- **Trust boundaries:** Public CA certificates in clear, project-relative only; no absolute/`..` paths, no escaping symlinks, UTF-8 only, `CERTIFICATE` blocks only, X.509 parsed in Go; base64 `[A-Za-z0-9+/=]` prevents Flux `postBuild` substitution interference.
- **Where it will be described:** `docs/project/settings.md`, `docs/project/dns.md`, `docs/capabilities/dns-and-certificates.md`, `docs/capabilities/trusted-roots.md`, `design/dns.md`, `design/trusted-roots.md`, `design/dev-platform.md`, `design/research/private-ca-callers.md`, `design/research/cert-manager.md`, `docs/releases/unreleased/acme-ca-roots.yaml`.
- **Choices this plan makes:**
  - Return `caRoots map[string]any` separately from `parseCertificates` so `ACMEIssuer` exposes only `CABundle []byte` with no raw YAML field.
  - Emit field and path on alternating lines in `trust-roots.sh` (`yq`) so paths containing tabs, spaces, `|`, or `&` are handled cleanly (schema forbids `\n`).
  - Deduplicate content checks in `trust-roots.sh` with a bash 5 associative array keyed by path string `$f`.
