# Iteration 1 working plan: per-cluster `certificates.issuers`

Working plan for [1-cluster-certificate-issuers-scenarios.md](1-cluster-certificate-issuers-scenarios.md) (#1508).

## Files

- `cli/internal/check/home/share/schemas/cluster.schema.json`: optional `certificates: { issuers: [...] }` with DNS-1123 labels and `uniqueItems: true`.
- `cli/internal/topology/{topology.go,certificates.go,certificates_test.go}`: store raw `certificates` `yaml.Node` on `Cluster`, expose `StatesCertificates()` and `CertificateIssuers()` (mirroring `signals.go`), validating shape, DNS-1123 label, string scalar, and duplicates, returning sorted names.
- `cli/internal/project/{cluster.yaml.tmpl,cluster.go,clusteradd.go,component.go,certificates.go,clusteradd_test.go,component_test.go}`: seed `certificates.issuers` from `ReadCertificates(root).Names()` on `cluster add` (omitting when empty); update `ReservedIssuer` comment; add `component.SelfSigned` guidance in `instead`; replace `TestAddComponentStillAddsTheSelfSignedIssuer` with refusal test.
- `cli/internal/component/{cert_manager.go (delete),component.go,removed.go,platform_test.go}`: retire `infra:cert-manager:selfsigned` via `removed.go` and list `configs/selfsigned-issuer` in `notComponents`.
- `cli/internal/entail/{entail.go,dns.go,domain.go,entail_test.go,dns_test.go,domain_test.go}`:
  - Run `refuseMissingACMEEmail`, then `refuseSelfSignedComponent`, then validate `c.CertificateIssuers()` against `d.certs.Issuers ∪ {"selfsigned"}`.
  - Split `hasSolvers` into `hasACMESolvers` (`len(b.providers) > 0 && len(selectedACME.Issuers) > 0`) and `hasIssuers` (`hasACMESolvers || selectedSelfSigned`).
  - Render `ClusterIssuer/selfsigned` alongside active ACME issuers sorted by `metadata.name` in `configs/generated/clusterissuers.yaml`.
  - Ensure `generated` entry in `configs/kustomization.yaml` when `hasIssuers` even with zero DNS providers.
  - Keep legacy `v0.1` `configs/letsencrypt-dns01` refusal gated on `len(b.providers) > 0 && len(allCerts.Issuers) > 0`.
  - Record `HasACMEIssuers` and `WaitingACMEIssuers` on `Plan` so `cluster sync` formats `nameUnwritten` and the no-DNS-provider note accurately.
- `cli/autark8s/cmd/cluster/sync.go`: update `nameUnwritten` (include `"or DNS-01 solver"` only when `files.HasACMEIssuers`; emit waiting note when `len(files.WaitingACMEIssuers) > 0`).
- `cli/internal/update/{cluster_certificate_issuers.go,cluster_certificate_issuers_test.go,cluster_issuers.go,snapshot.go,certificate_issuers_test.go}`: register `ClusterCertificateIssuers{}` under `"v0.3.0"` alongside `acmeCARootsHeader`; update `RenderConfigsKustomization`/`RenderClusterIssuers` callers; add template/comment parity test.
- `tests/update-journey/make/v0.3.0`: copy `make/v0.2.4` and replace `components_ci=(infra:cert-manager:selfsigned)` with `yq -i '.certificates.issuers = ["selfsigned"]' topology/clusters/ci.yaml`.
- `examples/reference/`, `fixture-projects/{forgejo,small}/`: add `certificates.issuers` to cluster topologies; migrate `ci` off `configs/selfsigned-issuer` and render `configs/generated/`.
- `web-docs/flows/03-use-another-dns-provider.yaml` + `web-docs/flows.json` (`mise run landing-flows`), `docs/cli/autark8s.md` (`mise run gen:cli-docs`).
- `mise-tasks/tests/manage-projects/check` and `mise-tasks/tests/manage-clusters/dns-components`.
- Docs & graduation: `docs/{project/topology.md,project/settings.md,project/dns.md,project/kubernetes.md,capabilities/dns-and-certificates.md,runbooks/create-a-cluster.md,runbooks/move-a-cluster-off-dns-tf.md,cli/autark8s.md}`, `design/{dns.md,ingress.md,settings-and-configuration.md,the-project-model.md}`, `docs/releases/unreleased/cluster-certificate-issuers.yaml`, and remove `design/plans/cluster-certificate-issuers/` once moved.

## Steps

1. Schema, `cli/internal/topology/`, `cli/internal/project/`, `cli/internal/component/` (Scenarios 4, 6, 7) + commit + push + draft PR.
2. `cli/internal/entail/`, `cli/autark8s/cmd/cluster/sync.go`, `cli/internal/update/` (Scenarios 1, 2, 3, 5, 6, 7, 8) + commit + push.
3. Fixtures, `examples/reference/`, `web-docs/flows/`, `docs/cli/autark8s.md`, `tests/update-journey/make/v0.3.0`, script tests + commit + push.
4. Verification: `mise run check`, `scripts/check-fixture`, `mise run unit:cli`, script tests, `mise run -f update-journey` (record on #1508).
5. Live proof: two-phase `dev-platform` proof (Scenario 9, record on #1508, clean up namespace and scratch dir).
6. Docs, `design/`, release note, graduate & remove `design/plans/cluster-certificate-issuers/`, re-check affected checks, mark PR ready (`Closes #1508`).

## Choices made here

- `Cluster.CertificateIssuers()` returns names in sorted order, validating via `dnsLabel` regex `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$` matching `cluster.schema.json`.
- `cluster.yaml.tmpl` comment above `certificates:` is `# Certificate issuers this cluster runs: names from certificates.issuers in autark8s.yaml, and/or selfsigned.`.
- `component.SelfSigned` added to `cli/internal/component/removed.go` with guidance in `cli/internal/project/component.go` naming `certificates.issuers`, `topology/clusters/<cluster>.yaml`, and `autark8s update`.
- `entail.RenderClusterIssuers(certs, solvers, selfSigned)` and `entail.RenderConfigsKustomization(hasIssuers, hasACMESolvers)` take explicit flags so `cluster_issuers.go` (`v0.2.4`) and `cluster_certificate_issuers.go` (`v0.3.0`) share exact rendering without changing `v0.2.4`'s output.
