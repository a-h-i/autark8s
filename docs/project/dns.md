# `dns/`: a project's DNS

How a project states its DNS, and what `autark8s cluster sync` makes from it: each cluster's infra zone with its delegation and the record of its API, the app zones its clusters name, and the rights of each cluster's writer. For the person who runs the project. A project with no `dns.providers` makes no DNS this way.

## What sync makes

For a cluster `ci`, with `dns.infra.zone: infra.example.com`:

- **The infra zone** `ci.infra.example.com`, delegated from `infra.example.com` with an NS set there. It holds the record of `api_hostname`, such as `k8s.ci.infra.example.com`: an A set with the public address of each host that runs a control plane. `api_hostname` must be below the infra zone.
- **Each app zone** in the cluster's `dns.app_zones`. A zone with a `parent` is made by the first sync that needs it, delegated from its parent, and kept when the cluster goes. A zone without one must exist already: sync writes only its own records there, never its apex.
- **A grant** of each zone to the cluster's writer at that provider, when the cluster names one in `dns.writers`.

The dry run shows each change by zone. `--apply` makes them before it writes the files and applies the OpenTofu plan, zone by zone: the zone, its records, then its delegation in the parent, so a name resolves once it is delegated. Each marker is written before its record and deleted after it, so a run that stops halfway leaves nothing sync can't finish on the next run.

**Sync touches only what it marked.** Beside each record it writes a TXT set in the same zone, `_autark8s-<type>-<first label>.<rest>`, such as `_autark8s-a-k8s.ci.infra.example.com`, which names the cluster (`heritage=autark8s,cluster=ci`), or the project for an app zone's delegation. A zone sync made holds `_autark8s-zone.<zone>`.

- A record sync wants that exists with no marker and the same values gets its marker, and is the cluster's from then on; one that exists unmarked with other values, or with another cluster's marker, stops the run before anything changes.
- A record the cluster marked that it no longer wants, such as the address of a host that runs no control plane now, is deleted.
- Sync never deletes a zone, and never deletes an app zone's delegation.
- A cluster whose OpenTofu root still holds `dns.tf` is refused: run `autark8s update` to v0.2.0, which writes `dns-removed.tf` in its place, then take the cluster over with `cluster sync`, as the runbook for [moving a cluster off `dns.tf`](../runbooks/move-a-cluster-off-dns-tf.md) says.
- A marker claims its name even when its record is gone, as after a run that stopped halfway. To hand the name back, delete the marker.

## `autark8s.yaml`

```yaml
dns:
  infra:
    zone: infra.example.com # each cluster's infra zone is <cluster>.infra.example.com
    provider: main
  providers:
    main:
      driver: route53 # runs autark8s-dns-route53
      settings: # passed to the driver as they are
        region: us-east-1
      credentials: dns/main.sops.yaml
  zones:
    example.com: { provider: main } # exists; sync writes only delegations into it
    apps.example.com: { provider: main, parent: example.com } # sync makes it
```

| Key                                | What                                                                                                                                                                                                                                                                                                                                                                                                                   |
| ---------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `dns.infra.zone`                   | The domain each cluster's infra zone is under. It exists, at `dns.infra.provider`.                                                                                                                                                                                                                                                                                                                                     |
| `dns.infra.provider`               | The provider of the infra zones. Without it, the dry run prints the API's record for you to make.                                                                                                                                                                                                                                                                                                                      |
| `dns.providers.<name>`             | One account at a DNS provider. Two accounts at one cloud are two providers. The name is lower-case letters, digits and dashes.                                                                                                                                                                                                                                                                                         |
| `dns.providers.<name>.driver`      | The [ADI](../../adi/README.md) driver, run as `autark8s-dns-<driver>`: `azure`, `google`, `rfc2136` or `route53`, or one of your own.                                                                                                                                                                                                                                                                                  |
| `dns.providers.<name>.settings`    | The driver's settings, such as the Azure subscription. The [ADI README](../../adi/README.md) lists each driver's.                                                                                                                                                                                                                                                                                                      |
| `dns.providers.<name>.credentials` | The encrypted file of the driver's credentials, in `dns/`, which only the admins can decrypt.                                                                                                                                                                                                                                                                                                                          |
| `dns.providers.<name>.image`       | The repository of the driver's image that runs beside the cluster's bridge, such as `registry.example.com/acme/adi-driver-acme`, without a tag: sync tags it with the installed driver's version, without a `v`. Sync runs the driver in it as `/usr/local/bin/autark8s-dns-<driver>`, so the image holds it there. Left out for the platform's four drivers, whose images it publishes; required for one of your own. |
| `dns.zones.<zone>`                 | An app zone, which clusters name in their `dns.app_zones`, with its `provider`, and its `parent` when sync makes it. A parent is a zone of `dns.zones` above it.                                                                                                                                                                                                                                                       |

## The cluster's file

