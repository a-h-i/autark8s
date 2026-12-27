Status: approved 2026-12-27

# ACME issuer CA roots in `autark8s.yaml`: outline

## Why

[#1338](https://github.com/a-h-i/autark8s/issues/1338) lets a project declare custom ACME DNS-01 servers under `certificates.issuers` in `autark8s.yaml`, and `trust.roots` distributes private CA roots to hosts, Talos nodes, and application pods. However, `cert-manager` still rejects a private ACME server's TLS certificate unless its `ClusterIssuer` sets `spec.acme.caBundle`, forcing adopters and `dev-platform` runs to hand-write a Kustomize patch in `configs/kustomization.yaml`.

## What changes

An ACME issuer in `autark8s.yaml` may optionally list project-relative PEM files under `certificates.issuers.<name>.acme.ca_roots`:

```yaml
trust:
  roots: &roots
    - trust/company-root.pem
certificates:
  issuers:
    letsencrypt-dns01:
      acme:
        server: https://acme-v02.api.letsencrypt.org/directory
        email: admin@example.com
        challenge: dns01
    company-ca:
      acme:
        server: https://acme.corp.internal:8443/acme/acme/directory
        ca_roots: *roots
        challenge: dns01
```

`autark8s check` (`topology-schema` and `trust-roots`, plus X.509 parsing via `cluster-files` on clusters with topology), `autark8s cluster add`, and `autark8s cluster sync` validate `ca_roots` with the same path, symlink, PEM, and X.509 rules as `trust.roots`, and `autark8s cluster sync` base64-inlines the cleaned PEM bundle into `spec.acme.caBundle` on that `ClusterIssuer` alone. Issuers omitting `ca_roots` omit `caBundle` and keep `cert-manager`'s public system roots.

## How we will know

- On the dev platform (`step-ca` + RFC 2136), a cluster declaring a private ACME DNS-01 issuer with `ca_roots` reconciles `infra-controllers`, `infra-configs`, and `ClusterIssuer/<name>` to `Ready=True` and issues a `Ready=True` DNS-01 `Certificate` signed by `step-ca` with **zero** Kustomize patches in `configs/kustomization.yaml`.

## Out of scope

- Mounting `autark8s-trust-roots` into `cert-manager` (`SSL_CERT_FILE`), which deadlocks `trust-manager` bootstrap.
- An `include_public` flag mixing public WebPKI roots into `spec.acme.caBundle`, or public-root freshness checks on `trust-manager` bundles.
- Implicitly copying `trust.roots` onto ACME issuers that omit `ca_roots`.
- Per-cluster issuer opt-in and predefined `selfsigned` ([#1508](https://github.com/a-h-i/autark8s/issues/1508)), or changing shipped apps' hardcoded `letsencrypt-dns01` `issuerRef`.
