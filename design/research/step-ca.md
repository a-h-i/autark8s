# step-ca

What step-ca 0.30.2 does as an ACME server below a CA it is handed, which the dev platform's ACME service depends on. Gathered 2026-12-15 on Fedora 45 in rootless Podman and a `kind` cluster with BIND 9.20 and cert-manager v1.21.3. **L** means tried; **V (code)** means read in the source at v0.30.2.

- **It runs with a CA it is handed and a root it holds no key of.** Its certificate file must hold both CAs, its own first; then every certificate it issues, and its own endpoint, come with the whole chain. With its own CA alone the engine's intermediate is missing from both. **L.**
- **It refuses an outside name itself** when the certificates it holds carry the limit, and refuses to start with a name of its own outside it. Its default certificate, for server and client authentication, passes under a CA for server authentication only. **L.**
- **It adds up the limits of its whole chain** rather than taking the narrowest, so a CA limited to `a.u1000.<…>` below one limited to `u1000.<…>` signed `web.b.u1000.<…>` after a valid challenge. A template of the provisioner's that calls `fail` refuses any other name when the order is finalised. V (code): `authority/internal/constraints`. **L.**
- **Its name policy** is read from `authority.policy` alone and ignored on a provisioner in the file; `*.<zone>` holds one label, and an empty list allows every name. **L.**
- **It asks its container's resolver on port 53** unless `--resolver=<address>:<port>` names another; no setting of its configuration file does. **L.**
- **An address needs http-01 or tls-alpn-01,** and an order for one is offered no challenge when the provisioner allows DNS-01 alone. **L.**
- **DNS-01 works against BIND with a TSIG key,** for a name and a wildcard; a member with a namespace's key gets certificates only for names in a zone that key may update, inside the limit. **L.**
- **A certificate lasts 24 hours by default** and at most, until the provisioner's claims say otherwise. Renewal without a challenge needs a certificate for client authentication, so with servers-only CAs it is refused; it can be switched off (`disableRenewal`). **L.**
- **Its own endpoint's certificate lasts 24 hours** whatever the claims say, and it renews it itself with about a third of its life left, with no restart: over 13 minutes it served five, each with a new serial. **L:** built with the value set to 5 minutes; the code that renews was as released.
- **As a service:** about 15 MB of memory, under a second to start, a 146 MB image. It keeps its accounts across a restart. With a configuration written by hand it has no admin API and no password, and one provisioner that issues only after a challenge. Anyone who reaches its port can make an account. **L.**
- **Its program carries a file capability** (see [Podman and pasta](podman-and-pasta.md)).
- **A client's library:** `golang.org/x/crypto/acme` does the order with about 100 lines for the RFC 2136 update; lego adds 20 modules.
