# Certificate issuers: decisions

The decisions in force. A changed decision is edited in place.

## Setting shape and naming

### Top-level `certificates.issuers.<name>` separates issuer name from mechanism

- **Decided (Ahmed, 2026-12-25):** Certificate issuers live under top-level `certificates.issuers.<name>` in `autark8s.yaml`, where `<name>` is the issuer's name (such as `letsencrypt-dns01` or `company-ca`, becoming `ClusterIssuer.metadata.name`) and the body names the mechanism (`acme` with `server`, optional `email`, and `challenge: dns01`).
- **Why:** What the setting configures is certificates and issuers, not DNS. Keying by issuer name lets a project run multiple issuers side by side (such as Let's Encrypt and an internal CA) without conflating the issuer's identity with its mechanism, and leaves clean room under `certificates:` for bundles, authorities, other issuer kinds, and other challenge types later without overpromising.
- **Rejected:** `dns.acme_server` (misplaces a certificate issuer under `dns:` and limits a project to one custom ACME server); keying by mechanism such as `certificates.issuers.acme-dns01` (confuses mechanism with issuer identity); a forced rename of `letsencrypt-dns01` to `acme-dns01` with a temporary alias (unnecessary once issuers are named in a map).

### Migrate `dns.acme_email` into `certificates.issuers.letsencrypt-dns01` as a non-breaking `v0.2.2` update step

- **Decided (Ahmed, 2026-12-25):** `autark8s update` (`"v0.2.2"` snapshot) moves `dns.acme_email` into `certificates.issuers.letsencrypt-dns01` completely, and `autark8s init` writes the new format directly. Because `autark8s update` performs the migration automatically, the change is non-breaking (`Changed` / `Added` release notes, shipping on the `v0.2` line without ending `release/v0.2` fast-forwards).
- **Why:** `cli/internal/update/` already migrates `autark8s.yaml` via `RenameText` and `yamledit`, and a setting migration completed automatically by `autark8s update` is not a breaking change (`docs/contributing/release-flow.md:255`, matching `v0.2.1`).
- **Rejected:** Treating the migration as a `Breaking` `v0.3.0` change; keeping `dns.acme_email` as a separate parallel trigger beside `certificates.issuers`.

## Delivery order and scope boundaries

### Split into Iteration 1 (schema, reader, `init`, and `autark8s update`) and Iteration 2 (`cluster sync` rendering `ClusterIssuer`s)

- **Decided (Ahmed, 2026-12-25):** Iteration 1 delivers the `certificates.issuers` schema, Go reader, `autark8s init` starter, and `"v0.2.2"` `autark8s update` migration (proven by `mise run update-journey`, keeping rendered cluster manifests unchanged); Iteration 2 delivers `autark8s cluster sync` rendering `configs/generated/clusterissuers.yaml` for all declared issuers and the dev-platform `step-ca` live proof.
- **Why:** Separates the `autark8s.yaml` migration and two-way `update-journey` verification from the cluster manifest generation and live cert-manager/ADI-bridge proof into two small, independently reviewable pull requests.
- **Rejected:** Combining schema/update migration and `ClusterIssuer` manifest generation into one large pull request; an additive Iteration 1 that kept `dns.acme_email` untouched alongside `certificates.issuers`.

### Cut private CA trust (`caBundle` / `trust.roots`) out into #147

- **Decided (Ahmed, 2026-12-25):** This plan covers declaring and rendering named ACME DNS-01 issuers only; trusting a private ACME server's CA stays in [#147](https://github.com/a-h-i/autark8s/issues/147), which [#1338](https://github.com/a-h-i/autark8s/issues/1338) blocks.
- **Why:** Keeps `certificates.issuers` focused and avoids entangling issuer declaration with how CA bundles and `spec.acme.caBundle` are modelled.
- **Rejected:** Adding a `trust_roots: true` flag or implicit `trust.roots` injection in this slice.

### Leave shipped apps' `issuerRef` and HTTP-01 out of scope

- **Decided (Ahmed, 2026-12-25):** Shipped apps (`kubernetes/apps/{forgejo,lgtm,radar}/certificate.yaml`) stay on hardcoded `letsencrypt-dns01` (dev-platform tests patch them manually until the base is built), and HTTP-01 solvers stay out of scope.
- **Why:** Changing shipped apps belongs to the base design, not issuer declaration; HTTP-01 requires changing the Gateway's port-80 `allowedRoutes`, solver-pod backend labels, and network policies (`design/ingress.md`).
- **Rejected:** Introducing `${ACME_ISSUER}` across shipped apps now; adding HTTP-01 beside DNS-01.
