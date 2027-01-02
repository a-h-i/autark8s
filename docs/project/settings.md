# Project settings (`autark8s.yaml`)

`autark8s.yaml` sits at the root of your project beside `topology/`. `autark8s init` creates it, and CLI commands (`autark8s admin add`, `autark8s repo set`, `autark8s cluster add`) update it alongside your own edits. Every section is optional, except that a project with a cluster states `dns.infra.zone` and `repo.url`. `autark8s check` validates the file against the project schema.

Correct a misspelt section by hand. Commands that use this file refuse one with a section they don't know, such as `admns`, since they can't tell what it was meant to be. `admin remove` and `repo set` still change the file, but `admin remove` then leaves the secrets as they are until you correct the section and run `autark8s secret sync`.

## `dns`: default resolvers and DNS automation

```yaml
dns:
  default:
    host: { primary: 9.9.9.9, secondary: 149.112.112.112 }
    cluster: { primary: 9.9.9.9, secondary: 149.112.112.112 }
```

The `dns` block also declares DNS providers, infra zones, and app zones; see [DNS](dns.md). Start with `autark8s dns provider add <name> --driver <driver>`, which also offers to set your domain (`dns.infra`) in a terminal when none is set. Set or change your domain or provider with `autark8s dns infra set --zone <domain> --provider <name>`, and add app zones with `autark8s dns zone add <zone> --provider <name>`. With `dns.infra.parent`, a zone of `dns.zones` above your domain, `autark8s cluster sync` makes the domain's zone and delegates it from there, if the provider's driver can make zones (`autark8s dns infra set --parent <zone>` states it). Otherwise you make the zone and delegate it before the first sync.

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
        ca_roots: [trust/company-root.pem]
        challenge: dns01
