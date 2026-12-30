# Spike: writers sign in to the ingest with OAuth2

Throwaway manifests and scripts of the second spike for [#2044](https://github.com/a-h-i/autark8s/issues/2044). Nothing here ships. They build on [mtls-sign-in](../mtls-sign-in/README.md). Each script's header says how it is called.

- `setup`: the platform's shape, the stores and Dex on a local cluster. `sign`: a throwaway issuer's keys and tokens.
- `server/`: `dex.yaml` is the token server, `hydra` tries Hydra with a host's own key and a cluster's service account token.
- `gateway/tokens.yaml`: the token server's name, and the ingest's token route beside the password route.
- `judge`: the sign-in cases. `more`: 40 more tenants, and one host shut out. `new-key` and `rotate`: the server's signing key lost, and replaced.
- `alloy/`: `outage.py` is an outage of the token server, `assertion` a service account token with no secret at Pocket ID, `own-key` Alloy's own signature at Hydra, `in-cluster` every path but traces with a service account token, `move` the way from a password to OAuth2.
