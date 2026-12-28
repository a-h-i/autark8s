# Findings

Verified against `main` at `24bfce0e` (2026-12-28).

## Shipped apps and starters

- Only four `kind: Certificate` manifests exist across `kubernetes/`:
  - `kubernetes/apps/forgejo/certificate.yaml:9-11` (`forgejo/forgejo-tls`, `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
  - `kubernetes/apps/lgtm/certificates.yaml:11-13` and `:24-26` (`lgtm/observability-tls` and `lgtm/grafana-tls`, both `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
  - `kubernetes/apps/radar/certificate.yaml:11-13` (`radar/radar-tls`, `kind: ClusterIssuer`, `name: letsencrypt-dns01`)
- None of the starter overlays in `cli/internal/component/starters/` set or patch `issuerRef`; `cli/internal/component/starters/forgejo/hostname-patch.yaml` is a strategic-merge patch on `Certificate/forgejo-tls` that sets `spec.dnsNames` only (so `sync`'s offline patch reader must ignore `Certificate` patches that do not touch `spec.issuerRef`).
- No manifest under `kubernetes/` uses `cert-manager.io/cluster-issuer` or `cert-manager.io/issuer` annotations on `Gateway` or `ListenerSet` resources.
- `kubernetes/controllers/{trust-manager,cloudnative-pg,topolvm}` use internal self-signed or CA `Issuer`s via Helm charts, not `ClusterIssuer`s (`design/dns.md:65`).

## Flux variable substitution and `cluster-vars.yaml`

- `kubernetes/cluster/apps.yaml:24-35` configures `postBuild.substituteFrom` with `cluster-vars` first, followed by optional `dns-vars`, `observability-vars`, `operator-oidc-vars`, and `repo-vars`. Later entries override earlier ones in Flux (`design/dns.md:45`).
- `cli/internal/entail/vars.go:35-42` renders `cluster-vars` (`CLUSTER_NAME`, `NODE_CIDR`, `DNS_DOMAIN`, `ACME_EMAIL,omitempty`).
- `cli/internal/entail/domain.go:63-76` (`HandSetDNSVars` / `statedAs`) feeds `cli/internal/update/v030_dns_gate.go:32-36` (`hasLegacyVars := len(handSet) > 0`), so refusing `CLUSTER_ISSUER` in `dns-vars.yaml` must stay separate from `HandSetDNSVars`.
- `cli/internal/check/home/lib/lib.sh:84-99` provides `cluster_substitute <cluster>`, substituting from `kubernetes/<cluster>/cluster-vars.yaml` and `kubernetes/settings/{,generated/}*-vars.yaml` while leaving `kustomize.toolkit.fluxcd.io/substitute: "disabled"` objects untouched.
- `cli/internal/check/home/check.d/substitution.sh:15-19` currently loops over `kubernetes/*/cluster-vars.yaml` once for all clusters instead of reading `kubernetes/$c/cluster-vars.yaml` per cluster `c`.

## Offline `cluster sync` vs `autark8s check`

- `cli/internal/check/home/check.d/cluster-files.sh:13` runs `autark8s cluster sync <cluster> --check` on every Flux cluster that has `topology/clusters/<cluster>.yaml`. Any false refusal in `cluster sync` therefore fails `autark8s check` as well, so `cluster sync` must defer to `certificate-issuers` whenever an overlay uses Kustomize `components` or `replacements` that its offline walker does not evaluate.
- `entail.For`, `entail.ForIngest`, and `entail.ForTopology` are also called by `cli/autark8s/cmd/observability/observability.go:148,177`, `cli/autark8s/cmd/cluster/signal.go:136`, and `cli/autark8s/cmd/cluster/add.go:100`. Calling `Certificate` validation from `cli/autark8s/cmd/cluster/sync.go:74` instead of inside `entail.ForIngest` avoids blocking project-wide telemetry edits or new-cluster creation.
- In an adopter's repository on disk, `kubernetes/autark8s/` does not exist; `kubernetes/<cluster>/apps/forgejo/kustomization.yaml:5` references `../../../autark8s/apps/forgejo`, which `platform.Compose` (`cli/internal/platform/platform.go:60-70`) populates only during `autark8s check` (`$CHECK_TREES/<cluster>`) and `autark8s cluster bootstrap`.
- `cli/internal/entail/alloy.go:200-587` and `cli/internal/entail/alloy_test.go:295-306` establish the repository's pattern for offline checks against platform manifests: `kustomization.Reaches` / overlay walking paired with a unit test reading `../../../kubernetes/...` so the Go table cannot drift from the manifests. `cli/go.mod` carries no Kustomize or JSON-patch library.
- `cli/internal/check/check.go:93-102` runs all selected checks concurrently in goroutines sharing `$CHECK_TREES/<cluster>`, so no check in `check.d/` may mutate `$CHECK_TREES/<cluster>` in place.

## `v0.3.0` migration, live proof setup, and existing test suites

- `cli/internal/update/cluster_certificate_issuers.go:105,150-183` returns early at line 105 when a cluster has no retired `../../autark8s/configs/selfsigned-issuer` entry and skips clusters that already state `certificates:` at line 155; updating `CLUSTER_ISSUER` in `kubernetes/<cluster>/cluster-vars.yaml` must run before that early return for every cluster with a topology file and `cluster-vars.yaml`. Its unit tests (`cli/internal/update/cluster_certificate_issuers_test.go:26-63`) use minimal `topology/clusters/<cluster>.yaml` fixtures (`name: obs\n`) without `id:` or `cluster-vars.yaml`.
- `tests/e2e/cluster.sh:21-35` (`e2e_cluster_artifact`) shows the non-root `barn` `dev-platform` pattern for proving unreleased `kubernetes/` changes live: start the namespace's `registry` service, `flux push artifact` `$repo/kubernetes`, and pin `OCIRepository` in `<cluster>.autark8s.yaml` to that digest with `certSecretRef.name: registry-root` and `del(.verify)`, alongside the namespace's `acme` (`step-ca`), `dns` (RFC 2136), `oidc`, and `s3` services.
- `mise-tasks/tests/manage-projects/ingest-update-acceptance:103-175,234-239` runs `autark8s update` from `v0.2.3` through `v0.3.0`, diffs `kustomize build` of every cluster folder (including `kubernetes/{observability,obs,ci}`, which emits `ConfigMap/cluster-vars`) before and after `update`, runs `autark8s check --skip tofu-validate`, runs `autark8s cluster sync <cluster> --files-only` asserting `git status --porcelain` is empty, and asserts in test 8 that single-issuer `topology/clusters/ci.yaml` equals `v0.2.4` plus the 3-line `certificates` block (`issuers: [letsencrypt-dns01]`).
- `mise-tasks/tests/manage-clusters/dns-components:255-265` appends a second issuer `private-ca` to `observability.yaml` (which runs `app:lgtm` and `app:radar` in `examples/reference`) without `default_issuer` and runs `cluster sync observability --files-only`.
- `mise-tasks/tests/manage-clusters/ingress-dns:52` and `observability-settings:44` run `flux envsubst --strict` against `fixture-projects/forgejo/kubernetes/<cluster>/cluster-vars.yaml`.
- Open pull requests currently edit `docs/runbooks/{add-an-app,create-a-cluster,update-a-project}.md` (#1712, #1761, #1771, #1781) and `docs/project/kubernetes.md` (#1689), while `docs/capabilities/dns-and-certificates.md`, `docs/project/{topology,dns,settings}.md`, and `design/{dns,settings-and-configuration,ingress}.md` have no open PR conflicts.
