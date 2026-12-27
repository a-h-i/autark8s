# cert-manager

What cert-manager v1.21.3 does with a private ACME server and an RFC 2136 DNS server. Gathered 2026-12-10 and 2026-12-15 in a `kind` cluster, with BIND 9.20 taking TSIG updates for `dev.internal` and Pebble or step-ca as the CA, outside Flux; the upstream source was read at the pinned tag. Tried (**L**) unless it says otherwise.

- **One Ingress got a certificate through DNS-01 from a private CA,** chained to the private root, and a name and a wildcard both worked with the root as `caBundle`. The Secret's `tls.crt` holds the whole chain; its `ca.crt` is empty.
- **The solver is `dns01.rfc2136`,** with `nameserver`, `tsigKeyName`, `tsigAlgorithm` and `tsigSecretSecretRef`. Its default algorithm is MD5, and it spells them differently from external-dns (`HMACSHA256` against `hmac-sha256`); SHA-256 and SHA-512 are in both.
- **`caBundle` on an ACME issuer is inline only:** base64 of the PEM, no reference to a Secret. V (code).
- **It must be told where to resolve the zone.** It looks up the zone's SOA before presenting a challenge, by default through the cluster's DNS, which does not know `.internal`: the challenge stayed pending. The chart values `dns01RecursiveNameservers` and `dns01RecursiveNameserversOnly` pointed at the local DNS server fixed it. It must also resolve the CA's name, and the CA must resolve the zone.
- **A certificate's renewal is a new order with a new challenge.**
- **trust-manager v0.26.0** (read, not run) writes one bundle, its own public roots and the sources named, as a ConfigMap or a Secret into the namespaces a selector picks. Its public roots change only with its chart's package image, and it mounts nothing into a pod. V (code).
- **In cert-manager v1.22.0,** `spec.acme.email` is optional (`+optional`, `json:"email,omitempty"` in upstream `pkg/apis/acme/v1/types_issuer.go:38`); only `privateKeySecretRef` and `server` are required. V (code).
- **In cert-manager v1.22.0,** setting `spec.acme.caBundle` builds `pool := x509.NewCertPool()` instead of using system roots (`pkg/acme/accounts/client.go:87-95`), replacing public roots for that issuer alone (`pkg/apis/acme/v1/types_issuer.go:59-66`). `pkg/issuer/acme/setup.go:225-230` builds a fresh client per reconcile, so `caBundle` updates take effect without restarting `cert-manager`. V (code).
