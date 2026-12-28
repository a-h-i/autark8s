# How each tool takes a private CA

What each tool the platform runs does when a private root must be trusted, for the pinned versions: whether a setting adds to the roots it has or replaces them, and where the setting is. Read in upstream sources at the versions the platform pins on 2026-12-14 and 2026-12-17, not run, unless it says otherwise. A pod does not read its node's trust store: each image carries its own.

## Adds to the roots the caller has

- **Talos:** a trusted roots document for the node, which serves image pulls and the registry settings (v1.14.7). See [Talos](talos.md#a-private-root-on-a-node).
- **Flux:** an `OCIRepository` takes a CA through `certSecretRef`; a `GitRepository` through `ca.crt`.
- **zot's sync,** and the **Actions runners** (`githubServerTLS`).

## Replaces them for that connection

- **cert-manager:** the issuer's `spec.acme.caBundle`, inline base64 PEM (rendered from `certificates.issuers.<name>.acme.ca_roots`). See [cert-manager](cert-manager.md).
- **The API server:** the authenticator's `certificateAuthority` (the field exists at Kubernetes v1.37). On Talos it is not needed: see Talos.
- **Loki** (`ca_file`), **Mimir** and **Tempo** (`tls_ca_path`): a file path. Mimir's and Tempo's keys were read on `main` only.
- **The Postgres backups** (`endpointCA`, a Secret reference) and **the OpenBao snapshot job** (the AWS CLI's `AWS_CA_BUNDLE`).
- **OpenBao** (`oidc_discovery_ca_pem`, a PEM written only when a cluster is new), **Grafana** (`tls_client_ca`) and **Radar** (`auth.oidc.caCert`).
- **Alloy** (`tls_config`), on a host and in a cluster; on a host it reads the system store when no CA is set.
- **A setting that replaces,** given a bundle of the public roots and the private one, behaves as one that adds.

## No setting: the image's store only

- **Forgejo's sign-in and its object storage client.**

## The workstation's tools

- **`flux pull artifact` and `cosign verify`** have no CA flag at the pinned versions; they read the workstation's store.
- **Not determined:** BuildKit's registry CA; Alloy's `mimir.rules.kubernetes` and `loki.rules.kubernetes` clients; the git side of Flux's `GitRepository`.
