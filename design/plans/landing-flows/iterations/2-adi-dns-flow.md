Status: approved 2026-12-20

# Iteration 2: ADI DNS flow in `autark8s`

**Plan:** [README.md](../README.md) · **Design:** [design.md](../design.md)

## Goal

Add the real v0.2 ADI DNS workflow (`Use another DNS provider`) to `web-docs/flows/` and `web-docs/flows.json` by running `autark8s cluster sync ci --files-only` offline against an ADI-configured copy of `examples/reference/` with a real in-repo ADI driver and real SOPS encryption—requiring **zero changes in `autark8s.org`**.

## Scenario choice

- **File:** `web-docs/flows/03-use-another-dns-provider.yaml` (`order: 3`, `id: use-another-dns-provider`, `label: Use another DNS provider`, `badge: v0.2`, `cluster: ci`).
- **Provider:** `bind` using the built-in `rfc2136` driver (`server: ns1.example.com`, zones `infra.example.com` and `apps.example.com`), representing a self-hosted BIND, Knot, or PowerDNS server (with Route 53, Azure DNS, Google Cloud DNS, or a custom ADI driver following the same workflow).
- **Why `rfc2136` on `ci`:**
  1. Directly reinforces the sovereignty positioning (_"Your servers. Your cloud. Your rules."_)—zero cloud DNS required.
  2. `ci` in `examples/reference/` has no legacy `infra:external-dns` or `infra:cert-manager` component, so `entail`'s `refuseOwnDNS` check passes cleanly and every file touched by `cluster sync` is `A` or `M` (matching `autark8s.org/scripts/content/flows.ts` with zero site changes).
  3. `adi/drivers/rfc2136` depends only on `miekg/dns` and `adi/sdk`, keeping `go build` fast (<1s) in `check-platform`, `test-go`, and `tests/scripts/check.bats`.
- **Command:** `autark8s cluster sync ci --files-only` (offline: queries the real `autark8s-dns-rfc2136` driver for `Version` and `Capabilities`, renders `controllers/generated/` and `configs/generated/`, encrypts both `adi-bridge-tsig.sops.yaml` Secrets with `sops` against `examples/reference/.sops.yaml`, and updates `controllers/kustomization.yaml` and `configs/kustomization.yaml`).

## Design decisions

