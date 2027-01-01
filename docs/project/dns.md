# `dns/`: a project's DNS

How a project states its DNS, and what `autark8s cluster sync` makes from it: each cluster's infra zone with its delegation and the record of its API, the app zones its clusters name, the rights of each cluster's writer, and what lets the cluster's apps get names and certificates in those zones. For the person who runs the project. A project with no `dns.providers` makes no DNS this way. How sync does it is in [DNS](../../design/dns.md).

## Give a cluster DNS

1. **Add the provider,** once for the project: `autark8s dns provider add main --driver route53`. It asks for what the driver needs, and for your domain ([below](#the-drivers-and-their-credentials)). Then state each app zone, `autark8s dns zone add apps.example.com --provider main`, and your ACME DNS-01 issuers under `certificates.issuers` ([below](#autark8syaml)). Sync writes the domain as `DNS_DOMAIN` and, when `letsencrypt-dns01.acme.email` is set, the address as `ACME_EMAIL` ([below](#dns_domain-and-acme_email)).
2. **Add the cluster's `api_hostname`** below `<cluster>.<dns.infra.zone>`, such as `k8s.ci.infra.example.com`, in the cluster's topology file.
3. **State it in the cluster's file:** the ACME issuer(s) it selects under `certificates.issuers` ([below](#the-clusters-file)).
4. **Give the cluster its app zones and its writer:** `autark8s cluster dns add <cluster> <zone>` for each app zone ([below](#an-app-zone-for-a-cluster)). A cluster that writes only its infra zone needs `autark8s cluster dns writer add <cluster> <provider>` ([below](#the-clusters-writer)).
5. **Run the dry run,** `autark8s cluster sync <cluster>`. It shows each change to the DNS by zone, the files that would change and OpenTofu's plan. Then run it again with `--apply`.
6. **Commit and push.** Flux applies the files.

## What sync makes and leaves behind

For a cluster `ci`, with `dns.infra.zone: infra.example.com`:

- **The infra zone** `ci.infra.example.com`, delegated from `infra.example.com` with an NS set there. It holds the record of `api_hostname`, such as `k8s.ci.infra.example.com`: an A set with the public address of each host that runs a control plane. `api_hostname` must be below the infra zone.
- **The zone of your domain,** `infra.example.com`, when `dns.infra.parent` is set and the driver of `dns.infra.provider` can make zones: made there by the first sync, before the infra zone, delegated from the parent, and kept like an app zone. The parent can be at another provider. Its delegation in the parent is the project's: sync marks one it finds with the zone's name servers, stops before anything changes at an unmarked one with others, and changes one that has the project's marker to the zone's name servers. The cluster's writer gets no right to it, unless it is also one of the cluster's app zones. In every other case it is yours to make: it must exist at `dns.infra.provider`, delegated from its own parent, before the first sync. Sync stops before it changes anything while the zone is missing. An entry for your domain in `dns.zones` does not make sync create the zone; only `dns.infra.parent` does. Sync leaves the delegation of a zone you made alone, with one exception: when a cluster names your domain in its `dns.app_zones` and `dns.zones` gives it a `parent`, sync writes the delegation there, as for any app zone.
- **Each app zone** in the cluster's `dns.app_zones`. A zone with a `parent` is made by the first sync that needs it, delegated from its parent, and kept when the cluster goes. A zone without one must exist already: sync writes only its own records there, never its apex.
- **A grant** of each zone to the cluster's writer at that provider, when the cluster names one in `dns.writers`.

`--apply` makes the DNS before it writes the files and applies the OpenTofu plan. Sync marks each record it writes or adopts with a TXT set beside it, and changes or deletes only what its own markers name.

- **Records it didn't make:** one that exists with the values sync wants becomes the cluster's. One that exists with other values, stops the run before anything changes: change or delete it at the provider, or stop stating what needs it. So does a name another cluster marked, even when its record is gone: delete that `_autark8s-…` TXT marker to hand the name back.
- **Left behind:** a record the cluster no longer wants, such as the address of a host that runs no control plane now, is deleted. A zone never is, and neither is the delegation of an app zone or of your domain's zone. A grant is never revoked.
- **OpenTofu:** sync refuses a plan that deletes a DNS resource, on every cluster. Apply one you mean with `autark8s cluster tofu <cluster> -- apply`.
- **A `dns.tf` in a cluster's OpenTofu root** cannot be used alongside `dns.infra.provider`: sync refuses before decrypting credentials, calling any DNS driver, writing files, or running OpenTofu.
  - **To keep `dns.tf`:** unset `dns.infra.provider` (its state stays untouched, and app zones at a provider keep working).
  - **To let sync make the DNS:**
    1. Remove `dns.tf`'s resources from OpenTofu state with `autark8s cluster tofu <cluster> -- state rm <address>`.
    2. Remove `dns.tf`'s data sources (`data.<type>.<name>`) from OpenTofu state with the same command.
    3. Delete `tofu/clusters/<cluster>/dns.tf`.
    4. Remove any `dns.tf`-only provider from `versions.tf` and [re-lock `.terraform.lock.hcl`](opentofu.md#providers).

> **Note:** Updating from `v0.2` to `v0.3`: `autark8s update` stops before `v0.3.0` when any cluster either (1) lists retired `v0.1` DNS kustomization entries, with or without `dns.tf`, or (2) has `dns.tf`, and the project sets `dns.infra.provider` or has `DNS_DOMAIN`/`ACME_EMAIL` in `kubernetes/settings/dns-vars.yaml`. Move those clusters on the last `v0.2` release using [Move a cluster off `dns.tf`](https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/) before updating. If you keep your own `dns.tf` without `dns.infra.provider`, moving `DNS_DOMAIN` and `ACME_EMAIL` from `kubernetes/settings/dns-vars.yaml` into `autark8s.yaml` lets you keep `dns.tf`.

## `autark8s.yaml`

```yaml
dns:
  infra:
    zone: infra.example.com # each cluster's infra zone is <cluster>.infra.example.com
    provider: main
    parent: example.com # sync makes infra.example.com, delegated from here; without it, you do
  providers:
    main:
      driver: route53 # runs autark8s-dns-route53
      settings: # passed to the driver as they are
        region: us-east-1
      credentials: dns/main.sops.yaml
  zones:
    example.com: { provider: main } # exists; sync writes only delegations into it
    apps.example.com: { provider: main, parent: example.com } # sync makes it
certificates:
  issuers:
    letsencrypt-dns01:
      acme:
        server: https://acme-v02.api.letsencrypt.org/directory
        email: admin@example.com
        challenge: dns01
```

| Key                                | What                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `dns.infra.zone`                   | Your domain, stated once. Each cluster's infra zone is under it, and sync writes it into each cluster as `DNS_DOMAIN`. Every project with a cluster states it. With `dns.infra.provider`, sync makes this zone when `dns.infra.parent` is set; otherwise you make it there and delegate it before the first sync ([which case is which](#what-sync-makes-and-leaves-behind)).                                                        |
| `dns.infra.provider`               | The provider of the infra zones. Without it, the dry run prints the API's record for you to make, and sync makes no record or certificate for a name under `<cluster>.<dns.infra.zone>`, Grafana's and Radar's included.                                                                                                                                                                                                             |
| `dns.infra.parent`                 | Optional. The zone of `dns.zones` above your domain that sync delegates it from, at that zone's own provider. With it, sync makes the domain's zone at `dns.infra.provider`, if the driver can make zones. If `dns.zones` also states your domain with a `parent`, for clusters that name it as an app zone, both must give the same parent: sync, `autark8s dns infra set` and `autark8s check` refuse a project where they differ. |
| `certificates.issuers.<name>.acme` | A named ACME DNS-01 issuer (`server`, optional `email` and `ca_roots`, `challenge: dns01`). Sync renders one `ClusterIssuer/<name>` on each cluster that opts into the issuer and has DNS writer files, base64-inlining `ca_roots` as `spec.acme.caBundle` when set, and writes `letsencrypt-dns01.acme.email` to `cluster-vars.yaml` as `ACME_EMAIL` when set ([Settings](settings.md#certificatesissuers)).                        |
| `dns.providers.<name>`             | One account at a DNS provider. Two accounts at one cloud are two providers. The name is lower-case letters, digits and dashes.                                                                                                                                                                                                                                                                                                       |
| `dns.providers.<name>.driver`      | The [ADI](../../adi/README.md) driver, run as `autark8s-dns-<driver>`: `azure`, `google`, `rfc2136` or `route53`, or one of your own.                                                                                                                                                                                                                                                                                                |
| `dns.providers.<name>.settings`    | The driver's settings, such as the Azure subscription. See [Built-in driver reference](#built-in-driver-reference) below.                                                                                                                                                                                                                                                                                                            |
| `dns.providers.<name>.credentials` | The encrypted file of the driver's credentials, in `dns/`, which only the admins can decrypt.                                                                                                                                                                                                                                                                                                                                        |
| `dns.providers.<name>.image`       | Required for a driver of your own; for a built-in one, names a mirror: the repository of the driver's image, such as `registry.example.com/acme/adi-driver-acme`, without a tag. The image holds the driver as `/usr/local/bin/autark8s-dns-<driver>`; sync tags it with the installed driver's version, without a `v`. Left out for the four built-in drivers.                                                                      |
| `dns.zones.<zone>`                 | An app zone, which clusters name in their `dns.app_zones`, with its `provider`, and its `parent` when sync makes it. A parent is a zone of `dns.zones` above it. A zone is at one provider: an entry for your domain names the same one as `dns.infra.provider`.                                                                                                                                                                     |

`autark8s dns infra set` writes `dns.infra`: `--zone`, `--provider`, `--parent` or several of them, and a flag you leave out keeps its value. A parent that `dns.zones` lacks is added at the domain's provider. A new provider is also set on the entry of your domain in `dns.zones`, if there is one. It asks before it writes (`--apply` outside a terminal) and lists the clusters to sync. It writes nothing when:

- the provider is not under `dns.providers`;
- a cluster's `api_hostname` is not below `<cluster>.<zone>`;
- a cluster has a `dns.writers` entry for a provider it would write no zone of. Take the entry out of the cluster's file first;
- a cluster names an app zone `<cluster>.<zone>` at another provider than the one for the infra zone;
- `--parent` is not above the domain, or the driver of its provider can't make zones.

When the zone moves the address of the ingest ([Project settings](settings.md#observabilityingest)), it names the passwords the new address will be sent.

`autark8s dns zone add <zone>` adds an app zone to `dns.zones`, at the provider `--provider` names; a project with one provider needs none. Give `--parent` for a zone that sync is to make: a parent that `dns.zones` lacks is added at the same provider, and is taken to exist there. It asks before it writes (`--apply` outside a terminal). It writes nothing when:

- the provider is not under `dns.providers`;
- the zone is stated with another provider or parent;
- `--parent` is not above the zone, or the driver of the provider can't make zones.

`--parent`, on either command, asks the provider's driver whether it can make zones, so [install the driver](#the-drivers-and-their-credentials) first. A parent at another provider than the zone is stated there before the zone:

```sh
autark8s dns zone add example.com --provider registrar
autark8s dns zone add apps.example.com --provider main --parent example.com
```

## The cluster's file

In `topology/clusters/<cluster>.yaml`, beside the nodes' resolvers:

```yaml
dns:
  app_zones: [apps.example.com] # names from autark8s.yaml's dns.zones
  writers:
    main: arn:aws:iam::123456789012:user/autark8s-ci # the identity the provider's driver grants the zones to
certificates:
  issuers: [letsencrypt-dns01] # issuers from autark8s.yaml's certificates.issuers (or selfsigned)
```

- **`dns.writers.<provider>`** is an identity you made at the provider for the cluster, in the form its driver takes: an Azure service principal's object id, an IAM user's ARN, a Google service account's email. `autark8s cluster dns writer add` writes it. Sync grants it each zone the cluster writes at that provider, and never revokes a grant. When the driver can grant and a writer has no identity stated, sync says so.

## An app zone for a cluster

```sh
autark8s cluster dns add ci apps.example.com
```

It adds the zone to the cluster's `dns.app_zones`, and to `dns.zones` when the project lacks it. A cluster with no writer at the zone's provider gets one, as [`cluster dns writer add`](#the-clusters-writer) makes it. The provider comes first, with its driver installed ([below](#the-drivers-and-their-credentials)). It shows everything it would write, and asks.

| You want to                                     | Do                                                                                                                                                                                                                                 |
| ----------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Have sync make the zone and delegate it         | `--parent <zone>`, such as `example.com`. A parent that `dns.zones` lacks is added at the same provider.                                                                                                                           |
| Name the provider of a new zone                 | `--provider <name>`, needed when the project has several.                                                                                                                                                                          |
| Add a zone the project states, or a second zone | Name the zone. Its provider and parent are read, and a writer file that is there is not asked about.                                                                                                                               |
| Run it with no question asked                   | `--writer <identity> --credentials <path\|-> --apply`, with `--same-credentials` in place of `--credentials` for the project's own; a cluster with its writer needs `--apply` alone. A new zone gets no parent without `--parent`. |

It writes nothing when the provider is not under `dns.providers`, when the zone is stated with another provider or parent, and when `cluster sync` would refuse the cluster's DNS. Run `autark8s cluster sync <cluster>` next.

## Take a zone or a writer out

| You want to                        | Do                                                    |
| ---------------------------------- | ----------------------------------------------------- |
| Stop a cluster writing an app zone | `autark8s cluster dns remove ci apps.example.com`     |
| Take a cluster's writer out        | `autark8s cluster dns writer remove ci main`          |
| Take a zone out of the project     | `autark8s dns zone remove apps.example.com`           |
| Run one with no question asked     | Add `--apply`. Without it, a script gets the preview. |

Each shows what it would change and asks. After a cluster's change, commit and push the files.

- **No command deletes anything at a provider.** Zones, delegations, records, credentials and grants stay there, and the command names them. Remove and revoke them at the provider.
- **`cluster dns remove`** takes the zone out of `dns.app_zones`. With the cluster's last zone at a provider, its `dns.writers` entry and its external-dns go too. The writer file stays until `cluster dns writer remove`.
- **`cluster dns writer remove`** removes the writer file, its line in `controllers/kustomization.yaml` and the `dns.writers` entry. While the cluster still writes zones there, their external-dns and certificates stop: the command names the zones before it asks. To have them again, run [`cluster dns writer add`](#the-clusters-writer). That is also how to drop a writer's identity: remove the writer, then add it without `--writer`.
- **`dns zone remove`** refuses a zone that a cluster names, that another zone has as its parent or that `dns.infra.parent` names, and says which command frees it.

## The drivers and their credentials

Add a provider with its driver:

```sh
autark8s dns provider add main --driver route53
```

mise installs the driver, and the driver says which settings and credentials it takes. The command asks for them, and the credentials don't show as you type. For the first provider it also asks for your domain. It then shows what it would write, and asks. Until the yes, nothing in the project changes. After it, the project has the driver's pin in `mise.toml` and `mise.lock`, the credentials encrypted in `dns/<name>.sops.yaml`, the entry under `dns.providers`, and `dns.infra`.

From a script, every answer is a flag. Without `--apply` it checks everything and writes nothing:

```sh
<tool> | autark8s dns provider add main --driver route53 --setting region=eu-central-1 \
  --infra-zone infra.example.com --credentials - --apply
```

| You want to                                        | Do                                                                                                                                                                          |
| -------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Pipe the credentials in from a secret tool         | `--credentials -`. The tool prints one JSON or YAML mapping of the driver's names to values.                                                                                |
| Give them from a file of your own                  | `--credentials <path>`, the same mapping. Keep the file outside the project's checkout, readable by you alone, and delete it once the command has written the credentials.  |
| Give a setting                                     | `--setting key=value`, once for each. Never a credential: the shell keeps what you type.                                                                                    |
| Have sync make your domain's zone                  | `--infra-parent example.com`, a zone above it that exists at the provider.                                                                                                  |
| Have this provider serve the domain that is stated | `--set-infra`. Without a flag for the domain, a second provider leaves it alone, and so does a script.                                                                      |
| Rotate the credentials, or change a setting        | Run the command again with every setting. It replaces the provider whole: a setting you leave out is dropped, and the preview shows it. It then names the clusters to sync. |
| Use a driver of your own                           | Pin and install it as `autark8s-dns-<driver>` first, then give `--driver <driver> --image <repository>`. The command leaves its pin alone.                                  |

- **It refuses** a credentials file that another provider uses, `--infra-parent` when the driver can't make zones, and a new driver that can't do what a cluster uses the provider for.
- **It warns** when the project already states `dns.infra.parent` and the new driver of your domain's provider can't make zones: sync then makes neither the domain's zone nor its delegation, so make them by hand.
- **It doesn't try the credentials at the provider.** A wrong one shows in the dry run of `autark8s cluster sync`.
- **When it fails while it writes,** it names the files it wrote. Run the same command again.

### A provider by hand

The command needs a driver that speaks ADI 1.2: the built-in ones from 0.3, and `rfc2136` from 0.2. For another one, state the provider in `autark8s.yaml` ([above](#autark8syaml)), and pin its driver in `mise.toml` with the project's other tools. Then run `mise lock` and `mise install`:

```toml
[tool_alias]
autark8s-dns-route53 = "github:a-h-i/autark8s"

[tools.autark8s-dns-route53]
version = "0.3"
version_prefix = "adi/drivers/route53/v"
matching_regex = "^autark8s-dns-route53-"
```

Make the credentials file with empty values, then fill it in with the `sops edit` command it prints:

```sh
autark8s secret new dns/main.sops.yaml access_key_id secret_access_key
```

### Built-in driver reference

Each built-in driver ships as `autark8s-dns-<driver>`, which `autark8s dns provider add` pins in `mise.toml`.

<!-- tabs -->

**Route 53**

Driver: `route53`. Declares `zones`, `writer-grants`, and `atomic-batch`.

| Key                       | In          | Meaning                                                                                  |
| ------------------------- | ----------- | ---------------------------------------------------------------------------------------- |
| `region`                  | settings    | Optional, `us-east-1` when omitted (picks the AWS partition and where a role is assumed) |
| `access_key_id`           | credentials | IAM user access key                                                                      |
| `secret_access_key`       | credentials | IAM user secret key                                                                      |
| `role_arn`                | credentials | Alternative to access key: IAM role to assume                                            |
| `web_identity_token_file` | credentials | With `role_arn`: path to an OIDC token file trusted by the role                          |

- **Permissions:** on every hosted zone, `route53:{ListHostedZonesByName,GetHostedZone,CreateHostedZone,DeleteHostedZone,ListResourceRecordSets,ChangeResourceRecordSets}`. For `writer-grants`, also `iam:{ListUsers,GetUser,ListUserPolicies,GetUserPolicy,PutUserPolicy,DeleteUserPolicy}` on every user. Optionally also allow `iam:GetAccountAuthorizationDetails` to list grants in fewer calls; without it the driver falls back to listing each user's inline policies.
- **Writer identity:** an IAM user's full ARN. A role is refused: leave `--writer` out, and give the role its rights at AWS. Each grant is an inline policy `autark8s-dns-route53-<zone id>` (IAM allows up to 2,048 characters of inline policies per user, about 7 zones).

**Azure DNS**

Driver: `azure`. Declares `zones` and `writer-grants`.

| Key                    | In          | Meaning                                                                                 |
| ---------------------- | ----------- | --------------------------------------------------------------------------------------- |
| `subscription_id`      | settings    | Azure subscription holding the zones                                                    |
| `resource_group`       | settings    | Resource group holding the zones                                                        |
| `tenant_id`            | credentials | Service principal tenant ID                                                             |
| `client_id`            | credentials | Service principal application ID                                                        |
| `client_secret`        | credentials | Service principal client secret                                                         |
| `federated_token_file` | credentials | Alternative to `client_secret`: path to an OIDC token file the service principal trusts |

- **Permissions:** `DNS Zone Contributor` on the resource group; for `writer-grants`, also a role able to assign roles there (such as `Role Based Access Control Administrator`).
- **Writer identity:** a service principal's object ID.

**Google Cloud DNS**

Driver: `google`. Declares `zones`, `writer-grants`, and `atomic-batch`.

| Key                | In          | Meaning                                                                          |
| ------------------ | ----------- | -------------------------------------------------------------------------------- |
| `project_id`       | settings    | GCP project holding the zones                                                    |
| `credentials_json` | credentials | Service account key JSON or `external_account` workload identity federation JSON |

- **Permissions:** `roles/dns.admin` on the project.
- **Writer identity:** a service account email. Sync grants conditional `roles/dns.admin` (records only) plus `roles/dns.reader` on each zone. For pre-existing zones not created by the driver, also grant `roles/dns.reader` on the project.

**RFC 2136**

Driver: `rfc2136`. Works with any server supporting TSIG-signed dynamic updates (BIND, Knot, PowerDNS, Technitium). Declares no capabilities: zones and keys are managed on the server itself.

| Key              | In          | Meaning                                                                     |
| ---------------- | ----------- | --------------------------------------------------------------------------- |
| `server`         | settings    | Primary DNS server hostname or IP (not a forwarding secondary)              |
| `port`           | settings    | Server port, a number; `53` when omitted                                    |
| `tsig_key_name`  | credentials | TSIG key name on the server                                                 |
| `tsig_secret`    | credentials | TSIG key secret (base64)                                                    |
| `tsig_algorithm` | credentials | `hmac-sha256`, `hmac-sha384`, or `hmac-sha512` (`hmac-sha512` when omitted) |

- **Server setup:** allow the key both zone transfer (AXFR) and dynamic update over TCP, and keep server and client clocks within 5 minutes.
- **Writer identity:** none: leave `--writer` out, and create a separate per-cluster TSIG key on the server scoped to that cluster's zone or subdomain.

<!-- /tabs -->

A credential that names a token file needs that file in the driver's container too, and never under `/var/run/secrets/kubernetes.io/serviceaccount` ([credentials in a cluster](../../adi/README.md#its-drivers)).

For protocol internals and writing a custom driver, see [adi/README.md](../../adi/README.md).

## The cluster's records and certificates

A cluster's apps get names and certificates in its zones once the cluster has the writer's credentials, in `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`. Until then sync names the command that adds them, and the provider gets nothing in the cluster.

### The cluster's writer

Make an identity for the cluster at the provider, with a credential of its own, then add it:

```sh
autark8s cluster dns writer add ci main
```

It asks for the identity that sync grants the zones to, and for the credentials the provider's driver takes. The identity shows as you type it, and the credentials don't. It then shows what it would write, and asks. After the yes, the cluster has the encrypted file and the files sync makes from it ([below](#what-sync-writes-for-the-writer)), and `dns.writers.<provider>`. Run `autark8s cluster sync <cluster>` next, which grants the identity its zones.

| You want to                                                        | Do                                                                                                                                                                                                                                                                                    |
| ------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Pipe the credentials in from a secret tool, with no question asked | `<tool> \| autark8s cluster dns writer add ci main --writer <identity> --credentials - --apply`. The tool prints one JSON or YAML mapping of the driver's names to values. Leave `--writer` out for credentials that need no grant from sync, or when the identity is stated already. |
| Give them from a file of your own                                  | `--credentials <path>`, the same mapping. Keep the file outside the project's checkout, readable by you alone, and delete it once the command has written the credentials.                                                                                                            |
| State the identity, or change it, and keep the credentials         | `--writer <identity>`                                                                                                                                                                                                                                                                 |
| Rotate the credentials                                             | Run the command again. It replaces the file, also one made by hand, and keeps the identity.                                                                                                                                                                                           |
| Try it with the project's own credentials                          | `--same-credentials`, as an admin. The cluster then has all the project's rights at the provider: in production, give it its own.                                                                                                                                                     |

- **The names it takes are the driver's:** those marked `credentials` in the [driver reference](#built-in-driver-reference), and it lists them when one is wrong. Give one type of credential, whole.
- **A credential that is a file,** such as Google's `credentials_json`, is asked for as the file's path. In a mapping it is the file's text as one string.
- **When it fails while it writes,** it names the files it wrote. Check those before you run a sync, and run the command again with both the identity (`--writer`) and the credentials: one of the two can be new and the other old.
- **It doesn't try the credentials at the provider.** A wrong one shows in the logs of the cluster's `external-dns-<provider>`.
- **It is refused** for a provider the cluster writes no zone at, and `--writer` for a driver that [can't grant](#when-a-driver-lacks-a-capability).

For `rfc2136`, which takes no `--writer`, the writer is a TSIG key of the cluster's own that the server lets transfer and update the zone. In a zone clusters share, limit it to the cluster's names in the server's update policy, such as BIND's `update-policy { grant <key> subdomain <cluster>.<dns.infra.zone> ANY; };`, so one cluster can't write another's names.

### The writer by hand

To take credentials, `cluster dns writer add` needs a driver that speaks ADI 1.2: the built-in ones from 0.3, and `rfc2136` from 0.2. For an older one, or one of your own that can't say what it takes, make the file with the keys of the driver's credentials:

```sh
autark8s secret new --k8s-secret external-dns/dns-main kubernetes/ci/controllers/dns-main.sops.yaml access_key_id secret_access_key
```

Fill it in with the `sops edit` command it prints, state the identity in `dns.writers.<provider>`, then run `autark8s cluster sync <cluster> --apply`.

### What sync writes for the writer

- **For each provider the cluster has a writer file for, an external-dns,** limited to the zones the cluster writes at that provider, or to `<cluster>.<dns.infra.zone>` in an infra zone shared with other clusters. It writes the Gateway's names. `bridge.yaml` and `external-dns-<provider>` go in `controllers/generated/`.
- **For each issuer the cluster opts into under [`certificates.issuers`](topology.md#certificatesissuers-which-issuers-a-cluster-runs) in `topology/clusters/<cluster>.yaml`, a `ClusterIssuer/<name>`** in `configs/generated/clusterissuers.yaml` (sorted by name, with `generated` listed in `configs/kustomization.yaml`). Predefined `selfsigned` renders even without a DNS writer file. Adding a new ACME issuer to `autark8s.yaml` later requires opting existing clusters into it in `topology/clusters/<cluster>.yaml`.
- **When the cluster both has a DNS writer file and opts into at least one ACME issuer:** `ClusterIssuer/<name>` manifests get account Secret `<name>-account`, `email` omitted when unset, base64-encoded `spec.acme.caBundle` when `ca_roots` is set, and RFC 2136 DNS-01 solvers through the ADI bridge for the same zones; `controllers/generated/` gets `controllers/adi-bridge` and `adi-bridge-patch.yaml`; `configs/generated/` gets the ADI network policy component; and both `controllers/` and `configs/` get `adi-bridge-tsig.sops.yaml`.
- **Waiting ACME issuers:** when a cluster opts into an ACME issuer before its DNS writer file exists, sync succeeds without rendering that ACME issuer or `adi-bridge`, and prints a note with either the `autark8s cluster dns writer add` command for the missing `dns-<provider>.sops.yaml` (saying "or DNS-01 solver" only when the cluster opted into an ACME issuer) or that no DNS provider covers the cluster yet.
- **TSIG key encryption:** sync creates `adi-bridge-tsig.sops.yaml` encrypted; adding a key for a new provider later needs your age key.
- **Generated files:** don't edit them by hand.
- **A provider the cluster stops writing to** loses its external-dns. The records it wrote stay, marked `<cluster>-<provider>`, and so does its key in both TSIG files. Delete the records at the provider, and the key with `sops edit`, if you no longer want them.

Sync and `autark8s check` always refuse the retired `../../autark8s/configs/selfsigned-issuer` entry in `configs/kustomization.yaml` (list `selfsigned` under `certificates.issuers` in `topology/clusters/<cluster>.yaml`, or run `autark8s update`), and always refuse the retired `v0.1` `../../autark8s/controllers/external-dns`, `../../autark8s/controllers/external-dns/provider/*`, `../../autark8s/configs/letsencrypt-dns01`, and `../../autark8s/configs/letsencrypt-dns01/provider/*` entries even without a writer file or declared ACME issuers. To clear the retired DNS entries, remove them and run `autark8s cluster sync <cluster> --files-only`. When a cluster has a writer file and active ACME solvers, sync also refuses `../../autark8s/controllers/adi-bridge` in its own `controllers/kustomization.yaml`.

> **Note:** Those retired `v0.1` DNS entries also trigger the `v0.3.0` `autark8s update` gate described under [What sync makes and leaves behind](#what-sync-makes-and-leaves-behind).

## Zones at more than one provider

A zone under another zone can be at a different provider. Each name is written only into the zone it belongs to: with `apps.example.com` at one provider and `eu.apps.example.com` at another, a name under `eu.apps.example.com` goes to the second and is not copied into the first.

Sync refuses two cases:

| Case                                                                                                                                                                   | Do instead                                                                                                                              |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| A zone sits between two zones of another provider: `example.com` and `eu.apps.example.com` at provider A, `apps.example.com` at provider B.                            | Move `eu.apps.example.com` to provider B, or `apps.example.com` to provider A, so no zone of one provider sits inside two of the other. |
| One name is held at two providers: an app zone equal to `<cluster>.<dns.infra.zone>` while the infra zone is shared, or equal to `dns.infra.zone` at another provider. | Give the name to one provider: remove the zone from the other, or rename it.                                                            |

## When a driver lacks a capability

A driver can lack the power to make zones or to grant a writer rights. The dry run says what sync does in its place:

| Missing         | What it means for you                                                                                                                                                                                                                                                                                                                                        |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `zones`         | The cluster gets no zone of its own: its names are under `<cluster>.<dns.infra.zone>`, in the infra zone itself, and its writer can write the whole zone unless the server limits it to those names. The zone of your domain is yours to make, also with `dns.infra.parent`. An app zone with a `parent` is refused: make the zone, and remove its `parent`. |
| `writer-grants` | A `dns.writers` entry for that provider is refused: grant its identity the zones by hand.                                                                                                                                                                                                                                                                    |

`autark8s cluster sync <cluster> --check`, which the `cluster-files` check runs, refuses what has no fallback. It asks the drivers without their credentials, so the drivers must be installed where the check runs.

## `DNS_DOMAIN` and `ACME_EMAIL`

You don't set these. `autark8s cluster sync` writes `DNS_DOMAIN`, `ACME_EMAIL` and `CLUSTER_ISSUER` into each cluster's `kubernetes/<cluster>/cluster-vars.yaml`, and Flux fills them into the manifests and into your own layer too.

- **`DNS_DOMAIN`** (from `dns.infra.zone`) builds the names Grafana and Radar answer on, `grafana.<cluster>.<DNS_DOMAIN>` and `radar.<cluster>.<DNS_DOMAIN>`. Sync makes their records and certificates only with `dns.infra.provider`.
- **`ACME_EMAIL`** (when `certificates.issuers.letsencrypt-dns01.acme.email` is set) is the address the ACME server writes to about `letsencrypt-dns01`'s account, for manifests that use `${ACME_EMAIL}`. Rendered `ClusterIssuer`s hold each issuer's `email` directly.
- **`CLUSTER_ISSUER`** comes from `certificates.default_issuer` or the sole entry in `certificates.issuers` in the cluster topology. Sync omits it otherwise. Keep this key out of `kubernetes/settings/*-vars.yaml`: `check` refuses it there. Run `autark8s check` to catch a missing choice or a certificate pointing to an unavailable issuer.

The address of an ingest that is a cluster of the project, `https://<cluster>.<dns.infra.zone>`, comes from `dns.infra.zone` too, unless `observability.ingest` gives it a `url` ([Project settings](settings.md#observabilityingest)).

A new project has no `kubernetes/settings/dns-vars.yaml`; `check` and `sync` refuse one that sets `DNS_DOMAIN`, `ACME_EMAIL` or `CLUSTER_ISSUER`, and say which lines to remove.
