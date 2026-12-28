Status: approved 2026-12-28

# Per-cluster certificate issuers in `topology/clusters/<cluster>.yaml`: outline

## Why

[#1338](https://github.com/a-h-i/autark8s/issues/1338) and [#147](https://github.com/a-h-i/autark8s/issues/147) let a project declare custom ACME DNS-01 certificate issuers and CA roots in `autark8s.yaml`, but `certificates.issuers` is still rendered all-or-nothing onto every cluster that has a DNS writer file, while an internal cluster (`ci`) still adds `selfsigned` through a separate one-off component (`autark8s cluster component add <cluster> infra:cert-manager:selfsigned`). Multi-cluster projects need each cluster to select only the issuers it runs (`letsencrypt-dns01`, `company-ca`, `selfsigned`, or none) through one mechanism.

## What changes

Each cluster states the certificate issuers it runs under `certificates.issuers` in `topology/clusters/<cluster>.yaml`, naming any issuer declared under `certificates.issuers` in `autark8s.yaml` and/or the predefined `selfsigned` issuer:

```yaml
# topology/clusters/production.yaml
certificates:
  issuers: [letsencrypt-dns01]
```

```yaml
# topology/clusters/ci.yaml
certificates:
  issuers: [selfsigned]
```

- Omitting `certificates` or setting `issuers: []` renders zero `ClusterIssuer`s on that cluster (while keeping `external-dns` if the cluster writes DNS).
- `autark8s cluster add` populates `certificates.issuers` on a new cluster with the ACME issuer names declared in `autark8s.yaml` (omitting `certificates` when `autark8s.yaml` declares none), matching `telemetry.signals`.
- `autark8s cluster sync` renders the cluster's selected issuers in `configs/generated/clusterissuers.yaml` (`selfsigned` immediately even without DNS; ACME DNS-01 issuers once the cluster has at least one written DNS provider, gating `adi-bridge` and `configs/letsencrypt-dns01/provider/adi` on whether any ACME DNS-01 issuer renders) and refuses unknown issuer names.
- `infra:cert-manager:selfsigned` leaves `autark8s cluster component add`, and `autark8s update` migrates existing projects automatically.

## How we will know

- In a multi-cluster project (`examples/reference` and `mise run update-journey`), DNS-writing app clusters render only their opted-in ACME `ClusterIssuer`(s), an internal `ci` cluster with `certificates: { issuers: [selfsigned] }` renders `ClusterIssuer/selfsigned` in `configs/generated/clusterissuers.yaml` with no `adi-bridge` and no `configs/selfsigned-issuer` entry, and `update-journey` passes with zero differences across both upgrade paths.
- On the dev platform (`step-ca` + RFC 2136), a live cluster whose project declares two ACME issuers in `autark8s.yaml` and whose topology opts into only one of them plus `selfsigned` reconciles `infra-controllers` and `infra-configs` to `Ready=True`, creates only the two opted-in `ClusterIssuer`s (`Ready=True`), and issues `Ready=True` certificates from both.

## Out of scope

- `autark8s cluster issuer add/remove/list` CLI subcommands (can follow later once the topology field is validated, as `#1565` followed `#1466`).
- Omitting `controllers/cert-manager` when a cluster opts into zero `ClusterIssuer`s (`trust-manager`, `cloudnative-pg`, and `topolvm` depend on `cert-manager` via namespace-scoped `Issuer`s).
- Deleting `kubernetes/configs/selfsigned-issuer/` from the published `kubernetes/` OCI artifact before `v0.3.0` (kept alongside [#968](https://github.com/a-h-i/autark8s/issues/968)).
- Declaring `selfsigned` in `autark8s.yaml` (remains reserved with no project-level parameters).
