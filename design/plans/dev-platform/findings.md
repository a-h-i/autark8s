# The dev platform: findings

Facts looked up for the plan, each with where it came from.

## The OIDC stand-in (2026-12-06)

Ahmed's rule: name an OIDC library if the effort is small, it can imitate variable claim shapes, and it needs little code of ours; otherwise Keycloak.

- **`zitadel/oidc` (Go), the provider package `pkg/op`:** it can put any claim in a token, per client. But a provider needs a storage of our own with about 22 methods (auth requests, codes, tokens, keys, clients, claims) and a login page, which the library leaves out. Its own example storage is about 60 KB of Go across six files. Source: the library's documentation through Context7, and the sizes of `example/server/storage` in its repository.
- **So the library route fails the rule:** the claims are flexible, the code is not little.
- **`navikt/mock-oauth2-server`:** a ready-made OIDC server for tests. MIT, active (last push 2026-11-30), runs standalone as a container (`ghcr.io/navikt/mock-oauth2-server`). Its README lists the authorization code flow with PKCE, and claims set per request from a JSON config, including in the ID token. It runs on the JVM. Source: its README.
- **Not checked for either:** serving the issuer over HTTPS with a certificate from the local CA, which the API server requires; kubelogin against it; a userinfo endpoint with the same claims.

## The mock OIDC server, tried (2026-12-06)

A spike on the workstation, in a temp folder: `ghcr.io/navikt/mock-oauth2-server:6.1.1` in a container, with a JSON config.

- **HTTPS with our own certificate works.** A PKCS12 keystore made from a throwaway CA, named in the config's `httpServer.ssl`. The discovery document names an `https` issuer. The server answered 2 seconds after start and held about 240 MB.
- **kubelogin works against it.** The pinned kubelogin (1.36.5) signed in through the authorization code flow with PKCE, trusting the throwaway CA, with `curl` playing the browser at the login page.
- **Claims come from the config, by the user name typed at the login page.** Three users in one config: one with `roles: [admin]`, one with `roles: [developer]`, one with no `roles` claim. Each ID token carried `iss`, `aud` (the client's ID), `preferred_username`, `roles` as a list, `email` and `email_verified` as configured.
- **The token is signed with RS256,** and its signature verifies against the server's JWKS.
- **The userinfo endpoint returns the same claims** for an access token from the web flow.
- **PKCE is enforced:** a token request with a wrong verifier got HTTP 400.

What it does not do, by design: it knows no clients and no passwords. Any client ID and any redirect address are accepted, and the login page takes a user name only.

Not tried: a Kubernetes API server accepting its tokens, Grafana's sign-in against it, and whether its signing key survives a restart.

## The rescue step in the documented path (2026-12-08)

- **The runbooks reach a host's rescue only through Robot.** `docs/procedures/describe-a-host.md` boots it with `autark8s-robot host rescue <ip> --reset`, and `docs/runbooks/retire-a-host.md` and `recreate-a-host.md` do the same. A host outside Hetzner has no documented way into rescue. Needed: the same steps with no provider specifics, assuming only that the adopter gets the machine into rescue and reaches it over SSH.
- **A lead to verify, not checked:** OpenStack's `sushy-tools` emulates a Redfish BMC for libvirt VMs, which a Redfish stand-in could build on.
