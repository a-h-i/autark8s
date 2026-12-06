# The dev platform: findings

Facts looked up for the plan, each with where it came from.

## The OIDC stand-in (2026-12-06)

Ahmed's rule: name an OIDC library if the effort is small, it can imitate variable claim shapes, and it needs little code of ours; otherwise Keycloak.

- **`zitadel/oidc` (Go), the provider package `pkg/op`:** it can put any claim in a token, per client. But a provider needs a storage of our own with about 22 methods (auth requests, codes, tokens, keys, clients, claims) and a login page, which the library leaves out. Its own example storage is about 60 KB of Go across six files. Source: the library's documentation through Context7, and the sizes of `example/server/storage` in its repository.
- **So the library route fails the rule:** the claims are flexible, the code is not little.
- **`navikt/mock-oauth2-server`:** a ready-made OIDC server for tests. MIT, active (last push 2026-11-30), runs standalone as a container (`ghcr.io/navikt/mock-oauth2-server`). Its README lists the authorization code flow with PKCE, and claims set per request from a JSON config, including in the ID token. It runs on the JVM. Source: its README.
- **Not checked for either:** serving the issuer over HTTPS with a certificate from the local CA, which the API server requires; kubelogin against it; a userinfo endpoint with the same claims.
