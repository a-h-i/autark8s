# Findings

Verified against `main` at `a337a106` (2026-12-29).

## Shipped apps and starters

- Only four `kind: Certificate` manifests exist across `kubernetes/`:
  - `kubernetes/apps/forgejo/certificate.yaml:9-11` (`forgejo/forgejo-tls`, `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
  - `kubernetes/apps/lgtm/certificates.yaml:11-13` and `:24-26` (`lgtm/observability-tls` and `lgtm/grafana-tls`, both `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
  - `kubernetes/apps/radar/certificate.yaml:11-13` (`radar/radar-tls`, `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
- None of the starter overlays in `cli/internal/component/starters/` set or patch `issuerRef`; `cli/internal/component/starters/forgejo/hostname-patch.yaml` patches `spec.dnsNames` only.
- No manifest under `kubernetes/` uses `cert-manager.io/cluster-issuer` or `cert-manager.io/issuer` annotations on `Gateway` or `ListenerSet` resources.
- `kubernetes/controllers/{trust-manager,cloudnative-pg,topolvm}` use internal self-signed or CA `Issuer`s via Helm charts, not `ClusterIssuer`s (`design/dns.md:65`).

## Flux variable substitution, `cluster-vars.yaml`, and `autark8s check`

- `kubernetes/cluster/apps.yaml:24-35` configures `postBuild.substituteFrom` with `cluster-vars` first, followed by optional `dns-vars`, `observability-vars`, `operator-oidc-vars`, and `repo-vars`. Later entries override earlier ones in Flux (`design/dns.md:45`).
- `cli/internal/entail/vars.go:35-42` renders `cluster-vars` (`CLUSTER_NAME`, `NODE_CIDR`, `DNS_DOMAIN`, `ACME_EMAIL,omitempty`).
- `cli/internal/entail/domain.go:63-76` (`HandSetDNSVars` / `statedAs`) feeds `cli/internal/update/v030_dns_gate.go:32-36` (`hasLegacyVars := len(handSet) > 0`), so refusing `CLUSTER_ISSUER` in `dns-vars.yaml` must stay separate from `HandSetDNSVars`.
- `cli/internal/check/home/lib/lib.sh:84-99` provides `cluster_substitute <cluster>`, substituting from `kubernetes/<cluster>/cluster-vars.yaml` and `kubernetes/settings/{,generated/}*-vars.yaml` while leaving `kustomize.toolkit.fluxcd.io/substitute: "disabled"` objects untouched.
- `cli/internal/check/check.go:93-102` runs all selected checks concurrently in goroutines sharing `$CHECK_TREES/<cluster>`, so `check.d/certificate-issuers.sh` must treat `$CHECK_TREES/<cluster>` as read-only and use only POSIX/BSD-compatible tools (`mise run lint:embedded-check-tools`).
- `cli/internal/check/home/check.d/substitution.sh:15-19` unions `kubernetes/*/cluster-vars.yaml` across all clusters; fixing that bug is queued as its own separate small pull request.

## `v0.3.0` migration, live proof setup, and existing test suites

- `cli/internal/update/cluster_certificate_issuers.go:105,150-183` returns early at line 105 when a cluster has no retired `../../autark8s/configs/selfsigned-issuer` entry and skips clusters that already state `certificates:` at line 155; updating `CLUSTER_ISSUER` in `kubernetes/<cluster>/cluster-vars.yaml` must run before that early return for every cluster with a topology file and `cluster-vars.yaml`.
- In an adopter's repository during `autark8s update`, `kubernetes/autark8s/` is not on disk, so `kustomize build` cannot run on `configs/`; a plain YAML scan of `kubernetes/<cluster>/` (leaving out `generated/` folders) detects any hand-written `kind: ClusterIssuer` named `letsencrypt-dns01` offline in Go without walking Kustomize graphs (`kubernetes/settings/` reconciles in `flux-system` before `cert-manager` CRDs exist, so no `ClusterIssuer` can live there).
- `tests/e2e/run cluster --keep` on `barn` (`tests/e2e/cluster.sh:21-35`) provides the non-root `autark8s-dev` live proof setup (`registry`, `acme` `step-ca`, `dns` RFC 2136, `oidc`, `s3`, and a worker VM on `small-host-2`'s `vms` volume group that can take a TopoLVM data disk for Forgejo's `db-postgres`).
- `mise-tasks/tests/manage-projects/ingest-update-acceptance:103-175,234-239` diffs `kustomize build` of `kubernetes/{observability,obs,ci}` (which emits `ConfigMap/cluster-vars`) before and after `update`, runs `autark8s check --skip tofu-validate` and `cluster sync --files-only`, and asserts single-issuer `ci.yaml` has no `default_issuer`.
- `mise-tasks/tests/manage-clusters/dns-components:255-265` appends a second issuer `private-ca` to `observability.yaml` (which runs `lgtm` and `radar`).
- Open pull requests edit `docs/runbooks/{add-an-app,create-a-cluster,update-a-project}.md` (#1761, #1771, #1781) and `docs/project/kubernetes.md` (#1689); those lines are tracked on [#1707](https://github.com/a-h-i/autark8s/issues/1707).

## Builder edge-test list

Edge cases for the builder's Go and bats unit tests (outside the 6 acceptance scenarios):

- `autark8s cluster add` on a project with 2+ ACME issuers omits `default_issuer` and `CLUSTER_ISSUER`, and `autark8s check` passes when no `Certificate` uses `${CLUSTER_ISSUER}` (and similarly on a 0-issuer cluster).
- `certificates.default_issuer` naming an issuer the cluster neither lists in `certificates.issuers` nor builds as an adopter `ClusterIssuer` fails `autark8s check` even when the cluster has no `Certificate`s.
- Removing an issuer from `topology/clusters/<cluster>.yaml` fails `autark8s check` immediately when a `Certificate` still names it, even before `cluster sync` overwrites stale `configs/generated/clusterissuers.yaml`.
- Kustomize `components` and `replacements` overriding `spec.issuerRef.name` pass `autark8s check` without needing `default_issuer`.
- `cert-manager.io/v1` `Certificate`s with omitted `spec.issuerRef.kind`, `kind: Issuer`, or an external `spec.issuerRef.group` are ignored by `certificate-issuers.sh`; non-`${CLUSTER_ISSUER}` unresolved variables in `spec.issuerRef.name` do not emit misleading `default_issuer` advice.
- Setting `CLUSTER_ISSUER` in `kubernetes/settings/dns-vars.yaml` is refused by `cluster sync` and `autark8s check` without triggering `v0.3.0`'s legacy `dns.tf` gate.
- `autark8s update` to `v0.3.0` on: (a) `[company-ca, letsencrypt-dns01]` -> writes `default_issuer: letsencrypt-dns01`; (b) `[selfsigned]` + hand-written `ClusterIssuer/letsencrypt-dns01` in `kubernetes/<cluster>/` (ignoring other clusters' folders and `generated/`) -> writes `issuers: [selfsigned]` and `default_issuer: letsencrypt-dns01`; (c) no `autark8s.yaml` ACME issuer + hand-written `ClusterIssuer/letsencrypt-dns01` -> writes `issuers: []` and `default_issuer: letsencrypt-dns01`; (d) `[ca-a, ca-b]` without `letsencrypt-dns01` -> omits `default_issuer` and `CLUSTER_ISSUER`.