In `topology/clusters/<cluster>.yaml`, beside the nodes' resolvers:

```yaml
dns:
  app_zones: [apps.example.com] # names from autark8s.yaml's dns.zones
  writers:
    main: arn:aws:iam::123456789012:user/autark8s-ci # the identity the provider's driver grants the zones to
```

- **`dns.writers.<provider>`** is an identity you made at the provider for the cluster, in the form its driver takes: an Azure service principal's object id, an IAM user's ARN, a Google service account's email. Sync grants it each zone the cluster writes at that provider, and never revokes a grant.

## The drivers and their credentials

Pin each driver in `mise.toml` with the project's other tools, then `mise install`:

```toml
[tool_alias]
autark8s-dns-route53 = "github:a-h-i/autark8s"

[tools.autark8s-dns-route53]
version = "0.1"
version_prefix = "adi/drivers/route53/v"
matching_regex = "^autark8s-dns-route53-"
```

Make the credentials file with empty values, then fill it in with the `sops edit` command it prints:

```sh
autark8s secret new dns/main.sops.yaml access_key_id secret_access_key
```

Sync decrypts it into memory and gives it to the driver on stdin. The credentials need the rights the driver's section of the [ADI README](../../adi/README.md) names.

## The cluster's records and certificates

Sync also writes what lets the cluster's apps get names and certificates in its zones, through each provider's driver. It writes them for a provider once the cluster has that writer's credentials, in `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`; until then the dry run names the file it lacks.

```sh
autark8s secret new --k8s-secret external-dns/dns-main kubernetes/ci/controllers/dns-main.sops.yaml access_key_id secret_access_key
```

The keys are those of the driver's credentials, as in `dns/<provider>.sops.yaml`, for the identity in `dns.writers.<provider>`. For `rfc2136`, which takes no `dns.writers`, the writer is a TSIG key of the cluster's own that the server lets transfer and update the zone. In a zone clusters share, limit it to the cluster's names in the server's update policy, such as BIND's `update-policy { grant <key> subdomain <cluster>.<dns.infra.zone> ANY; };`, so neither external-dns nor the bridge can write another cluster's names.

A cluster that ran the platform's `infra:external-dns:<provider>` component has its records carried over: sync writes the v0.2 ownership record, `_<type>-owner.<name>`, for each record the component wrote, so the external-dns that replaces it goes on updating and deleting them. It reads the parent zone only until the child is delegated, writes the delegation last, and then reads the parent no more: the bridge owns the child, and the parent's stale records are left behind. Remove the component's entries from the cluster's own `kustomization.yaml`.

- **`controllers/generated/`** gets the ADI bridge, with the provider's driver beside it, and an external-dns for each provider, `external-dns-<provider>`, limited to the zones the cluster writes there, or to `<cluster>.<dns.infra.zone>` in an infra zone it shares. Each external-dns marks its records with `<cluster>-<provider>`.
- **`configs/generated/`** gets the issuer `letsencrypt-dns01`, with a DNS-01 solver for each provider's zones, limited the same way, through the bridge.
- **`adi-bridge-tsig.sops.yaml`**, in `controllers/` and in `configs/`, holds the key external-dns and cert-manager sign their updates to the bridge with. Sync makes it encrypted the first time; adding a provider later adds its key, and a key one file lacks is copied from the other, both of which need your age key.
- A provider the cluster stops writing to loses its external-dns, but the records it wrote stay, marked `<cluster>-<provider>`, and its key stays in both TSIG files. Delete the records at the provider and the key with `sops edit`, if you no longer want them.
- Sync lists these files in the cluster's own `kustomization.yaml` of each folder. It refuses a cluster whose own files still list external-dns, the bridge or the issuer with a provider of their own: [DNS and certificates](../capabilities/dns-and-certificates.md) adds those as components, which a cluster with `dns.providers` doesn't take.

## When a driver lacks a capability

A driver declares what it can do beyond writing records in a zone that exists. Sync asks it first, and the dry run says what it does in place of what is missing:

| Missing         | What sync does                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| --------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `zones`         | The cluster gets no zone of its own, for good: its records, its external-dns and its DNS-01 challenges use `dns.infra.zone`, under `<cluster>.<dns.infra.zone>`, and its writer can write the whole zone, as can anyone who reads the bridge's TSIG key, unless the server limits the writer to the cluster's names (above). A zone `<cluster>.<dns.infra.zone>` at the server, or a delegation of it, would hide them, so sync refuses either; a server that won't say whether it holds such a zone gets a note instead. An app zone with a `parent` is refused: make the zone and remove its `parent`. |
| `writer-grants` | A cluster's `dns.writers` entry for that provider is refused: grant its identity the zones by hand.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |

`autark8s cluster sync <cluster> --check`, which the `cluster-files` check runs, refuses what has no fallback. It asks the drivers without their credentials, so the drivers must be installed where the check runs.
