# Findings

Verified against `main` at `24bfce0e` (2026-12-28).

## Shipped apps and starters

- Only four `kind: Certificate` manifests exist across `kubernetes/`:
  - `kubernetes/apps/forgejo/certificate.yaml:9-11` (`forgejo/forgejo-tls`, `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
  - `kubernetes/apps/lgtm/certificates.yaml:11-13` and `:24-26` (`lgtm/observability-tls` and `lgtm/grafana-tls`, both `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
  - `kubernetes/apps/radar/certificate.yaml:11-13` (`radar/radar-tls`, `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
- None of the starter overlays in `cli/internal/component/starters/` set or patch `issuerRef` (`cli/internal/component/starters/forgejo/hostname-patch.yaml` patches `spec.dnsNames` only).
- `kubernetes/controllers/{trust-manager,cloudnative-pg,topolvm}` use internal self-signed or CA `Issuer`s via Helm charts, not `ClusterIssuer`s (`design/dns.md:65`).

## Flux variable substitution and `cluster-vars.yaml`

- `kubernetes/cluster/apps.yaml:24-35` configures `postBuild.substituteFrom` with `cluster-vars` first, followed by optional `dns-vars`, `observability-vars`, `operator-oidc-vars`, and `repo-vars`. Later entries override earlier ones in Flux (`design/dns.md:45`).
- `cli/internal/entail/vars.go:35-42` renders `cluster-vars` (`CLUSTER_NAME`, `NODE_CIDR`, `DNS_DOMAIN`, `ACME_EMAIL,omitempty`).
- `cli/internal/entail/domain.go:63-76` (`HandSetDNSVars` / `statedAs`) refuses `DNS_DOMAIN` and `ACME_EMAIL` in `kubernetes/settings/dns-vars.yaml`.
- `cli/internal/check/home/lib/lib.sh:84-99` provides `cluster_substitute <cluster>`, substituting from `kubernetes/<cluster>/cluster-vars.yaml` and `kubernetes/settings/{,generated/}*-vars.yaml` while leaving `kustomize.toolkit.fluxcd.io/substitute: "disabled"` objects untouched.
- `cli/internal/check/home/check.d/substitution.sh:15-19` currently loops over `kubernetes/*/cluster-vars.yaml` once for all clusters instead of reading `kubernetes/$c/cluster-vars.yaml` per cluster `c`.

## Offline `entail` vs `autark8s check`

- In an adopter's repository on disk, `kubernetes/autark8s/` does not exist; `kubernetes/<cluster>/apps/forgejo/kustomization.yaml:5` references `../../../autark8s/apps/forgejo`, which `platform.Compose` (`cli/internal/platform/platform.go:60-70`) populates only during `autark8s check` (`$CHECK_TREES/<cluster>`) and `autark8s cluster bootstrap`.
- `cli/internal/entail/alloy.go:200-587` and `cli/internal/entail/alloy_test.go:295-306` establish the repository's pattern for offline `entail` checks against platform manifests: `kustomization.Reaches` / overlay walking in `entail`, paired with a unit test reading `../../../kubernetes/...` so the Go table cannot drift from the manifests.
- `cli/internal/check/check.go:93-102` runs all selected checks concurrently in goroutines sharing `$CHECK_TREES/<cluster>`, so no check in `check.d/` may mutate `$CHECK_TREES/<cluster>` in place (`check.d/kustomize.sh:53-74` writes only to `.check-base` in `kustomize` alone and removes it; a new check must keep `$CHECK_TREES/<cluster>` read-only).

## `v0.3.0` migration and existing test suites

- `cli/internal/update/cluster_certificate_issuers.go:150-183` (`ClusterCertificateIssuers`, registered under `"v0.3.0"` in `cli/internal/update/snapshot.go`) seeds `certificates.issuers` on clusters without `certificates:` and migrates `../../autark8s/configs/selfsigned-issuer`. Its unit tests (`cli/internal/update/cluster_certificate_issuers_test.go:26-63`) include minimal `topology/clusters/<cluster>.yaml` fixtures (`name: obs\n`) without `kubernetes/<cluster>/cluster-vars.yaml`.
- `mise-tasks/tests/manage-projects/ingest-update-acceptance:103-175,234-239` runs `autark8s update` from `v0.2.3` through `v0.3.0`, diffs `kustomize build` of every cluster folder (including `kubernetes/{observability,obs,ci}`, which emits `ConfigMap/cluster-vars`) before and after `update`, runs `autark8s check --skip tofu-validate`, runs `autark8s cluster sync <cluster> --files-only` asserting `git status --porcelain` is empty, and asserts in test 8 that single-issuer `topology/clusters/ci.yaml` equals `v0.2.4` plus the 3-line `certificates` block (`issuers: [letsencrypt-dns01]`).
- `mise-tasks/tests/manage-clusters/dns-components:255-265` appends a second issuer `private-ca` to `observability.yaml` (which runs `app:lgtm` and `app:radar` in `examples/reference`) without `default_issuer` and runs `cluster sync observability --files-only`.
- `mise-tasks/tests/manage-clusters/ingress-dns:52` and `observability-settings:44` run `flux envsubst --strict` against `fixture-projects/forgejo/kubernetes/<cluster>/cluster-vars.yaml`.
- Open pull requests currently edit `docs/runbooks/{add-an-app,create-a-cluster,update-a-project}.md` (#1712, #1761, #1771, #1781) and `docs/project/kubernetes.md` (#1689), while `docs/capabilities/dns-and-certificates.md`, `docs/project/{topology,dns,settings}.md`, and `design/{dns,settings-and-configuration,ingress}.md` have no open PR conflicts.
