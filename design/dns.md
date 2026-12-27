# DNS

How `autark8s cluster sync` makes a cluster's DNS, and what it puts in the cluster so its apps get names and certificates. For people who change that machinery. What a project states and does is in [DNS](../docs/project/dns.md), which holds what sync changes and leaves behind.

Each statement is a rule, a choice or a sample ([the kinds](README.md#three-kinds-of-statement)). A rule names what enforces it.

## 1. The model

- **Choice: the project states, sync makes.** `dns` in `autark8s.yaml` and in a cluster's topology file says which zones a cluster has and which provider holds each. `cluster sync` reads what the providers hold and brings it in line.
- **Choice: a provider is a driver.** A driver is the program `autark8s-dns-<driver>`, which the CLI runs once for each [ADI](../adi/README.md) call, with the request on stdin. The CLI decrypts `dns.providers.<name>.credentials` into memory and gives them to the driver the same way. Nothing in sync names a cloud.
- **Rule: the DNS is made before the files** are written and OpenTofu's plan applied. `--check` and `--files-only` make no DNS (`cli/autark8s/cmd/cluster/sync.go`). The order is the reason: `cluster bootstrap` reaches the API by its name, so the zone, its records and its delegation exist first.
- **Choice: zones belong to the project, not to a cluster.** Clusters share an app zone or its parent, and a cluster autark8s doesn't run may serve it. Sync never deletes a zone or an app zone's delegation, and never revokes a grant; a cluster that goes leaves its zones and rights behind, as [DNS](../docs/project/dns.md#what-sync-makes-and-leaves-behind) says. Each cluster gets its own writer on a shared zone, and external-dns's owner ID `<cluster>-<provider>` keeps their records apart.
- **Choice: a driver is a thin layer over a provider's API.** It knows nothing of markers, owners or clusters; the CLI decides what is autark8s's and passes credentials on stdin, never in arguments. A driver that is not in the cluster is run by exec; one in the cluster serves gRPC, so the bridge reuses its cloud login across calls ([the bridge](../adi/README.md#the-bridge)).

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

`dns.infra.zone` also names the platform's own domain and `certificates.issuers.letsencrypt-dns01.acme.email` its legacy `ACME_EMAIL` variable: sync writes `DNS_DOMAIN` and (when set) `ACME_EMAIL` into each cluster's `cluster-vars.yaml` (`cli/internal/entail`), whether or not the project states a provider.

- **Choice: the domain is stated once.** With stated `dns`, sync already knows it, and a second hand-set copy can only disagree. The variable keeps the name `DNS_DOMAIN` because adopters' own manifests name it, and it is in `cluster-vars.yaml` because every layer, a project's own included, substitutes from that file.
- **Rule: a project with a cluster states `dns.infra.zone`; a legacy `v0.1` cluster listing `configs/letsencrypt-dns01` states `certificates.issuers.letsencrypt-dns01.acme.email` with Let's Encrypt's production server; a `dns-vars.yaml` that sets `DNS_DOMAIN` or `ACME_EMAIL` is refused.** `check` and sync give each refusal with the line to add or remove (`entail.For`). The platform's layers substitute from `dns-vars` after `cluster-vars`, so a leftover would silently win; a refusal is one rule where a fallback is two sources and an order.
- **`AWS_REGION` stays in a v0.1 project's `dns-vars.yaml`** until v0.3.0, because only v0.1's manifests read it. A project from `autark8s init` has no such file.
- **The takeover starts only when `dns.infra.provider` is stated.** An infra zone at a provider with no driver keeps its `dns.tf`, and taking it off would leave the API record to nobody; an app zone at a provider is not enough. A zone with no provider moves nothing at any provider and takes nothing over: a `dns.tf` in the root stays, and the dry run names it as the maker of the API record.

A `dns.tf` in the cluster's OpenTofu root, once `autark8s.yaml` states `dns.infra.provider`, is taken over in one run (`cli/autark8s/cmd/cluster/takeover.go`):

1. A record it made that exists unmarked with the wanted values is marked (section 3).
2. Each resource and data source it declares leaves the OpenTofu state with `tofu state rm`, a resource printed with its provider ID for `tofu import`.
3. The `aws` and `azurerm` providers, as v0.1 wrote them, leave the root's `versions.tf` and lock when nothing else uses them, and `dns.tf` is deleted.
4. The run writes the files and ends, with no OpenTofu plan; the next sync plans as any sync does.

Another file of the root that uses what `dns.tf` declares stops the run, as does a `moved` block whose `from` the state still holds: apply the move first, with `autark8s cluster tofu <cluster> -- apply`. So does a resource in the state that `dns.tf` doesn't declare and whose provider goes with it. The steps are in [Move a cluster off dns.tf](../docs/runbooks/move-a-cluster-off-dns-tf.md).

- **Choice: sync does the takeover, one cluster at a time, and `autark8s update` has no part in it.** Update only moves files, and a project keeps its `dns.tf` until it states DNS. Rejected: update writing `removed` blocks for sync to apply: two files that must never part, and a `removed` block makes OpenTofu configure the provider and reach for its credentials ([research](research/opentofu-providers.md#forgetting-resources)).
- **Choice: adopt first, then `tofu state rm`, then take out the providers, then delete `dns.tf`.** A record that differs or a zone a driver can't see stops the run with the state untouched. A run cut after the `state rm` leaves a `dns.tf` with nothing in the state, which a plan tries to make and the provider refuses; the other order would plan a destroy. `dns.tf` goes last because it is what tells sync there is something to do, so a run stopped at any point is finished by running it again.
- **Choice: one rule says which provider is unused, for sync and for `autark8s update`** (`cli/internal/tofu/providers.go`). Update takes them out of a root whose `dns.tf` is gone already.
- **Choice: sync stops before a resource loses its provider,** when `dns.tf` alone configures it or no file would name it any more: with such a resource in the state, OpenTofu's plan would fail or lack the provider's settings. The adopter decides whether it stays managed. Rejected: keeping the provider's version, which leaves it without its configuration.
- **Choice: `dns.tf`'s data sources leave the state with its resources.** `tofu init` takes providers from the state too, and locks the newest version of one that `versions.tf` doesn't state ([research](research/opentofu-providers.md#forgetting-resources)). A data source no file declares doesn't stop sync, since a plan drops it without its provider. Update reads no state, so it can tell neither.
- **Choice: the takeover run ends after it writes the files,** with no OpenTofu plan. The next sync plans as any sync does. Rejected: a second plan after the `state rm`, compared with the dry run: it was where review kept finding faults, for the price of one more command once per cluster.
- **Choice: a zone taken over gets no `_autark8s-zone` marker,** because autark8s didn't make it, and sync notes that on each run.
- **Choice: nothing moves a cluster's names from a parent zone into its own zone.** The goal is who manages DNS, not where names live, and another writer owns the parent while sync would copy. A cluster whose names sat in the parent loses them until the bridge's external-dns makes them in the new zone.
- **Choice: the v0.1 DNS manifests stay through v0.2 and are deleted in v0.3.0.** The runbook moves one cluster at a time, which needs a release that holds both ways, and a patch release holds nothing breaking. `cluster component add` refuses the four DNS components (`cli/internal/component/removed.go`); a cluster that lists them keeps working, and `autark8s update` changes none of its files. `fixture-projects/forgejo` keeps them until v0.3.0, as the only thing that still builds those manifests.
- **Choice: stating `dns` is the switch, and no component stands for it.** A component beside stated `dns` would be two statements that must agree. There is no check for "states `dns`, has no writer file": a cluster that serves nothing outside rightly has no writer, and a check could not tell it from a forgotten file. Sync's note stays.

## 5. What the cluster runs

Rule: a provider gets the following only once the cluster has its writer's credentials in `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`; the dry run names the file it lacks (`cli/internal/entail/dns.go`).

- **An external-dns for each provider,** `external-dns-<provider>`. Its pod runs two sidecars: the bridge's webhook (`adi-bridge webhook --provider=<p>`), using only `ConfigMap/adi-bridge` (`bridge.yaml`) and `Secret/dns-<provider>` besides the socket, and the provider's driver, which the bridge calls over that socket. The driver mounts an empty folder where the pod's ServiceAccount token would be, so it holds no token.
- **A zone under another provider's zone** is left out of the upper provider's external-dns, which writes only the names its own zone holds. Sync refuses a zone between two zones of another provider, and one name held at two providers.
- **The DNS-01 solver path runs only when the cluster writes DNS and the project declares an issuer.** `external-dns` does not use the standalone bridge Deployment, TSIG Secrets, or `configs/generated/`. When `certificates` is omitted, sync leaves out the `controllers/adi-bridge` entry from `controllers/generated/kustomization.yaml`, the `configs/letsencrypt-dns01/provider/adi` component from `configs/generated/kustomization.yaml`, `adi-bridge-patch.yaml`, new TSIG files, and `clusterissuers.yaml`, and keeps `configs/generated/kustomization.yaml` empty (`resources: []`) while `configs/kustomization.yaml` lists `generated`.
- **The bridge's Deployment,** in the namespace `external-dns` (when the cluster writes DNS and declares an issuer), serves RFC 2136 updates for cert-manager's solvers, with one driver sidecar for each provider ([the bridge](../adi/README.md#the-bridge)). It accepts only single TXT records at `_acme-challenge.` names, and refuses any other name in the zone (`REFUSED`; `update` in `adi/bridge/dnsserver.go`).
- **Choice: top-level `certificates.issuers.<name>` separates issuer name from mechanism.** Each key becomes `ClusterIssuer.metadata.name` (with `selfsigned` reserved for `configs/selfsigned-issuer`), and the body names `acme` (`server`, optional `email` and `ca_roots`, `challenge: dns01`). _Rejected:_ `dns.acme_server` (misplaces a certificate issuer under `dns:` and limits a project to one server) and keying by mechanism (`acme-dns01`).
- **Choice: optional `acme.ca_roots` array per issuer, sharing `trust.roots` validation.** `ca_roots` lists unique project-relative PEM root files, validated by `#/$defs/rootFiles` (`project.schema.json`), `cli/internal/check/home/check.d/trust-roots.sh` (with `explode(.)` for YAML alias expansion, reporting missing files per field and existing-file problems once per unique path), and `cli/internal/trustroots.Bundle` (called by `project.ReadCertificates` after `parseCertificates`, returning errors unwrapped in sorted issuer order). `entail.RenderClusterIssuers` base64-encodes `ACMEIssuer.CABundle` into `spec.acme.caBundle` (containing only `[A-Za-z0-9+/=]`, so Flux `postBuild` variable substitution cannot alter it) and omits `caBundle` when `ca_roots` is unset. _Rejected:_ auto-copying `trust.roots` onto every issuer (cert-manager v1.22.0 builds `x509.NewCertPool()` instead of system roots when `caBundle` is set, breaking public issuers on hybrid projects); a `trust_roots: true` boolean (forces distributing an ACME server's CA to every host, node, and pod namespace); a single-path `ca_bundle` string (blocks multi-file rotation and `*roots` alias reuse); an `include_public` flag (weakens pinning of a single internal ACME server URL and churns git-tracked manifests on public root updates); mounting `autark8s-trust-roots` into `cert-manager` (deadlocks bootstrap because `trust-manager` `dependsOn: cert-manager`).
- **Choice: render full `ClusterIssuer` manifests in `configs/generated/clusterissuers.yaml`** (with `configs/letsencrypt-dns01/provider/adi` for the `cert-manager-to-adi-bridge` egress policy; `cert-manager` already allows egress to `world`). Each declared issuer in `certificates.issuers` becomes one `ClusterIssuer/<name>` in sorted name order, with `privateKeySecretRef.name: <name>-account`, `email` left out when unset, `caBundle` left out when `ca_roots` is unset, and inline RFC 2136 solvers for the cluster's written providers. _Rejected:_ Kustomize-patching `kubernetes/configs/letsencrypt-dns01` (Kustomize cannot instantiate one base under multiple names without a generated subfolder per issuer). `cluster sync` removes any legacy `configs/generated/clusterissuer-patch.yaml`. `autark8s update` migrates it without needing DNS driver binaries, only when `certificates.issuers` is declared.
- **The driver's image** is `ghcr.io/a-h-i/autark8s/adi-driver-<driver>`, tagged with the installed driver's version. `dns.providers.<name>.image` replaces the repository: a driver of your own needs it, a built-in one can use it for a mirror. The driver runs as `/usr/local/bin/autark8s-dns-<driver>` in it, and serves its socket in a folder only it and the bridge mount.
- **The TSIG keys** (when the cluster writes DNS and declares an issuer), one per provider, in the Secret `adi-bridge-tsig`, which `controllers/adi-bridge-tsig.sops.yaml` and `configs/adi-bridge-tsig.sops.yaml` both hold. The issuers' solvers sign their updates to the bridge with them. Adding a provider adds its key to both; a key one file lacks is copied from the other.
- **The generated files** are in `controllers/generated/` and `configs/generated/`, and listed in the cluster's own `kustomization.yaml` of each folder. Rule: once the cluster has a writer file, a cluster whose own files list `external-dns` or its provider component (or, when the project also declares an issuer, `controllers/adi-bridge`, `configs/letsencrypt-dns01`, or its provider component) is refused, because the two would write the same names (`refuseOwnDNS` in `cli/internal/entail/dns.go`).

## 6. External-dns's ownership records

A record the platform's external-dns component made has a TXT set whose value names `<cluster>` as its owner. The bridge's external-dns owns a record by the TXT `_<type>-owner.<name>` with the owner `<cluster>-<provider>`, and doesn't update or delete the old ones until they are handed over by hand, as the runbook's step says.

- **Rule: sync writes and deletes no ownership record.** In each zone the bridge serves for the cluster, it notes the old ones, counted by the owner in the label and with no reading of their names (`cli/internal/dns/ownership.go`). Deleting the old ones for the operator was tried and removed: an absent record can't show which name form v0.1's external-dns used, and the delete took live ownership records under a wildcard replacement or a prefix of the adopter's own.
- **Choice: the bridge's names are fixed from the first install:** `txtPrefix: _%{record_type}-owner.`, the wildcard word `_wildcard` and the owner `<cluster>-<provider>`, rendered by the CLI (`cli/internal/entail/ownership.go`) with no setting for another. An underscore is in no app's host name, so in a zone others write too an ownership record can't take a real name; ADI refuses a star that is not a name's first label. A change of any of them leaves every record without an owner. v0.1's external-dns writes `<type>-<name>` with no prefix ([research](research/external-dns.md#what-v01s-external-dns-writes)).
- **Records in the parent zone** are not moved into a zone sync makes.

## 7. When a driver lacks a capability

A driver declares what it can do beyond writing records into a zone that exists: `zones` (making zones), `writer-grants` (granting an identity the zones), `atomic-batch`. Sync asks it first, and the dry run says what it does in place of what is missing. What it means for the project is in [DNS](../docs/project/dns.md#when-a-driver-lacks-a-capability). The platform runs on the required core alone, records in a zone that exists, and `check` and the dry run refuse a topology that needs a capability the driver lacks and has no fallback.

The schema also holds a `writers` group, which makes an identity and returns its credential. Sync calls none of it and no driver implements it: the operator makes the identity and its credential file, and sync only grants, with `writer-grants`.

Without `zones`, a cluster's names are under `<cluster>.<dns.infra.zone>` in the infra zone itself. A zone `<cluster>.<dns.infra.zone>` at the server, or a delegation of it, would hide those names, so sync refuses either; a server that won't say whether it holds one gets a note.