```

- **Rules:** `issuers` must be non-empty. Each key is a DNS-1123 label (1–63 lower-case letters, digits, and dashes; `selfsigned` is reserved). Each issuer holds one mechanism key, `acme`, with:
  - `server` (required): an `https://` URL with a host and optional `:port` and `/path` (no userinfo, query, fragment, quotes, whitespace, or `$`).
  - `email` (optional): an email address without quotes, whitespace, or `$`.
  - `challenge` (required): `dns01`.
  - `ca_roots` (optional): a non-empty list of unique project-relative PEM root certificate files, following the same path, symlink, UTF-8, `CERTIFICATE`-block, and X.509 rules as [`trust.roots`](#trustroots). Works on any ACME issuer key, including `letsencrypt-dns01`. To reuse `trust.roots` via a YAML anchor and alias (`&roots` / `*roots`), place `trust:` above `certificates:` in `autark8s.yaml` because YAML only resolves aliases to earlier anchors:

    ```yaml
    # only when hosts, nodes, and pods need this root too
    trust:
      roots: &roots [trust/company-root.pem]
    certificates:
      issuers:
        company-ca:
          acme:
            server: https://acme.corp.internal:8443/acme/acme/directory
            ca_roots: *roots
            challenge: dns01
    ```
- Each cluster selects which declared issuers (and/or the predefined `selfsigned` issuer) it runs under [`certificates.issuers`](topology.md#certificatesissuers-which-issuers-a-cluster-runs) in `topology/clusters/<cluster>.yaml`. `autark8s cluster add` seeds a new cluster with the sorted ACME issuer names from `autark8s.yaml`. Adding a new ACME issuer to `autark8s.yaml` later does not roll it out automatically: opt each existing cluster into it with `autark8s cluster issuer add <cluster> <issuer>`.
- The project defines issuers. Choose the one for shipped apps with `autark8s cluster issuer default <cluster> <issuer>` when several are listed or you supply a separate manifest.
- `autark8s cluster sync` renders one `ClusterIssuer/<name>` for each selected issuer in `configs/generated/clusterissuers.yaml` (in sorted name order): `selfsigned` renders with or without DNS writer files, while opted-in ACME issuers render only when the cluster also has DNS writer files (with account Secret `<name>-account`, `email` omitted when unset, base64-encoded `spec.acme.caBundle` when `ca_roots` is set, and the cluster's ADI-bridge DNS-01 solvers).
- When `ca_roots` is set on an issuer, `cert-manager` uses only those certificates to verify that issuer's `server` TLS certificate; issuers omitting `ca_roots` omit `spec.acme.caBundle` and keep `cert-manager`'s public system roots. `ca_roots` alone does not deploy `trust-manager` ([Trusted roots](../capabilities/trusted-roots.md)).
- When a cluster omits `certificates`, sets `certificates.issuers: []`, or selects only `selfsigned` (or when `certificates` is omitted from `autark8s.yaml`), clusters with DNS writer files still get `external-dns` and `bridge.yaml`, without the platform's `adi-bridge` Deployment, `adi-bridge-patch.yaml`, new TSIG Secrets, or ACME DNS-01 solvers.
- `autark8s cluster sync` writes `certificates.issuers.letsencrypt-dns01.acme.email` to each cluster's `cluster-vars.yaml` as `ACME_EMAIL` when set.
- `dns.acme_email` is retired; `autark8s update` migrates it into `certificates.issuers.letsencrypt-dns01`.

## `observability.ingest`

Optional. Where every host and cluster sends its metrics, logs and traces ([the ingest](../concepts/the-observability-ingest.md)): a cluster of this project, or an address outside it. State it with `autark8s observability set`, which also writes the files of every cluster that follow from it.

```yaml
observability:
  ingest: { cluster: observability }
```

| `ingest`                          | Hosts and clusters send to                                                                        |
| --------------------------------- | ------------------------------------------------------------------------------------------------- |
| `{ cluster: <name> }`             | `https://<name>.<dns.infra.zone>`                                                                 |
| `{ cluster: <name>, url: <url> }` | `<url>`, a name of that cluster ([DNS and certificates](../capabilities/dns-and-certificates.md)) |
| `{ url: <url> }`                  | `<url>`, outside the project                                                                      |

- **Without the key the project has no ingest,** and no cluster and no host runs Alloy. A host follows at its next `autark8s host configure`.
- **`cluster`** is [a cluster's name](topology.md): lower-case letters, digits and dashes, starting with a letter. It is also a part of the address, so it has at most 63 characters and doesn't end in a dash.
- **The named cluster need not exist yet.** The others send to an address that is not up, and keep trying.
- **`autark8s observability set` states the whole ingest.** To keep an explicit ingest URL, pass it again with `--url <url>`.
- **`url`** is `https://<host>` or `https://<host>/<path>`, with no port, query or trailing slash.
- **What each cluster runs of Alloy** follows from this key, from the cluster's [`telemetry.signals`](topology.md#telemetrysignals-what-a-cluster-sends) and from its credential ([Observability](../capabilities/observability.md#6-what-sends-to-the-ingest)). After an edit by hand, run `autark8s cluster sync <cluster>` for each cluster: the `cluster-files` check names those that are behind.
- **`autark8s observability unset`** takes the key out, and the clusters' Alloy with it. A host goes on sending until its next `autark8s host configure`.

## `observability.retention`

Optional. How long LGTM keeps each signal, for every cluster of the project and for its hosts:

```yaml
observability:
  retention:
    clusters: { metrics: 60d, logs: 30d, traces: 7d, audit: 2y }
    hosts: { metrics: 1y, logs: 90d, audit: 1y }
```

| Not stated | `metrics` | `logs`  | `traces`       | `audit` |
| ---------- | --------- | ------- | -------------- | ------- |
| `clusters` | 30 days   | 30 days | 14 days        | 1 year  |
| `hosts`    | 1 year    | 1 year  | they have none | 1 year  |

- **A cluster's own periods** are [`telemetry.retention`](topology.md#telemetryretention-how-long-a-clusters-signals-are-kept) in its topology file, and win over `clusters`. A writer from another project has those of `clusters`.
- **A period** is a Prometheus duration of `24h` or more, such as `48h`, `30d`, `4w` or `1y`. There is none for forever: state a long one.
- **Change it by command.** It writes the periods for every cluster of the project that runs LGTM too. Commit and push what it changed:

  ```sh
  autark8s observability retention set clusters metrics=60d traces=7d
  autark8s observability retention unset clusters traces
  autark8s observability retention list
  ```

  The first argument is `clusters`, `hosts` or the name of a cluster, whose own periods it then sets. After `unset`, the next period holds: the project's for a cluster, and otherwise the platform's. `list` shows every tenant's periods, and whether the cluster, the project or the platform states each.

- **After an edit by hand,** run `autark8s cluster sync <cluster>` for any one cluster. It writes the same files.
- **A shorter period deletes data.** The command names each period that becomes shorter. Once Flux has applied it, what is older is deleted for good.
- **A patch of your own** of Mimir's, Loki's or Tempo's `HelmRelease` that sets a period wins over what is stated. One that sets `spec.valuesFrom` has to keep the platform's entry, the ConfigMap `<store>-retention`, in its list (put it first so later entries can override it): sync refuses a list that leaves it out.
- **A limit of one tenant, or a log rule of your own,** stays in a patch. Write it as a merge patch, which leaves the periods as stated: the `HelmRelease` has no entry for a tenant that a JSON patch could change. A list of Loki's rules replaces the platform's, so it needs the audit log's rule too:

  ```yaml
  apiVersion: helm.toolkit.fluxcd.io/v2
  kind: HelmRelease
  metadata: { name: loki, namespace: lgtm }
  spec:
    values:
      loki:
        runtimeConfig: { overrides: { ci: { ingestion_rate_mb: 20 } } }
        limits_config:
          retention_stream:
            - { selector: '{log_type="audit"}', priority: 1, period: 1y }
            - { selector: '{app="debug"}', priority: 2, period: 48h }
  ```

  If a cluster or the hosts keep `audit` for another period than `clusters.audit` (the hosts keep it 1 year unless you state it), sync refuses `loki.limits_config.retention_stream`: either state the clusters' period for that tenant, or move its rules under `loki.runtimeConfig.overrides.<tenant>.retention_stream` with the audit rule at that tenant's `audit` period first in the list, as above.

- **In a project where no cluster runs LGTM** it has no effect, and `autark8s check` says so.
- `autark8s observability set` and `unset` leave it as it is.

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

Managed by `autark8s admin add` and `autark8s cluster add`. They record each admin's SSH and age public keys and each cluster's age public key; `autark8s secret sync` regenerates `.sops.yaml` from them ([Secrets](../concepts/secrets.md)). Each key under `clusters` is a cluster's name: lower-case letters, digits and dashes, starting with a letter. Unlike `observability.ingest.cluster`, a bad key under `clusters` stops only `autark8s check`, not other commands.
