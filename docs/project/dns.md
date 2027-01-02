# `dns/`: a project's DNS

Names and certificates for your clusters in your own zones, for the person who runs the project. How `autark8s cluster sync` makes the DNS is in [DNS](../../design/dns.md).

| You want to                                   | Go to                                                                   |
| --------------------------------------------- | ----------------------------------------------------------------------- |
| Start from a project with no DNS              | [Give a cluster DNS](#give-a-cluster-dns)                               |
| Add a DNS provider, or rotate its credentials | [The drivers and their credentials](#the-drivers-and-their-credentials) |
| Give a cluster its writer, or rotate it       | [The cluster's writer](#the-clusters-writer)                            |
| Give a cluster's apps names in a zone         | [An app zone for a cluster](#an-app-zone-for-a-cluster)                 |
| See what is there                             | [See what is there](#see-what-is-there)                                 |
| Stop using a zone or a writer                 | [Take a zone or a writer out](#take-a-zone-or-a-writer-out)             |

In a terminal, a `dns` or `cluster dns` command that changes something asks for what is missing, shows what it would write, and asks. Without one, give every value as a flag and add `--apply`, or it only shows.

## Give a cluster DNS

Here: domain `infra.example.com`, cluster `ci`, app zone `apps.example.com`.

1. **Add your provider and your domain:** `autark8s dns provider add main --driver route53` ([more](#the-drivers-and-their-credentials)).
2. **Put your address** in `certificates.issuers.letsencrypt-dns01.acme.email` in `autark8s.yaml`.
3. **Add the cluster,** with its host, worker and state backend: [Create a cluster](../runbooks/create-a-cluster.md), sections 1 and 2. Its `api_hostname` is below `ci.infra.example.com`. Skip this for a cluster that runs.
4. **Give it its app zone and writer:** `autark8s cluster dns add ci apps.example.com` ([more](#an-app-zone-for-a-cluster)). A cluster with no app zone takes `autark8s cluster dns writer add ci main` instead.
5. **Make the DNS:** `autark8s cluster sync ci` shows each change and asks; without a terminal, `--apply` makes them. Approving also applies the OpenTofu plan.
6. **Commit and push.** Flux applies the files. A new cluster then needs its [bootstrap](../runbooks/create-a-cluster.md#4-the-bootstrap).

Of these commands only `cluster sync` contacts the provider, for its preview too: a wrong project credential shows there, a wrong writer's in the logs of the cluster's `external-dns-<provider>`.

## The drivers and their credentials

```sh
autark8s dns provider add main --driver route53
```

- **It asks** for the driver's settings and credentials, which don't show as you type. While no provider serves your domain, it also asks whether this one does, the domain, and a zone above it if sync is to make the domain's zone.
- **It changes** the driver's pin in `mise.toml` and `mise.lock`, `dns/main.sops.yaml`, and `autark8s.yaml`.

The domain's zone must exist at the provider, delegated from its parent, unless you name the zone above it and the driver can make zones.

Without a terminal, the credentials come on stdin as one JSON or YAML mapping of the driver's names ([reference](#built-in-driver-reference)) to values:

```sh
<tool> | autark8s dns provider add main --driver route53 --setting region=eu-central-1 \
  --infra-zone infra.example.com --credentials - --apply
```

| You want to                               | Do                                                                                                                                                                |
| ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Give credentials from a file              | `--credentials <path>`. Keep the file outside the checkout, readable by you alone, and delete it once the command has written.                                    |
| Give a setting                            | `--setting key=value`, once for each. Never a credential: the shell keeps what you type.                                                                          |
| Have sync make your domain's zone         | `--infra-parent example.com`, a zone above it that exists at the provider.                                                                                        |
| Serve the stated domain from here         | `--set-infra`                                                                                                                                                     |
| Change the domain, its provider or parent | `autark8s dns infra set`, with `--zone`, `--provider` or `--parent`. A flag you leave out keeps its value ([details](#change-the-domain-its-provider-or-parent)). |
| Rotate credentials, change a setting      | Run the command again with every setting: it replaces the provider whole. Then sync the clusters it names.                                                        |
| Use a driver of your own                  | Pin and install it as `autark8s-dns-<driver>`, then `--driver <driver> --image <repository>`.                                                                     |

A file credential, such as Google's `credentials_json`, is asked for by path. A mapping takes its text:

```sh
jq -n --rawfile key key.json '{credentials_json: $key}' |
  autark8s dns provider add gcp --driver google --setting project_id=example-project --credentials - --apply
```

### Change the domain, its provider or parent

When you run `autark8s dns infra set`:

- `--provider` also moves an existing `dns.zones.<zone>.provider` entry for the domain.
- `--parent` adds a missing parent to `dns.zones` at the domain's provider (refused when the driver cannot make zones).
- Changing `--zone` while `observability.ingest` names a cluster (without `url`) moves the ingest address, and the command names the files whose passwords will be sent to the new address (never a password itself). If the new address uses another password or should not receive one, replace it with `sops edit` before pushing and before the next `autark8s host configure`.
- It writes no cluster files: run `autark8s cluster sync <cluster>` for each cluster it lists afterward. Hosts take the ingest address from the inventory and follow at their next `autark8s host configure`.

## The cluster's writer

A cluster writes records and answers certificate challenges as an identity of its own. Make it and its credential at the provider ([which rights](#the-rights-of-a-production-writer)), then:

```sh
autark8s cluster dns writer add ci main
```

- **It asks** for the identity that sync grants the zones to, such as an IAM user's ARN, and for its credentials. Leave the identity blank for a writer that has its rights already.
- **It changes** `kubernetes/ci/controllers/dns-main.sops.yaml`, encrypted, and `dns.writers.main` in `topology/clusters/ci.yaml`.
- **Then** run `autark8s cluster sync ci`, which grants the identity its zones and writes the files that follow. Commit and push.

Without a terminal:

```sh
<tool> | autark8s cluster dns writer add ci main --writer arn:aws:iam::123456789012:user/autark8s-ci \
  --credentials - --apply
```

| You want to                               | Do                                                                                                                                            |
| ----------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| Rotate the credentials                    | Run the command again, then commit and push. The identity stays. Run the sync first if the identity or the driver changed since the last one. |
| State or change the identity alone        | `--writer <identity>`                                                                                                                         |
| Try it with the project's own credentials | `--same-credentials`, as an admin. The cluster then has all the project's rights: not for production.                                         |

New credentials for another identity: run the sync before you push, so that the identity has its grant when the cluster gets them.

If the command fails while it writes, run it again with both `--writer` and the credentials: one of the two can be new and the other old. Then run the sync before you push.

## An app zone for a cluster

```sh
autark8s cluster dns add ci apps.example.com
```

- **It asks,** for a zone the project lacks, which provider serves it and which zone above it sync is to delegate it from; none if it exists already. For a cluster with no writer at that provider, it asks what [`writer add`](#the-clusters-writer) asks.
- **It changes** `dns.zones` in `autark8s.yaml` if the zone is new, then `dns.app_zones` of the cluster, with the writer's file if the cluster had none. If it stops between the two files, run it again.
- **Then** run `autark8s cluster sync ci`, which makes a zone that has a parent, grants the writer its zones and writes the files that follow. Commit and push.

Without a terminal, a cluster that has its writer needs no credentials:

```sh
autark8s cluster dns add ci apps.example.com --provider main --parent example.com --apply
```

A cluster with no writer yet also takes `--writer` and `--credentials`. `--provider` can be left out when the project has one provider.

| You want to                                       | Do                                                                                                         |
| ------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| Have sync make the zone and delegate it           | `--parent example.com`                                                                                     |
| Use a zone at another provider                    | [Add the provider](#the-drivers-and-their-credentials), then `--provider <name>`. It takes a writer there. |
| State a zone before any cluster uses it           | `autark8s dns zone add apps.example.com --provider main`, with `--parent` if sync is to make it.           |
| Delegate a zone from a parent at another provider | Add the parent first: `autark8s dns zone add example.com --provider <its provider>`.                       |

## See what is there

These decrypt nothing, reach no provider, install nothing and change nothing. `dns provider list` asks each installed driver what it can do; if a driver isn't installed or can't be asked, it prints a warning and shows `-`.

| Command                                      | Shows                                                                  |
| -------------------------------------------- | ---------------------------------------------------------------------- |
| `autark8s dns provider list`                 | Each provider, its driver, what the driver can do and its zones' count |
| `autark8s dns zone list`                     | Your domain and each zone, with its provider, parent and who uses it   |
| `autark8s cluster dns list [cluster]`        | Each zone a cluster writes, with the writer's file and identity        |
| `autark8s cluster dns writer list [cluster]` | Each cluster's writers, and the command that makes a missing one       |

## Take a zone or a writer out

| You want to                        | Do                                                |
| ---------------------------------- | ------------------------------------------------- |
| Stop a cluster writing an app zone | `autark8s cluster dns remove ci apps.example.com` |
| Take a cluster's writer out        | `autark8s cluster dns writer remove ci main`      |
| Take a zone out of the project     | `autark8s dns zone remove apps.example.com`       |

- **No command deletes anything at a provider.** Each names what stays there: remove and revoke it yourself.
- **After a cluster's change,** run `autark8s cluster sync ci`, then commit and push. The sync names the zones whose external-dns and certificates stop, and asks. Their records stay as they are.
- **A cluster's last zone at a provider,** once removed, leaves only the writer's credentials file: give `--writer` again to use the provider again.
- **Removing a writer a cluster still uses** stops its external-dns and certificates for those zones. Don't push between the command and the sync: Flux can't build the cluster's controllers then, and applies no change to them until you push what the sync writes.
- **To take a provider out,** once no zone or cluster uses it, delete by hand `dns.providers.<name>`, `dns.infra.provider` if it names it, and `dns/<name>.sops.yaml`.
- **Then its driver's pin,** if no other provider has that driver: delete `autark8s-dns-<driver>` from `[tools]` and `[tool_alias]` in `mise.toml`, and run `mise lock`, which drops it from `mise.lock`.

## A provider by hand

`dns provider add` needs a driver that speaks ADI 1.2: the built-in ones from 0.3, `rfc2136` from 0.2, and every version of `cloudflare` and `hetzner`. For another one, state the provider in [`autark8s.yaml`](#autark8syaml) and pin its driver in `mise.toml`:

```toml
[tool_alias]
autark8s-dns-route53 = "github:a-h-i/autark8s"

[tools.autark8s-dns-route53]
version = "0.3"
version_prefix = "adi/drivers/route53/v"
matching_regex = "^autark8s-dns-route53-"
```

Run `mise lock` and `mise install`, then fill in this file with the `sops edit` command it prints:

```sh
autark8s secret new dns/main.sops.yaml access_key_id secret_access_key
```

## The writer by hand

For a driver that can't say which credentials it takes:

```sh
autark8s secret new --k8s-secret external-dns/dns-main kubernetes/ci/controllers/dns-main.sops.yaml access_key_id secret_access_key
```

Fill it in, state the identity in `dns.writers.main`, then run `autark8s cluster sync ci --apply`.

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

| Key                                | What                                                                                                                                                                                                                                                |
| ---------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `dns.infra.zone`                   | Your domain, stated once. Every project with a cluster states it.                                                                                                                                                                                   |
| `dns.infra.provider`               | The provider of the infra zones. Without it, the dry run prints the API's record for you to make, and sync makes no record or certificate for a name under `<cluster>.<dns.infra.zone>`, Grafana's and Radar's included.                            |
| `dns.infra.parent`                 | Optional. The zone of `dns.zones` above your domain that sync delegates it from, at that zone's provider. If `dns.zones` also gives your domain a `parent`, both must be the same.                                                                  |
| `certificates.issuers.<name>.acme` | A named ACME DNS-01 issuer: `server`, optional `email` and `ca_roots`, `challenge: dns01` ([Settings](settings.md#certificatesissuers)).                                                                                                            |
| `dns.providers.<name>`             | One account at a DNS provider. Two accounts at one cloud are two providers. The name is lower-case letters, digits and dashes.                                                                                                                      |
| `dns.providers.<name>.driver`      | The [ADI](../../adi/README.md) driver, run as `autark8s-dns-<driver>`: `azure`, `cloudflare`, `google`, `hetzner`, `rfc2136`, `route53`, or one of your own.                                                                                        |
| `dns.providers.<name>.settings`    | The driver's [settings](#built-in-driver-reference).                                                                                                                                                                                                |
| `dns.providers.<name>.credentials` | The encrypted file of the driver's credentials, in `dns/`, which only the admins can decrypt.                                                                                                                                                       |
| `dns.providers.<name>.image`       | Required for a driver of your own, and a mirror's for a built-in one: the repository of the driver's image, without a tag. The image holds `/usr/local/bin/autark8s-dns-<driver>`; sync tags it with the installed driver's version, without a `v`. |
| `dns.zones.<zone>`                 | An app zone, which clusters name in `dns.app_zones`: its `provider`, and its `parent` when sync makes it. A parent is a zone of `dns.zones` above it. A zone is at one provider: an entry for your domain names `dns.infra.provider`.               |

## The cluster's file

In `topology/clusters/<cluster>.yaml`:

```yaml
dns:
  app_zones: [apps.example.com] # names from autark8s.yaml's dns.zones
  writers:
    main: arn:aws:iam::123456789012:user/autark8s-ci # the identity sync grants the zones to
certificates:
  issuers: [letsencrypt-dns01] # from autark8s.yaml's certificates.issuers, or selfsigned
```

An issuer added to the project later reaches a cluster only once its file lists it: `autark8s cluster issuer add <cluster> <issuer>`, then a sync. `autark8s cluster issuer list` shows what each cluster lists, its default, and why an issuer waits.

## What sync makes and leaves behind

For a cluster `ci`, with `dns.infra.zone: infra.example.com`:

- **The infra zone** `ci.infra.example.com`, delegated from `infra.example.com`. It holds the record of `api_hostname`: the public address of each host that runs a control plane.
- **Your domain's zone,** when `dns.infra.parent` is set and the driver can make zones: made by the first sync, delegated from the parent, and kept like an app zone.
  - Sync marks a delegation it finds with the zone's name servers. It stops at an unmarked one with others, and moves one that has the project's marker.
  - In every other case the zone is yours to make, and sync stops before it changes anything while it is missing. An entry in `dns.zones` doesn't make sync create it.
  - Sync leaves a zone you made and its delegation alone, unless a cluster names it in `dns.app_zones` and `dns.zones` gives it a `parent`.
  - A writer gets no right to it unless it is also the cluster's app zone.
- **Each app zone** of the cluster. One with a `parent` is made by the first sync that needs it, and kept when the cluster goes. One without must exist: sync writes only its own records there, never its apex.
- **A grant** of each zone to the identity in `dns.writers`.

Sync marks each record it writes or adopts with a TXT record beside it, and changes or deletes only what its markers name.

- **A record it didn't make** with the values sync wants becomes the cluster's. With other values, sync stops before anything changes: change or delete it at the provider, or stop stating what needs it.
- **A name another cluster marked** stops it too, even when the record is gone: delete that `_autark8s-…` TXT marker to hand the name back.
- **A record the cluster no longer wants** is deleted. A zone never is, nor the delegation of an app zone or of your domain's zone, and no grant is revoked.
- **One that someone turned into an alias or the like** at the provider stays, and only its marker is deleted. Delete the record there if nothing uses it.
- **OpenTofu:** sync refuses a plan that deletes a DNS resource. Apply one you mean with `autark8s cluster tofu <cluster> -- apply`.

A `dns.tf` in a cluster's OpenTofu root can't be used with `dns.infra.provider`: sync refuses before it changes anything.

- **To keep `dns.tf`,** unset `dns.infra.provider`. App zones at a provider keep working.
- **To let sync make the DNS:**
  1. Remove `dns.tf`'s resources and data sources (`data.<type>.<name>`) from the state, each with `autark8s cluster tofu <cluster> -- state rm <address>`.
  2. Delete `tofu/clusters/<cluster>/dns.tf`.
  3. Remove any provider only `dns.tf` used from `versions.tf`, and [lock again](opentofu.md#providers).

> **Note:** From `v0.2`, `autark8s update` stops before `v0.3.0` when a cluster (1) lists the retired `v0.1` DNS entries, with or without `dns.tf`, or (2) has `dns.tf`, and the project sets `dns.infra.provider` or has `DNS_DOMAIN` or `ACME_EMAIL` in `kubernetes/settings/dns-vars.yaml`. On the last `v0.2` release, [move the cluster off `dns.tf`](https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/) first. A `dns.tf` without `dns.infra.provider` can stay once those two settings are in `autark8s.yaml`.

## The cluster's records and certificates

A cluster gets names and certificates once it has `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`.

### What sync writes for the writer

- **An external-dns for each provider with a writer file,** limited to the zones the cluster writes there, or to `<cluster>.<dns.infra.zone>` in a shared infra zone. It writes the Gateway's names.
- **A `ClusterIssuer` for each issuer in the cluster's `certificates.issuers`,** in `configs/generated/clusterissuers.yaml`. `selfsigned` renders with no writer file; an ACME issuer waits for one.
- **The ADI bridge,** when there is a writer file and an ACME issuer: it answers the DNS-01 challenges, with its TSIG key in `controllers/` and `configs/`. Adding a provider's key later needs your age key.
- **A provider the cluster stops writing to** loses its external-dns. Its records stay, marked `<cluster>-<provider>`, and so does its TSIG key: delete them at the provider, and the key with `sops edit`.

Sync and `autark8s check` refuse these entries of a cluster's `kustomization.yaml` files:

- `../../autark8s/configs/selfsigned-issuer`: remove it and run `autark8s cluster issuer add <cluster> selfsigned`, or run `autark8s update`.
- The `v0.1` `../../autark8s/controllers/external-dns`, `../../autark8s/configs/letsencrypt-dns01` and their `provider/*`: remove them and run `autark8s cluster sync <cluster> --files-only`.

Sync also refuses your own `../../autark8s/controllers/adi-bridge` once it makes the bridge.

## Zones at more than one provider

Each name is written only into the zone it belongs to: with `apps.example.com` at one provider and `eu.apps.example.com` at another, a name under `eu.apps.example.com` goes to the second alone. Sync refuses two layouts:

| Layout                                                                                                                                | Do instead                                                         |
| ------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| A zone between two of another provider: `example.com` and `eu.apps.example.com` at A, `apps.example.com` at B                         | Move `eu.apps.example.com` to B, or `apps.example.com` to A        |
| One name at two providers: an app zone equal to `<cluster>.<dns.infra.zone>` in a shared infra zone, or to `dns.infra.zone` elsewhere | Give the name to one provider: remove the other zone, or rename it |

## When a driver lacks a capability

| Missing         | What it means for you                                                                                                                                                                                                            |
| --------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `zones`         | You make every zone, your domain's included, and state no `parent`. A cluster gets no zone of its own: its names go into the infra zone, and [its writer holds rights on your whole domain](#the-rights-of-a-production-writer). |
| `writer-grants` | A `dns.writers` entry for the provider is refused: give the writer its rights at the provider.                                                                                                                                   |

`autark8s cluster sync <cluster> --check`, which the `cluster-files` check runs, refuses what has no fallback. It needs the drivers installed, and no credentials.

## `DNS_DOMAIN` and `ACME_EMAIL`

Sync writes them and `CLUSTER_ISSUER` into `kubernetes/<cluster>/cluster-vars.yaml`, and Flux fills them into the manifests and your own layer.

- **`DNS_DOMAIN`,** from `dns.infra.zone`, builds `grafana.<cluster>.<DNS_DOMAIN>` and `radar.<cluster>.<DNS_DOMAIN>`.
- **`ACME_EMAIL`,** from `certificates.issuers.letsencrypt-dns01.acme.email` when set.
- **`CLUSTER_ISSUER`,** from `certificates.default_issuer` in the cluster's file, or its only issuer.

`check` and `sync` refuse a `kubernetes/settings/dns-vars.yaml` that sets one of the three, and `check` refuses `CLUSTER_ISSUER` in any `kubernetes/settings/*-vars.yaml`. An ingest in one of the project's clusters is at `https://<cluster>.<dns.infra.zone>` unless [`observability.ingest`](settings.md#observabilityingest) gives a `url`.

## Built-in driver reference

<!-- tabs -->

**Route 53**

Driver: `route53`. Declares `zones`, `writer-grants` and `atomic-batch`.

| Key                       | In          | Meaning                                                                                  |
| ------------------------- | ----------- | ---------------------------------------------------------------------------------------- |
| `region`                  | settings    | Optional, `us-east-1` when omitted (picks the AWS partition and where a role is assumed) |
| `access_key_id`           | credentials | IAM user access key                                                                      |
| `secret_access_key`       | credentials | IAM user secret key                                                                      |
| `role_arn`                | credentials | Alternative to the access key: IAM role to assume                                        |
| `web_identity_token_file` | credentials | With `role_arn`: path to an OIDC token file the role trusts                              |

- **Project's permissions:** on every hosted zone, `route53:{ListHostedZonesByName,GetHostedZone,CreateHostedZone,DeleteHostedZone,ListResourceRecordSets,ChangeResourceRecordSets}`. For grants, also `iam:{ListUsers,GetUser,ListUserPolicies,GetUserPolicy,PutUserPolicy,DeleteUserPolicy}` on every user; `iam:GetAccountAuthorizationDetails` is optional and lists grants in fewer calls.
- **Writer identity:** an IAM user's full ARN. A role is refused: leave the identity out, and give the role its rights at AWS.

**Azure DNS**

Driver: `azure`. Declares `zones` and `writer-grants`.

| Key                    | In          | Meaning                                                                                 |
| ---------------------- | ----------- | --------------------------------------------------------------------------------------- |
| `subscription_id`      | settings    | Subscription holding the zones                                                          |
| `resource_group`       | settings    | Resource group holding the zones                                                        |
| `tenant_id`            | credentials | Service principal tenant ID                                                             |
| `client_id`            | credentials | Service principal application ID                                                        |
| `client_secret`        | credentials | Service principal client secret                                                         |
| `federated_token_file` | credentials | Alternative to `client_secret`: path to an OIDC token file the service principal trusts |

- **Project's permissions:** `DNS Zone Contributor` on the resource group; for grants, also a role able to assign roles there, such as `Role Based Access Control Administrator`.
- **Writer identity:** a service principal's object ID.

**Google Cloud DNS**

Driver: `google`. Declares `zones`, `writer-grants` and `atomic-batch`.

| Key                | In          | Meaning                                                                                              |
| ------------------ | ----------- | ---------------------------------------------------------------------------------------------------- |
| `project_id`       | settings    | GCP project holding the zones                                                                        |
| `credentials_json` | credentials | Service account key JSON, or `external_account` federation JSON with a file as its credential source |

- **Project's permissions:** `roles/dns.admin` on the project.
- **Writer identity:** a service account's email.

**Cloudflare**

Driver: `cloudflare`. Declares `atomic-batch`.

| Key         | In          | Meaning                                                     |
| ----------- | ----------- | ----------------------------------------------------------- |
| `api_token` | credentials | API token, a user's or an account's; not the global API key |

- **Token's permissions:** `Zone Read` and `DNS Edit`, on the zones it is for and no others. An account's token, which doesn't end with a person's access, suits a cluster.
- **Your domain:** `dns.infra.zone` is the Cloudflare zone itself, such as `example.com`. Add it at Cloudflare first.
- **The driver makes no zones:** Cloudflare takes a subdomain as a zone of its own only on Enterprise, and a whole domain's name servers are set once, by hand, at its registrar.
- **Writer identity:** none.

**Hetzner**

Use `autark8s dns provider add main --driver hetzner`. The driver declares no optional capabilities.

| Key         | In          | Meaning                                                         |
| ----------- | ----------- | --------------------------------------------------------------- |
| `api_token` | credentials | A Hetzner Cloud API token with Read & Write for the DNS project |

1. **Keep the zones in a separate Hetzner project.** A [Read & Write token](https://docs.hetzner.com/cloud/api/getting-started/generating-api-token/) can delete servers and volumes in its project. Even in an empty project it can create resources that cost money. Keep servers in another project.
2. **Create a primary zone** for your registered domain, such as `example.com`, and delegate it at the registrar to the assigned name servers. Set `dns.infra.zone` to that domain and leave out `dns.infra.parent`. [Hetzner](https://docs.hetzner.cloud/reference/cloud#tag/zones) does not host a subdomain as a zone. Cluster names go into the domain's zone.
3. **Make a separate token for sync and for each cluster** so you can revoke them separately. Give no writer identity. Every token can change or delete every zone in the project, redirect traffic and answer DNS challenges for certificates. Separate unrelated domains into different projects.

Give each record set a single writer. A concurrent edit can be overwritten. If a batch fails, some changes may already be in place. Retry the same request to finish the remaining changes. Lift change protection at Hetzner only for sets you want the driver to manage.

**RFC 2136**

Driver: `rfc2136`, for any server that takes TSIG-signed dynamic updates (BIND, Knot, PowerDNS, Technitium). Declares no capabilities: zones and keys are made on the server.

| Key              | In          | Meaning                                                                    |
| ---------------- | ----------- | -------------------------------------------------------------------------- |
| `server`         | settings    | Primary server's host name or IP, not a forwarding secondary               |
| `port`           | settings    | A number; `53` when omitted                                                |
| `tsig_key_name`  | credentials | TSIG key name on the server                                                |
| `tsig_secret`    | credentials | TSIG key secret (base64)                                                   |
| `tsig_algorithm` | credentials | `hmac-sha256`, `hmac-sha384` or `hmac-sha512` (`hmac-sha512` when omitted) |

- **Server setup:** allow the key zone transfer (AXFR) and dynamic update, both over TCP, and keep the clocks within 5 minutes.
- **Writer identity:** none.

<!-- /tabs -->

A credential that names a token file needs that file in the driver's container too, never under `/var/run/secrets/kubernetes.io/serviceaccount` ([credentials in a cluster](../../adi/README.md#its-drivers)).

## What the commands don't tell you

- **A Route 53 IAM user holds about 7 zones.** Each grant is an inline policy, and IAM allows a user 2,048 characters of them. Sync refuses the grant that doesn't fit. Give each cluster its own user. For more zones, give the writer no identity and attach a managed policy at AWS:
  - `route53:ListHostedZonesByName` on `*`;
  - `route53:ListResourceRecordSets` and `route53:ChangeResourceRecordSets` on `arn:aws:route53:::hostedzone/<id>` of the cluster's infra zone and each app zone.

  A writer that states an identity drops it with `cluster dns writer remove`, then `writer add` without `--writer`. Its old inline policies stay until you remove them.

- **A Google zone that existed before sync** needs `roles/dns.reader` on the project for the writer. With it the writer reads every zone of the project.

- **One writer for each name at Cloudflare.** Cloudflare can't make a change depend on what a record held, so of two changes to one name at the same moment the later one wins. Don't edit by hand, or with another tool, a name that a cluster writes.
- **A proxied Cloudflare record stays proxied,** with its comment and tags, when a cluster changes its address. Its TTL is always 300, and a change to another is refused. A record that a cluster adds is not proxied, unless the name already has a proxied address.
- **Don't mix proxied and DNS-only addresses on one Cloudflare name.** Cloudflare treats them all as proxied until the last proxied one goes, and the others then become public. A cluster's change that would do that is refused: proxy or delete the DNS-only ones first.
- **A record that a Cloudflare service locks,** such as Email Routing's, can't be changed by a cluster: change it in that service.
- **A Free zone at Cloudflare holds 200 records,** and 1,000 if it is older than September 2024. Each name a cluster writes takes two, one of them its ownership marker. When the zone is full, the error says so. Cloudflare counts some seconds late, so a deletion makes room only after a moment.
- **Cloudflare takes 1,200 API calls in 5 minutes** from one user, over all of their tokens, then refuses every call for 5 minutes. A cluster that shares a user with other tools shares that limit.

## The rights of a production writer

Give each cluster an identity and a credential of its own, with fewer rights than the project's where the provider allows it.

| Driver       | Give the writer                                                 | What it can then do                                                             |
| ------------ | --------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| `route53`    | Nothing: sync grants it each zone                               | Change the records of its zones, and see the names of every zone in the account |
| `azure`      | Nothing: sync assigns `DNS Zone Contributor` per zone           | Change its zones' records, **and delete those zones**                           |
| `cloudflare` | A token of its own, with `Zone Read` and `DNS Edit` on the zone | Change **every record of the whole domain**, other clusters' included           |
| `google`     | Nothing: sync grants it each zone                               | Change its zones' records; it can't delete a zone or change its policy          |
| `hetzner`    | A separate Read & Write token in a zones-only project           | Manage **all resources in that project**, including creating billable servers   |
| `rfc2136`    | A TSIG key of its own, with transfer and update                 | What the server's update policy allows: limit it                                |

**With a driver that can't make zones, the writer holds rights on your whole domain:** every cluster's records are in one zone. Limit each key in the server's update policy, such as BIND's `update-policy { grant <key> subdomain ci.infra.example.com ANY; };`, so that one cluster can't write another's names.

**A Cloudflare token can't be limited to some names of a zone:** whoever has one cluster's token can change the records of every cluster, and your website's and mail's if they are in that zone. Keep clusters that must not reach each other in domains of their own.
