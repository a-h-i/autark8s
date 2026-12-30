# Spike: writers sign in to the ingest with client certificates

Throwaway manifests and scripts of the spike for [#2044](https://github.com/a-h-i/autark8s/issues/2044). Nothing here ships. Each script's header says how it is called.

- `make-certs`: the throwaway CAs and certificates of the cases.
- `gateway/`: `base.yaml` is the platform's shape on a local gateway with an echo backend, `certs.yaml` the first form of the certificate route, `stores.yaml` and `routes-on-stores.yaml` real Loki and Mimir with the platform's paths, `proven.yaml` the form to build from, `token-sets-tenant.yaml` the token design with the tenant written by the gateway.
- `judge`: the sign-in cases. `more-gateway`: 40 tenants, and a connection that outlives its certificate. `break-ca`: a CA bundle that is not valid. `probe`: whether an ingest takes certificates.
- `issuer/`: step-ca in the ingest's cluster. `token` and `writer` enrol and renew, `try` and `try-bad-days` attack it and take it away, `cluster-writer.yaml` is a second cluster that enrols and renews by itself.
- `alloy/`: `cluster.yaml` is every path of a cluster's Alloy, `refused.py` what it does when refused, `move` the way from a password to a certificate.
- `host/setup`: a host with a renewal timer and the packaged Alloy.
