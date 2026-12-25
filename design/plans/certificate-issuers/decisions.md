# Certificate issuers: decisions

The decisions in force. A changed decision is edited in place.

## Setting shape and naming

### Top-level `certificates.issuers.<name>` separates issuer name from mechanism

- **Decided (Ahmed, 2026-12-25):** Certificate issuers live under top-level `certificates.issuers.<name>` in `autark8s.yaml`, where `<name>` is the issuer's name (such as `letsencrypt-dns01` or `company-ca`, becoming `ClusterIssuer.metadata.name`) and the body names the mechanism (`acme` with `server`, optional `email`, and `challenge: dns01`).
- **Why:** What the setting configures is certificates and issuers, not DNS. Keying by issuer name lets a project run multiple issuers side by side (such as Let's Encrypt and an internal CA) without conflating the issuer's identity with its mechanism, and leaves clean room under `certificates:` for bundles, authorities, other issuer kinds, and other challenge types later without overpromising.
- **Rejected:** `dns.acme_server` (misplaces a certificate issuer under `dns:` and limits a project to one custom ACME server); keying by mechanism such as `certificates.issuers.acme-dns01` (confuses mechanism with issuer identity); a forced rename of `letsencrypt-dns01` to `acme-dns01` with a temporary alias (unnecessary once issuers are named in a map).

### Migrate `dns.acme_email` into `certificates.issuers.letsencrypt-dns01` via `autark8s update`

- **Decided (Ahmed, 2026-12-25):** `autark8s update` moves `dns.acme_email` into `certificates.issuers.letsencrypt-dns01`, and `autark8s init` writes the new format directly.
- **Why:** `cli/internal/update/` already has structured `autark8s.yaml` migration helpers, so moving Let's Encrypt into the same format has little cost and avoids maintaining two parallel issuer models.
- **Rejected:** Keeping `dns.acme_email` as a separate implicit trigger for `letsencrypt-dns01` beside `certificates.issuers`.

## Scope boundaries

### Cut private CA trust (`caBundle` / `trust.roots`) out into #147

- **Decided (Ahmed, 2026-12-25):** This plan covers declaring and rendering named ACME DNS-01 issuers only; trusting a private ACME server's CA stays in [#147](https://github.com/a-h-i/autark8s/issues/147), which [#1338](https://github.com/a-h-i/autark8s/issues/1338) blocks.
- **Why:** Keeps `certificates.issuers` focused and avoids entangling issuer declaration with how CA bundles and `spec.acme.caBundle` are modelled.
- **Rejected:** Adding a `trust_roots: true` flag or implicit `trust.roots` injection in this slice.

### Leave shipped apps' `issuerRef` and HTTP-01 out of scope

- **Decided (Ahmed, 2026-12-25):** Shipped apps (`kubernetes/apps/{forgejo,lgtm,radar}/certificate.yaml`) stay on hardcoded `letsencrypt-dns01` (dev-platform tests patch them manually until the base is built), and HTTP-01 solvers stay out of scope.
- **Why:** Changing shipped apps belongs to the base design, not issuer declaration; HTTP-01 requires changing the Gateway's port-80 `allowedRoutes`, solver-pod backend labels, and network policies (`design/ingress.md`).
- **Rejected:** Introducing `${ACME_ISSUER}` across shipped apps now; adding HTTP-01 beside DNS-01.