1. **Declarative pre-command `setup` in `web-docs/flows.schema.json`:**
   Add an optional `setup` object to scenarios, applied to the temp copy of `examples/reference/` **before** `initGitRepo` (so the diff captures only what the CLI command itself produces):
   - `drivers`: list of `{ name, version }` objects. `cli/genflows` builds `<root>/adi/drivers/<name>/cmd/autark8s-dns-<name>` with `-ldflags "-X main.version=<version>"` (pinned to the released tag `0.1.0` so `ghcr.io/a-h-i/autark8s/adi-driver-rfc2136:0.1.0` is real and deterministic on shallow checkouts) into a temp bin directory prepended to `PATH`.
   - `yaml_merge`: map of relative YAML path → mapping whose top-level keys replace/add keys in the existing file (keeps `examples/reference/autark8s.yaml`'s `admins`, `clusters`, `repo`, and `state` in sync with `.sops.yaml`, overriding only `dns:` and adding `dns.app_zones` to `topology/clusters/ci.yaml`).
   - `files`: map of relative path → string content, creating prerequisite files before `git commit` (specifically `kubernetes/ci/controllers/dns-bind.sops.yaml`, the cluster's writer Secret).
2. **Deterministic diff excerpts for real SOPS-encrypted files:**
   `cluster sync ci --files-only` genuinely invokes `sops` to generate and encrypt both `adi-bridge-tsig.sops.yaml` files using the public age recipients in `examples/reference/.sops.yaml` (offline, no private key). Because `rand.Read` + SOPS AES-GCM nonces and `lastmodified` change on every run, `cli/genflows` verifies the added `*.sops.yaml` file contains a real `sops:` block and deterministically renders its diff excerpt: cleartext `apiVersion`/`kind`/`metadata`, `ENC[AES256_GCM,...]` for encrypted scalar values, and `# sops metadata omitted (encrypted with age recipients from .sops.yaml)`.
3. **Nested generated kustomizations & hidden components in `cli/genflows/resources.go`:**
   - Add `adi-bridge: { label: ADI bridge, layer: services }` to `web-docs/components.yaml`.
   - Preserve `hidden: true` entries from `web-docs/components.yaml` in a hidden set so `letsencrypt-dns01` is omitted from component pills while still contributing `ClusterIssuer/letsencrypt-dns01` and `CiliumNetworkPolicy` to `resources`.
   - Walk newly created (`status: A`) kustomizations under `kubernetes/<cluster>/` (`configs/generated/kustomization.yaml`, `controllers/generated/external-dns-bind/kustomization.yaml`), apply `nameSuffix` to their extracted resources (`HelmRelease/external-dns-bind`), skip local folder pointers (`generated`, `external-dns-bind`) whose own `kustomization.yaml` is part of the diff from component pills, and record newly added `configMapGenerator` entries (`ConfigMap/adi-bridge` in `external-dns`).

## File changes

| File                                              | Change                                                                                                                                                                                                                                                            |
| ------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `web-docs/flows.schema.json`                      | Add optional `setup` (`drivers`, `yaml_merge`, `files`) with strict validation (`additionalProperties: false`, path/driver-name patterns).                                                                                                                        |
| `web-docs/components.yaml`                        | Add `adi-bridge: { label: ADI bridge, layer: services }`.                                                                                                                                                                                                         |
| `web-docs/flows/03-use-another-dns-provider.yaml` | New scenario for `ci` + `rfc2136` (`autark8s cluster sync ci --files-only`).                                                                                                                                                                                      |
| `cli/genflows/generate.go`                        | Support `setup` (`drivers`, `yaml_merge`, `files`), temp driver build + `PATH` injection, and deterministic SOPS excerpt formatting (verifying real `sops:` metadata).                                                                                            |
| `cli/genflows/resources.go`                       | Respect `hidden: true` components, walk added nested kustomizations with `nameSuffix`, skip local nested kustomization pointers as components, and collect `configMapGenerator` `ConfigMap` resources.                                                            |
| `cli/genflows/genflows_test.go`                   | Assert all 3 flows, byte-identical determinism across two runs (including real SOPS encryption), real `adi-bridge` / `external-dns-bind` / `letsencrypt-dns01` / `adi-bridge-tsig` resources, and failure cases (invalid `setup` path traversal, missing driver). |
| `web-docs/flows.json`                             | Regenerated via `mise run landing-flows` (now 3 CLI flows).                                                                                                                                                                                                       |
| `web-docs/README.md`                              | Document optional `setup` in the `flows/` section.                                                                                                                                                                                                                |

## Verification

1. `mise run landing-flows` twice → byte-identical `web-docs/flows.json`.
2. `mise run check-platform -- --only landing-flows --only format --only web-docs --only diagrams --only gitleaks`.
3. `mise run schema-lint`, `mise run lint-go`, `mise run test-go`, `bats tests/scripts/check.bats -f landing-flows`.
4. Rebuild `autark8s.org` (`#54` branch) locally against this checkout (`AUTARK8S_REPO=<checkout> AUTARK8S_REFS=main`) with **zero edits in `autark8s.org`** → `bun run content && bun run build && bun run check:dist && E2E_PORT=4334 bun run e2e`, and visually verify all 4 tabs (`Add an app`, `Add a component`, `Use another DNS provider`, `Lose a host`) render cleanly in dark and light themes.
5. Independent review (Round 1 + Round 2 if needed) via PR on `a-h-i/autark8s`.
