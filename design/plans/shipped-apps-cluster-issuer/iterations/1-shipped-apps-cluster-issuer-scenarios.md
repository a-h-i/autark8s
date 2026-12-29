# Iteration 1 scenarios: shipped apps follow the cluster's certificate issuer

Status: approved 2026-12-29

Outline: [../outline.md](../outline.md). Design: [../design.md](../design.md).

## Acceptance scenarios

**Scenario 1: One issuer — shipped apps use it with no patch**

- **Given** `topology/clusters/production.yaml` lists one issuer under `certificates.issuers` (such as `company-ca` or `selfsigned`), omits `certificates.default_issuer`, and the cluster runs `forgejo`, `lgtm`, and `radar` with no `issuerRef` patches
- **When** `autark8s cluster sync production --files-only` and `autark8s check` run
- **Then** `kubernetes/production/cluster-vars.yaml` sets `CLUSTER_ISSUER` to that issuer, the shipped `Certificate`s (`forgejo-tls`, `observability-tls`, `grafana-tls`, and `radar-tls`) resolve `spec.issuerRef.name` to it, and `autark8s check` passes

**Scenario 2: Several issuers (or an adopter-made issuer) and a default — shipped apps use the default**

- **Given** `production` runs several `ClusterIssuer`s (or runs only an adopter-made `ClusterIssuer` manifest in `kubernetes/production/` with `certificates.issuers: []`), sets `certificates.default_issuer` in `topology/clusters/production.yaml` to one of them, and runs `forgejo`, `lgtm`, and `radar` with no `issuerRef` patches
- **When** `autark8s cluster sync production --files-only` and `autark8s check` run
- **Then** `kubernetes/production/cluster-vars.yaml` sets `CLUSTER_ISSUER` to `certificates.default_issuer`, the shipped `Certificate`s resolve `spec.issuerRef.name` to it, and `autark8s check` passes

**Scenario 3: An app needs an issuer and none is chosen, or there is none — `check` refuses and says what to add**

- **Given** `production` includes a shipped app whose `Certificate` uses `${CLUSTER_ISSUER}`, and either `production` has several (or adopter-only) `ClusterIssuer`s with no `certificates.default_issuer`, or `production` runs no `ClusterIssuer` at all
- **When** `autark8s cluster sync production --files-only` writes `kubernetes/production/cluster-vars.yaml` without `CLUSTER_ISSUER` and `autark8s check` runs
- **Then** `autark8s check` fails, naming the `Certificate` and saying what to add in `topology/clusters/production.yaml` (`certificates.default_issuer` when the cluster already has an issuer, or an entry in `certificates.issuers`)

**Scenario 4: An adopter's patch on an app wins, and the other apps keep the default**

- **Given** `topology/clusters/production.yaml` sets `certificates.issuers: [company-ca, letsencrypt-dns01]` and `certificates.default_issuer: company-ca`, `production` runs `forgejo` and `radar`, and a Kustomize patch in `kubernetes/production/apps/forgejo/` sets `Certificate/forgejo-tls` `spec.issuerRef.name` to `letsencrypt-dns01`
- **When** `autark8s cluster sync production --files-only` and `autark8s check` run
- **Then** `Certificate/forgejo-tls` uses `letsencrypt-dns01`, `Certificate/radar-tls` resolves `${CLUSTER_ISSUER}` to `company-ca`, and `autark8s check` passes

**Scenario 5: A `Certificate` names a `ClusterIssuer` the cluster does not run — `check` refuses, while adopter-made and waiting ones count**

- **Given** a cluster runs `ClusterIssuer`s from `certificates.issuers` (including an ACME issuer still waiting for its DNS writer file) and/or from the adopter's own manifests in `kubernetes/<cluster>/`
- **When** `autark8s check` runs on a `Certificate` asking for a `ClusterIssuer` outside that set, and separately on `Certificate`s asking for an adopter-made `ClusterIssuer` and a waiting ACME `ClusterIssuer`
- **Then** `autark8s check` fails on the missing `ClusterIssuer` (naming the `Certificate`, the requested issuer, and what the cluster runs, without counting stale entries in `configs/generated/clusterissuers.yaml`), and passes on both the adopter-made and waiting ACME `ClusterIssuer`s

**Scenario 6: `autark8s update` changes no running app's issuer, and `check` passes right after it**

- **Given** an existing `v0.1` or `v0.2` project upgrading to `v0.3.0` has single-issuer clusters (`letsencrypt-dns01` or `selfsigned`), multi-issuer clusters containing `letsencrypt-dns01`, or a cluster with an adopter-written `ClusterIssuer/letsencrypt-dns01` under `kubernetes/<cluster>/` outside `generated/` (alone or beside `selfsigned` / another listed issuer, without matching files outside `kubernetes/<cluster>/`)
- **When** `autark8s update` upgrades the project to `v0.3.0`
- **Then** every cluster that ran `letsencrypt-dns01` resolves `CLUSTER_ISSUER: letsencrypt-dns01` in `kubernetes/<cluster>/cluster-vars.yaml` (via `default_issuer: letsencrypt-dns01` whenever `letsencrypt-dns01` is not the sole entry in `certificates.issuers`), `selfsigned`-only clusters resolve `CLUSTER_ISSUER: selfsigned` without `default_issuer`, `autark8s check` passes immediately, and `autark8s cluster sync <cluster> --files-only` produces no diff

## Live proof (what static tests cannot show)

Static tests prove rendered YAML and local substitution, not that Flux's `apps` layer delivers `CLUSTER_ISSUER` from `ConfigMap/cluster-vars` into the OCI-packaged `kubernetes/apps/forgejo` manifest in a real cluster or that cert-manager completes ACME DNS-01 issuance against a non-`letsencrypt-dns01` private CA.

**Live scenario: Shipped Forgejo obtains a Ready certificate from a cluster's private ACME CA with zero `issuerRef` patches**

- **Given** a cluster on `barn` in an isolated `autark8s-dev` namespace (`tests/e2e/run cluster --keep`, no `sudo`) uses the branch's `kubernetes/` manifests pushed to the namespace's local OCI registry and lists only `company-ca` (backed by the namespace's `step-ca` ACME server via `ca_roots` and RFC 2136 DNS service) under `certificates.issuers`
- **When** `app:forgejo` is added with zero `issuerRef` patches, `autark8s cluster sync <cluster> --files-only` writes `CLUSTER_ISSUER: company-ca`, and Flux reconciles the cluster
- **Then** `ClusterIssuer/company-ca` and `Certificate/forgejo-tls` in namespace `forgejo` both reach `Ready=True`, and the certificate in `Secret/forgejo-tls` is signed by `company-ca`
