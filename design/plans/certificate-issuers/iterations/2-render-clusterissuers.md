# Builder plan: render `ClusterIssuer`s from `certificates.issuers`

Branch: `feat/certificate-issuers-render` (branched from `docs/certificate-issuers-2-scenarios` at `84a0581a`).

**Release note / snapshot version:** `v0.2.3` is already tagged (`fd32530b`) and released on `main` (`1c1df03b`). The companion automatic migration step goes under `"v0.2.4"` in `cli/internal/update/snapshot.go`, and the release note is a new file `docs/releases/unreleased/cluster-issuers-render.yaml` (published `docs/releases/v0.2.3/certificate-issuers.yaml` stays untouched).

## Files

- `cli/internal/entail/dns.go`: gate DNS-01 solver infrastructure on `hasSolvers := len(b.providers) > 0 && len(certs.Issuers) > 0`; export `DNS01Solver`, `RenderClusterIssuers`, `RenderConfigsKustomization`, and `ClusterIssuerPatchFile` (or header constant) so `update` shares the exact rendered format; emit `configs/generated/clusterissuers.yaml`, keep `configs/letsencrypt-dns01/provider/adi` when `hasSolvers`, emit empty `configs/generated/kustomization.yaml` when `!hasSolvers && b.configsListed`, and always mark `configs/generated/clusterissuer-patch.yaml` `absent: true`.
- `cli/internal/entail/domain.go`: remove Iteration 1's temporary multi-issuer / non-production refusal on DNS-writing clusters; keep missing-email and non-production-server refusal only when `configs/kustomization.yaml` hand-lists `../../autark8s/configs/letsencrypt-dns01`.
- `cli/internal/entail/{dns_test.go,domain_test.go}`, `cli/autark8s/cmd/cluster_sync_dns_test.go`: test single, multiple, custom-URL, email-less, zero-issuer (with and without `configs/kustomization.yaml` listing `generated`), legacy `v0.1` alongside custom issuers, legacy `v0.1` refusals, and `absent: true` cleanup.
- `cli/internal/update/cluster_issuers.go`, `cli/internal/update/cluster_issuers_test.go`, `cli/internal/update/snapshot.go`: add `"v0.2.4"` `ClusterIssuers{}` step migrating each cluster's `configs/generated/clusterissuer-patch.yaml` + `kustomization.yaml` into `clusterissuers.yaml` + `kustomization.yaml` via `entail.RenderClusterIssuers` / `entail.RenderConfigsKustomization` (no DNS driver binary needed; handles missing patch as no-op, missing `certificates.issuers` safely, and rejects hand-edited patch files).
- `examples/reference/`: re-sync with built `autark8s cluster sync <cluster> --files-only` (`observability`, `production`) and regenerate `web-docs/flows.json` via `mise run landing-flows`.
- `mise-tasks/tests/manage-clusters/dns-components`: assert `clusterissuers.yaml` + `provider/adi` + `controllers/adi-bridge` instead of `configs/letsencrypt-dns01`.
- `docs/releases/unreleased/cluster-issuers-render.yaml`, `docs/{capabilities/dns-and-certificates.md,quickstart.md,project/dns.md,project/kubernetes.md,project/settings.md}`, `design/{dns.md,ingress.md,settings-and-configuration.md,the-project-model.md}`: remove Iteration 1's interim production-only limit from `docs/project/settings.md` and document multi-issuer rendering and automatic migration.
- Graduate and remove `design/plans/certificate-issuers/` once verified.

## Steps

1. Update `cli/internal/entail/{dns.go,domain.go}` and their tests (`dns_test.go`, `domain_test.go`, `cluster_sync_dns_test.go`); commit and push, open draft PR against `main`.
2. Add `"v0.2.4"` `ClusterIssuers{}` step in `cli/internal/update/` with unit tests covering migration, zero-issuer cleanup, no-op when patch absent, and malformed patch refusal; commit and push.
3. Re-sync `examples/reference/`, regenerate `web-docs/flows.json`, update `mise-tasks/tests/manage-clusters/dns-components`, update docs/design pages and add `docs/releases/unreleased/cluster-issuers-render.yaml`; commit and push.
4. Run `mise run check`, `mise run test` (or targeted suites naming any skips), `scripts/check-fixture`, and `GITHUB_TOKEN="$(gh auth token)" mise run -f update-journey </dev/null` (record on `#1361`).
5. Run live dev-platform `step-ca` DNS-01 proof in an isolated namespace, record exact commands and output on `#1361` and `#1338`, clean up namespace and temp files.
6. Move settled facts/decisions out of `design/plans/certificate-issuers/` into `design/` and `docs/`, remove `design/plans/certificate-issuers/`, verify zero lingering references to `plans/certificate-issuers`, run final checks, rebase onto `origin/main` if `#1362` merged, complete PR description, and mark ready for review.

## What could bite

- Empty `email` omitted (`omitempty`), never `email: ""`.
- `hasSolvers` false while `controllers/kustomization.yaml` still lists `adi-bridge-tsig.sops.yaml` or `configs/kustomization.yaml` lists `generated`: `external-dns/common` stays, `configs/generated/kustomization.yaml` stays with `resources: []`, no new TSIG files written.
- `update` runs on a `v0.2.3` project with `clusterissuer-patch.yaml` and produces exact byte-for-byte `entail` output so `autark8s check` (`cluster-files`) passes immediately.
- `update` runs on a `v0.1.0 -> v0.2.4` direct jump where `02-state-the-domain.sh` already wrote `clusterissuers.yaml` and no `clusterissuer-patch.yaml` exists: must be a clean no-op.
- `cli/internal/entail/dns.go`'s `refuseOwnDNS` must NOT refuse `../../autark8s/configs/letsencrypt-dns01` when `!hasSolvers`, so `refuseMissingACMEEmail` gives the right error message for a legacy `v0.1` cluster when `certificates` is omitted.
- `v0.2.3` is already tagged; using `"v0.2.4"` keeps `update-journey` testing `v0.1.0 -> v0.2.3 -> v0.2.4` and `v0.1.0 -> v0.2.4`.
- In the live proof: `autark8s-dns-rfc2136` needs `-ldflags "-X main.version=0.1.0"`, `dns-main.sops.yaml` needs `v1/Secret` `external-dns/dns-main` encrypted under `.sops.yaml`'s cluster rule, test-only `caBundle` patch goes in `configs/kustomization.yaml`, and `Certificate` DNS name is under `small.<suffix>`.
