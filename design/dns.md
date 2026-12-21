# DNS

How `autark8s cluster sync` makes a cluster's DNS, and what it puts in the cluster so its apps get names and certificates. For people who change that machinery. What a project states and does is in [DNS](../docs/project/dns.md), which holds what sync changes and leaves behind.

Each statement is a rule, a choice or a sample ([the kinds](README.md#three-kinds-of-statement)). A rule names what enforces it.

## 1. The model

- **Choice: the project states, sync makes.** `dns` in `autark8s.yaml` and in a cluster's topology file says which zones a cluster has and which provider holds each. `cluster sync` reads what the providers hold and brings it in line.
- **Choice: a provider is a driver.** A driver is the program `autark8s-dns-<driver>`, which the CLI runs once for each [ADI](../adi/README.md) call, with the request on stdin. The CLI decrypts `dns.providers.<name>.credentials` into memory and gives them to the driver the same way. Nothing in sync names a cloud.
- **Rule: the DNS is made before the files** are written and OpenTofu's plan applied. `--check` and `--files-only` make no DNS (`cli/autark8s/cmd/cluster/sync.go`).

## 2. Markers

A marker says which owner a record is for. Sync changes or deletes only records that a marker of the same owner names. Source: `cli/internal/dns/markers.go`.

- **Choice: a marker is a TXT set beside its record,** in the same zone, so it travels with the zone and needs no store of its own. Its name is `_autark8s-<type>-<first label>.<rest>`, such as `_autark8s-a-k8s.ci.infra.example.com`. Its value is `heritage=autark8s,cluster=<cluster>`, or `heritage=autark8s,project` for what the project's zones need, such as an app zone's delegation. A zone sync made holds `_autark8s-zone.<zone>`.
- **Rule: a marked name's first label is at most 48 characters,** so that the marker's own label stays within 63 (`markerName`).
- **Rule: a marker is created before its record and deleted after it,** each in its own call, so a run that stops halfway leaves nothing the next run can't finish (`Plan.Apply`).
- **Rule: a marker claims its name** even when its record is gone. Another owner's marker stops the run; the way out is deleting the marker (`diff`).

## 3. How sync decides

Rule, enforced by `diff` in `cli/internal/dns/plan.go`. For each wanted record, against what the zone holds:

| The zone holds                                       | Sync                                                         |
| ---------------------------------------------------- | ------------------------------------------------------------ |
| Nothing                                              | Writes the record and its marker.                            |
| The record with other values, and the owner's marker | Changes it.                                                  |
| The record with other values and no marker           | Stops the run before anything changes.                       |
| The record with the wanted values and no marker      | Writes the marker: the record is the cluster's from then on. |
| A marker of another owner                            | Stops the run.                                               |
| A CNAME on the name                                  | Stops the run.                                               |

- **Apply order, zone by zone:** the zone, its records, its delegation in the parent, its grant; then the deletes (`Plan.Apply`). A name resolves only once it is delegated, so the delegation comes after the records.
- **A delegation** is an NS set in the parent that holds the new zone's name servers.
- **A plan that deletes a DNS resource is refused** on every cluster: any `azurerm_dns_*`, `aws_route53_*` or `google_dns_*` resource, and an Azure role assignment scoped to a DNS zone (`cli/internal/tofu/dns.go`, `refuseDNSDeletion` in `sync.go`).

## 4. Taking a cluster off `dns.tf`

`dns.infra.zone` also names the platform's own domain and `dns.acme_email` its ACME address: sync writes them into each cluster's `cluster-vars.yaml` as `DNS_DOMAIN` and `ACME_EMAIL` (`cli/internal/entail`), whether or not the project states a provider. A zone with no provider moves nothing at any provider and takes nothing over: a `dns.tf` in the root stays, and the dry run names it as the maker of the API record.

A `dns.tf` in the cluster's OpenTofu root, once `autark8s.yaml` states `dns.infra.provider`, is taken over in one run (`cli/autark8s/cmd/cluster/takeover.go`):

1. A record it made that exists unmarked with the wanted values is marked (section 3).
2. Each resource it declares leaves the OpenTofu state with `tofu state rm`, printed with its provider ID for `tofu import`, and `dns.tf` is deleted.
3. The run writes the files and ends, with no OpenTofu plan; the next sync plans as any sync does.

Another file of the root that uses what `dns.tf` declares stops the run. The steps are in [Move a cluster off dns.tf](../docs/runbooks/move-a-cluster-off-dns-tf.md).

## 5. What the cluster runs

Rule: a provider gets the following only once the cluster has its writer's credentials in `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`; the dry run names the file it lacks (`cli/internal/entail/dns.go`).

- **An external-dns for each provider,** `external-dns-<provider>`. Its pod runs two sidecars: the bridge's webhook (`adi-bridge webhook --provider=<p>`), and the provider's driver, which the bridge calls over a socket.
- **A zone under another provider's zone** is left out of the upper provider's external-dns, which writes only the names its own zone holds. Sync refuses a zone between two zones of another provider, and one name held at two providers.
- **The bridge's Deployment,** in the namespace `external-dns`, serves RFC 2136 updates for cert-manager's solver, with one driver sidecar for each provider ([the bridge](../adi/README.md#the-bridge)).
- **The driver's image** is `ghcr.io/a-h-i/autark8s/adi-driver-<driver>`, tagged with the installed driver's version. `dns.providers.<name>.image` replaces the repository: a driver of your own needs it, a built-in one can use it for a mirror. The driver runs as `/usr/local/bin/autark8s-dns-<driver>` in it, and serves its socket in a folder only it and the bridge mount.
- **The TSIG keys,** one per provider, in the Secret `adi-bridge-tsig`, which `controllers/adi-bridge-tsig.sops.yaml` and `configs/adi-bridge-tsig.sops.yaml` both hold. The issuer's solver signs its updates to the bridge with them. Adding a provider adds its key to both; a key one file lacks is copied from the other.
- **The generated files** are in `controllers/generated/` and `configs/generated/`, and listed in the cluster's own `kustomization.yaml` of each folder. Rule: once the cluster has a writer file, a cluster whose own files list external-dns, the bridge or the issuer with a provider of their own is refused, because the two would write the same names (`refuseOwnDNS` in `cli/internal/entail/dns.go`).

## 6. External-dns's ownership records

A record the platform's external-dns component made has a TXT set whose value names `<cluster>` as its owner. The bridge's external-dns owns a record by the TXT `_<type>-owner.<name>` with the owner `<cluster>-<provider>`, and doesn't update or delete the old ones until they are handed over by hand, as the runbook's step says.

- **Rule: sync writes and deletes no ownership record.** In each zone the bridge serves for the cluster, it notes the old ones (`cli/internal/dns/ownership.go`).
- **Records in the parent zone** are not moved into a zone sync makes.

## 7. When a driver lacks a capability

A driver declares what it can do beyond writing records into a zone that exists: `zones` (making zones), `writer-grants` (granting an identity the zones), `atomic-batch`. Sync asks it first, and the dry run says what it does in place of what is missing. What it means for the project is in [DNS](../docs/project/dns.md#when-a-driver-lacks-a-capability).

Without `zones`, a cluster's names are under `<cluster>.<dns.infra.zone>` in the infra zone itself. A zone `<cluster>.<dns.infra.zone>` at the server, or a delegation of it, would hide those names, so sync refuses either; a server that won't say whether it holds one gets a note.
