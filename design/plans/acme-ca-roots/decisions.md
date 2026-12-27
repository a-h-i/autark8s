# ACME issuer CA roots: decisions

The decisions in force. A changed decision is edited in place.

## Setting shape and validation

### Explicit `ca_roots` array per ACME issuer, sharing `trust.roots` validation

- **Decided (Ahmed, 2026-12-27):** Each ACME issuer under `certificates.issuers.<name>.acme` takes an optional `ca_roots` array of unique project-relative PEM file paths (`minItems: 1`, `uniqueItems: true`), validated by a shared schema definition (`#/$defs/rootFiles`), shared `trust-roots` static check (`cli/internal/check/home/check.d/trust-roots.sh`), and shared Go PEM/X.509 validator (`cli/internal/trustroots/`), then base64-encoded into `ClusterIssuer.spec.acme.caBundle`. Issuers omitting `ca_roots` omit `spec.acme.caBundle`.
- **Why:** `cert-manager` `v1.22.0` replaces public system roots on an issuer whenever `spec.acme.caBundle` is set (`x509.NewCertPool()` in `pkg/acme/accounts/client.go:88`), so auto-copying `trust.roots` onto every issuer breaks `letsencrypt-dns01` on hybrid projects (superseding `#147`'s initial assumption that `caBundle` needed no setting of its own; `#147`'s 2026-12-12 `acme-dns01` rename/alias note was already superseded by `#1338`'s named issuer map in `8d6fa898`). Making `ca_roots` an array matches `trust.roots` for multi-file root rotation and YAML anchor/alias sharing (`&roots` / `*roots`), gives each issuer least-privilege CA pinning without coupling `certificates:` to `trust:`, and avoids duplicating path/PEM/X.509 rules.
- **Rejected:** Auto-populating `spec.acme.caBundle` from `trust.roots` with no issuer setting (breaks Let's Encrypt on any project that sets `trust.roots`); `trust_roots: true` boolean on `acme:` (bundles all project roots onto every opted-in issuer and forces distributing an ACME server's CA to every host, node, and pod namespace); a single-path string `ca_bundle` (forces manual PEM concatenation during root rollovers and prevents `*roots` YAML alias reuse with `trust.roots`); mounting `autark8s-trust-roots` into `cert-manager` (deadlocks `trust-manager` bootstrap because `trust-manager` `dependsOn: cert-manager`).

### Cut `include_public` from `acme.ca_roots`

- **Decided (Ahmed, 2026-12-27):** Do not add an `include_public` flag to combine public WebPKI roots with `ca_roots` in `spec.acme.caBundle`.
- **Why:** Unlike an app pod's global `SSL_CERT_FILE` (which serves multiple HTTPS peers at once), `spec.acme.caBundle` sits on one `ClusterIssuer` and validates only that single `acme.server`'s TLS certificate (`pkg/apis/acme/v1/types_issuer.go:59-66`). Public-TLS ACME servers omit `ca_roots`, private-TLS ACME servers set `ca_roots` (where excluding ~140 public CAs prevents WebPKI spoofing of internal ACME endpoints), and bundling ~200 KB of public roots into git-tracked `clusterissuers.yaml` would churn `cluster sync --check` whenever public roots change.
- **Rejected:** Embedding or fetching `trust-manager`'s public root bundle into `autark8s cluster sync` with freshness checks on `ca_roots`.
