# Project settings (`autark8s.yaml`)

`autark8s.yaml` sits at the root of your project beside `topology/`. `autark8s init` creates it, and CLI commands (`autark8s admin add`, `autark8s repo set`, `autark8s cluster add`) update it alongside your own edits. Every section is optional, except that a project with a cluster states `dns.infra.zone` and `repo.url`, and a legacy `v0.1` cluster listing `configs/letsencrypt-dns01` states `certificates.issuers.letsencrypt-dns01.acme.email`. `autark8s check` validates the file against the project schema.

## `dns`: default resolvers and DNS automation

```yaml
dns:
  default:
    host: { primary: 9.9.9.9, secondary: 149.112.112.112 }
    cluster: { primary: 9.9.9.9, secondary: 149.112.112.112 }
```

The `dns` block also declares DNS providers, infra zones, and app zones; see [DNS](dns.md).

Resolvers follow two independent three-tier chains—one for hosts and one for clusters. A later tier wins, and a tier always specifies both `primary` and `secondary` (each an IPv4 or IPv6 address):

| Tier | A host                                 | A cluster, for all its nodes                       |
| ---- | -------------------------------------- | -------------------------------------------------- |
| 1    | Quad9: `9.9.9.9` and `149.112.112.112` | The same                                           |
| 2    | `dns.default.host` in `autark8s.yaml`  | `dns.default.cluster` in `autark8s.yaml`           |
| 3    | `dns` in `topology/hosts/<name>.yaml`  | `dns.resolvers` in `topology/clusters/<name>.yaml` |

A cluster never inherits resolvers from a host, nor a host from a cluster.

## `certificates.issuers`

Optional. Declares named ACME DNS-01 certificate issuers; omit `certificates` if your project uses no ACME issuer:

```yaml
certificates:
  issuers:
    letsencrypt-dns01:
      acme:
        server: https://acme-v02.api.letsencrypt.org/directory
        email: admin@example.com
        challenge: dns01
    company-ca:
      acme:
        server: https://acme.corp.internal:8443/acme/acme/directory
        challenge: dns01
```

- **Rules:** `issuers` must be non-empty. Each key is a DNS-1123 label (1–63 lower-case letters, digits, and dashes; `selfsigned` is reserved). Each issuer holds one mechanism key, `acme`, with:
  - `server` (required): an `https://` URL with a host and optional `:port` and `/path` (no userinfo, query, fragment, quotes, whitespace, or `$`).
  - `email` (optional; required only for legacy `v0.1` clusters listing `configs/letsencrypt-dns01`): an email address without quotes, whitespace, or `$`.
  - `challenge` (required): `dns01`.
- On every cluster with DNS writer files, `autark8s cluster sync` renders one `ClusterIssuer/<name>` per declared issuer in `configs/generated/clusterissuers.yaml` (in sorted name order, with account Secret `<name>-account`, `email` omitted when unset, and the cluster's ADI-bridge DNS-01 solvers).
- When `certificates` is omitted, clusters with DNS writer files still get `external-dns` and `bridge.yaml`, without the platform's `adi-bridge` Deployment, `adi-bridge-patch.yaml`, new TSIG Secrets, or `ClusterIssuer`s.
- `autark8s cluster sync` writes `certificates.issuers.letsencrypt-dns01.acme.email` to each cluster's `cluster-vars.yaml` as `ACME_EMAIL` when set.
- Legacy `v0.1` clusters whose `configs/kustomization.yaml` hand-lists `../../autark8s/configs/letsencrypt-dns01` require `letsencrypt-dns01.acme.email` and Let's Encrypt's production server (`https://acme-v02.api.letsencrypt.org/directory`).
- `dns.acme_email` is retired; `autark8s update` migrates it into `certificates.issuers.letsencrypt-dns01`.

## `observability.base_remote_url`

Optional. The base URL every host and cluster sends its metrics, logs, and traces to, written as `https://<host>` or `https://<host>/<path>` with no port, query, or trailing slash.

When omitted, hosts and clusters send to `https://observability.<dns.infra.zone>`, using `dns.infra.zone` of this file ([Observability](../capabilities/observability.md)). The default name needs a cluster named `observability`, or another name here ([DNS and certificates](../capabilities/dns-and-certificates.md)). Run `autark8s cluster sync <cluster> --files-only` after changing this setting so `kubernetes/settings/observability-vars.yaml` stays in sync.

## `trust.roots`

Optional. Private CA roots as a list of PEM files relative to the project root:

```yaml
trust:
  roots:
    - trust/company-root.pem
```

Every host, Talos node, and cluster pod trusts these roots alongside the public roots ([Trusted roots](../capabilities/trusted-roots.md)):

- **Hosts** pick up changes on the next `autark8s host configure` ([Hosts](hosts.md#host-configure)).
- **Existing clusters** pick up changes on the next `autark8s cluster sync`, and their API servers once replaced ([Talos: A cluster that already runs](talos.md#a-cluster-that-already-runs)).
- **Rules:** each file holds one or more X.509 `CERTIFICATE` blocks and nothing else—never a private key—and must stay inside the project directory (no symlinks leaving the project). Because a root is a public certificate, commit it in clear. `autark8s check` (`trust-roots`) enforces these rules.

## `repo`

Names the Git repository that every cluster's Flux syncs from:

- `url`: an `ssh://` or `https://` repository URL (required before adding any cluster).
- `known_hosts`: the Git host's SSH host keys, one `known_hosts` line each (optional for `github.com`).

`autark8s repo set` writes both after asking you to verify the fingerprints ([Kubernetes: The repository Flux syncs from](kubernetes.md#the-repository-flux-syncs-from)).

## `state.default`

Optional. Default OpenTofu remote state backend used by `autark8s cluster add` when no `--state-s3-*` flags are given. It holds one backend key, `s3`, with `bucket`, `endpoint` (an `https` URL), and `region` set together. The first `autark8s cluster add --state-s3-*` call populates `state.default` automatically.

## `admins` and `clusters`

Managed by `autark8s admin add` and `autark8s cluster add`. They record each admin's SSH and age public keys and each cluster's age public key; `autark8s secret sync` regenerates `.sops.yaml` from them ([Secrets](../concepts/secrets.md)).
