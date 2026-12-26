# Certificate issuers in `autark8s.yaml`: outline

Status: approved 2026-12-25

Agreed with the maintainer on 2026-12-25. Tracked by [#1338](https://github.com/a-h-i/autark8s/issues/1338) (blocks [#147](https://github.com/a-h-i/autark8s/issues/147)).

## Why

Clusters can only request DNS-01 certificates from one hardcoded `ClusterIssuer` (`letsencrypt-dns01`, pointing at Let's Encrypt production). Projects cannot declare another ACME server (such as Let's Encrypt staging, another public ACME provider, or a company ACME server) or run multiple ACME issuers side by side without hand-duplicating ADI-bridge DNS-01 solver configuration. Meanwhile, `dns.acme_email` lives under `dns:` rather than a section for certificates and issuers.

## What changes

A project declares one or more named ACME DNS-01 certificate issuers under `certificates.issuers` in `autark8s.yaml`, separating each issuer's name from its mechanism:

```yaml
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
        challenge: dns01
```

`autark8s cluster sync` renders a `ClusterIssuer` in `configs/generated/` for each declared ACME DNS-01 issuer, wired to the cluster's ADI-bridge DNS-01 solvers. `autark8s init` writes `letsencrypt-dns01` in this format, and `autark8s update` migrates existing `dns.acme_email` settings into `certificates.issuers.letsencrypt-dns01`.

## How we'll know

- A project declaring one or more ACME DNS-01 issuers in `autark8s.yaml` produces the matching `ClusterIssuer` resources with ADI-bridge solvers on `autark8s cluster sync`, and an existing v0.2 project migrates cleanly via `autark8s update`.
- Live proof: a cluster with a declared non-Let's-Encrypt ACME issuer reconciles `infra-configs` to Ready and issues a DNS-01 certificate through it (for a private CA such as the dev platform's `step-ca`, with a test-only `caBundle` patch until [#147](https://github.com/a-h-i/autark8s/issues/147) adds private CA trust).

## Demo moment

Add a named ACME issuer under `certificates.issuers` in `autark8s.yaml`, run `autark8s cluster sync <cluster>`, push, and the `ClusterIssuer` of that name appears in the cluster wired to the ADI bridge and issues DNS-01 certificates from that ACME server.

## First version

- Top-level `certificates.issuers.<name>.acme` (`server`, optional `email`, `challenge: dns01`) in `autark8s.yaml` and its JSON schema.
- `autark8s cluster sync` renders each declared issuer as `ClusterIssuer/<name>` (account Secret `<name>-account`) with the cluster's ADI-bridge DNS-01 solvers, replacing the fixed `letsencrypt-dns01` patch in `configs/generated/`.
- `autark8s init` starter and `autark8s update` migration from `dns.acme_email` to `certificates.issuers.letsencrypt-dns01`.

## Out of scope

- **Trusting a private ACME server's CA (`spec.acme.caBundle` / `trust.roots`).** Stays in [#147](https://github.com/a-h-i/autark8s/issues/147), which this work unblocks.
- **Shipped apps' hardcoded `letsencrypt-dns01` references** (`kubernetes/apps/{forgejo,lgtm,radar}/certificate.yaml`). They stay as they are until the base is built; dev-platform tests patch them manually.
- **`trust-roots/callers/` patches and `trust-manager` CLI commands.** Existing released caller patches stay; no new app-specific CA distribution is added here.
- **HTTP-01 solvers.** Port 80 on the Gateway is redirect-only and restricted to the `gateway` namespace; HTTP-01 is an ingress and network-policy change of its own.
- **Non-ACME issuer types, External Account Binding (EAB), per-cluster issuer lists, and `certificates.bundles` / `certificates.authorities`.**

## Costly choices

- **Top-level `certificates:` section, with `issuers.<name>` keyed by issuer name** (not `dns.acme_server`, and not keying by mechanism like `acme-dns01`). Leaves honest room for `bundles`, `authorities`, other issuer kinds, and other challenges without overpromising or renaming later.
- **Migrating `dns.acme_email` via `autark8s update`** rather than keeping two parallel models for Let's Encrypt and custom ACME servers.

## Assuming

- `email` is optional under `acme:` (to be verified against cert-manager's CRD during planning).
- `server` must be an `https://` URL.
- Existing v0.1 clusters that still hand-list `../../autark8s/configs/letsencrypt-dns01` keep working until v0.3.0.
