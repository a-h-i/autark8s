# DNS

How `autark8s cluster sync` makes a cluster's DNS, and what it puts in the cluster so its apps get names and certificates. For people who change that machinery. What a project states and does is in [DNS](../docs/project/dns.md).

## 1. The model

- **The project states, sync makes.** `dns` in `autark8s.yaml` and in a cluster's topology file says which zones a cluster has and which provider holds each. `cluster sync` reads what the providers hold and brings it in line.
- **A provider is a driver.** A driver is the program `autark8s-dns-<driver>`, which speaks [ADI](../adi/README.md) to the CLI over a socket. The CLI decrypts `dns.providers.<name>.credentials` into memory and gives them to the driver on stdin. Nothing in sync names a cloud.
- **A cluster's DNS is made in two parts:** the DNS at the providers, then the files that make the cluster write its own names. `--check` and `--files-only` make no DNS.

## 2. Markers

A marker says which owner a record is for. Sync changes or deletes only records that a marker of the same owner names. Source: `cli/internal/dns/markers.go`.

- **A marker is a TXT set beside its record,** in the same zone: `_autark8s-<type>-<first label>.<rest>`, such as `_autark8s-a-k8s.ci.infra.example.com`. Its value is `heritage=autark8s,cluster=<cluster>`, or `heritage=autark8s,project` for what the project's zones need, such as an app zone's delegation. A zone sync made holds `_autark8s-zone.<zone>`.
- **A marked name's first label is at most 48 characters,** so that the marker's own label stays within 63.
- **A marker is created before its record and deleted after it,** each in its own call, so a run that stops halfway leaves nothing the next run can't finish.
- **A marker claims its name** even when its record is gone. Another owner's marker stops the run; the way out is deleting the marker.

## 3. How sync decides

For each wanted record, against what the zone holds (`cli/internal/dns/plan.go`, `diff`):

| The zone holds                                       | Sync                                                         |
| ---------------------------------------------------- | ------------------------------------------------------------ |
| Nothing                                              | Writes the record and its marker.                            |
| The record with other values, and the owner's marker | Changes it.                                                  |
| The record with other values and no marker           | Stops the run before anything changes.                       |
| The record with the wanted values and no marker      | Writes the marker: the record is the cluster's from then on. |
| A marker of another owner                            | Stops the run.                                               |
| A CNAME on the name                                  | Stops the run.                                               |

- **Deletes:** a record a marker of the cluster names that the cluster no longer wants is deleted with its marker. A zone is never deleted, and an app zone's delegation never.
- **Apply order, zone by zone:** the zone, its records, its delegation in the parent, its grant; then the deletes. A name resolves only once it is delegated, so the delegation comes after the records.
- **A zone without `parent`** is not made. Sync writes only its own records there, never its apex.
- **A zone with `parent`** is made by the first sync that needs it. Its delegation is an NS set in the parent that holds the new zone's name servers.
- **A plan that deletes DNS autark8s doesn't own is refused,** on every cluster. `autark8s cluster tofu <cluster> -- apply` applies one on purpose.

## 4. Taking a cluster off `dns.tf`

A `dns.tf` in the cluster's OpenTofu root, beside DNS that `autark8s.yaml` states, is taken over in one run:

1. A record it made that exists unmarked with the wanted values is marked (section 3).
2. Each resource it declares leaves the OpenTofu state with `tofu state rm`, printed with its provider ID for `tofu import`, and `dns.tf` is deleted. Nothing is changed or deleted at the provider.
3. The run writes the files and ends, with no OpenTofu plan; the next sync plans as any sync does.

Another file of the root that uses what `dns.tf` declares stops the run. The steps are in [Move a cluster off dns.tf](../docs/runbooks/move-a-cluster-off-dns-tf.md).

## 5. What the cluster runs

A provider gets the following once the cluster has its writer's credentials in `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml` (`cli/internal/entail/dns.go`). Until then the provider gets nothing, and the dry run names the file.

- **The ADI bridge,** in the namespace `external-dns`, with each provider's driver as a sidecar. It serves external-dns's webhook, one per provider, and RFC 2136 updates for cert-manager's solver, each turned into ADI calls to the provider's driver ([the bridge](../adi/README.md#the-bridge)).
- **The driver's image** is `ghcr.io/a-h-i/autark8s/adi-driver-<driver>`, tagged with the installed driver's version. `dns.providers.<name>.image` names another repository, which a driver of your own needs because the platform publishes no image of it. The driver runs as `/usr/local/bin/autark8s-dns-<driver>` in it, and serves its socket in a folder only it and the bridge mount.
- **An external-dns for each provider,** `external-dns-<provider>`, which writes through the bridge. It is limited to the zones the cluster writes at that provider, or to `<cluster>.<dns.infra.zone>` in an infra zone shared with other clusters, and marks its records with `<cluster>-<provider>`.
- **The issuer `letsencrypt-dns01`,** with a DNS-01 solver for each provider's zones, limited the same way, through the bridge.
- **The TSIG keys,** one per provider, in the Secret `adi-bridge-tsig`, which `controllers/adi-bridge-tsig.sops.yaml` and `configs/adi-bridge-tsig.sops.yaml` both hold. The solver signs its updates to the bridge with them. Sync creates the files encrypted the first time; adding a provider adds its key to both; a key one file lacks is copied from the other. Both of those need an age key.
- **The files are generated** into `controllers/generated/` and `configs/generated/`, and listed in the cluster's own `kustomization.yaml` of each folder, which sync keeps in step.
- **A cluster whose own files list external-dns, the bridge or the issuer with a provider of their own is refused:** the two would write the same names.
- **A provider the cluster stops writing to** loses its external-dns. Its records stay, marked `<cluster>-<provider>`, and its key stays in both TSIG files.

## 6. External-dns's ownership records

A cluster that ran the platform's external-dns component has records that external-dns owns, each with a TXT set `_<type>-owner.<name>`. The bridge's external-dns doesn't update or delete them until they are handed over by hand, as the runbook's step says.

- **Sync writes and deletes no ownership record.** In each zone the bridge serves for the cluster, it notes the ones the component wrote.
- **Records in the parent zone** are not moved into a zone sync makes.

## 7. When a driver lacks a capability

A driver declares what it can do beyond writing records into a zone that exists: `zones` (making zones), `writer-grants` (granting an identity the zones), `atomic-batch`. Sync asks it first, and the dry run says what it does in place of what is missing.

| Missing         | Sync                                                                                                                                                                                                                                                                                                                                                                                         |
| --------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `zones`         | The cluster gets no zone of its own, for good. Its records, its external-dns and its DNS-01 challenges use `dns.infra.zone`, under `<cluster>.<dns.infra.zone>`. A zone `<cluster>.<dns.infra.zone>` at the server, or a delegation of it, would hide those names, so sync refuses either; a server that won't say whether it holds one gets a note. An app zone with a `parent` is refused. |
| `writer-grants` | A cluster's `dns.writers` entry for that provider is refused.                                                                                                                                                                                                                                                                                                                                |

With no zone of its own, a cluster's writer can write the whole infra zone, as can anyone who reads the bridge's TSIG key, unless the server limits the writer to the cluster's names.

`autark8s cluster sync <cluster> --check`, which the `cluster-files` check runs, asks the drivers without their credentials and refuses what has no fallback.
