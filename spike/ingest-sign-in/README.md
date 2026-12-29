# Spike: how writers sign in to the ingest

Throwaway manifests and scripts of the spike for [#1748](https://github.com/a-h-i/autark8s/issues/1748). Nothing here ships.

- `mint-jwt`: signs a token with `openssl` alone.
- `jwks`: prints the key set of public or private keys, with the key IDs Kubernetes gives.
- `otlp`: sends one span.
- `local/`: a kind cluster with the pinned Envoy Gateway and an echo backend. `judge` runs the sign-in cases, `alloy.yaml` is the pinned Alloy with a projected token, `mtls.yaml` the second candidate, `second-policy.yaml` more than 16 tenants, `retry-refused.yaml` a refusal that writers retry, `hold-connection.py` how long an open connection keeps old keys.
- `platform/`: the dev platform's `full` stage. `render-ingest` prints the token route and its policy from the live `ingest` route, `host-setup` gives a host its key and timer, `host-switch` moves its Alloy from the password to the token. `host-badday` gives it an ended token, or none.
