# Iteration 3: a cluster moves off `dns.tf`

Status: approved 2026-12-19, with Ahmed's answers (decisions below).

Serves [outline.md](../outline.md): "a project runs its clusters with no `dns.tf` and no zone was recreated", and its failure "a sync that recreates or deletes a zone it didn't make". Builds on iteration 2 (#760, #768), from `main` once #768 is merged.

Decisions in force: "Without the zones capability, a cluster lives in the parent zone for good", "Azure writer-grant: succeed without claiming", "The bridge's names" (`txtPrefix: _%{record_type}-owner.`, `_wildcard`, `txtOwnerId: <c>-<p>`), "A driver's sidecar image is a setting", "Iteration 2's names" (`dns.resolvers`, already moved by v0.2.0's update step `ClusterResolvers`).

## What a v0.1 project holds today

- **Two shapes of `dns.tf`.** The one v0.1's `cluster add` writes (Route 53 or Azure) declares a variable, a `sops_file`, a `provider` and the API's A record, in a zone that exists. An adopter's own, like apadua's, makes the cluster's zone `<c>.<infra>`, its NS delegation, the API record, app zones with their delegations (one parent in another resource group), and a role assignment per zone; its `locals` and a `data` zone sit there too, seven `moved` blocks brought the resources out of `module.cluster`, and `outputs.tf` names `azurerm_dns_a_record.api`.
- **The state holds every resource `dns.tf` declares.** None has `prevent_destroy`; apadua's infra zone has it, in its own `tofu/dns` root, which nothing here touches.
- **Deleting `dns.tf` destroys what it made.** Checked with OpenTofu 1.13.11 and `terraform_data`: config removed with no `removed` block plans a destroy. A `removed { from = …; lifecycle { destroy = false } }` plans "forget" for each instance, also for an address inside a module still declared (a `moved` never applied), and is accepted when its address is not in the state.
- **external-dns owns its records by TXT** with no prefix and `txtOwnerId: <c>` (v0.1's `controllers/external-dns`). The bridge's instance reads only `_<type>-owner.<name>` with owner `<c>-<p>`: without that record per name, it never updates or deletes what v0.1's served (spike 0: a prefix change orphans them).
- **2a refuses a wanted record that exists unmarked** (`dns/plan.go:269`): the API record and the delegations `dns.tf` made are exactly that.
- **`autark8s update` moves files only** and never touches a provider, a state or a cluster (`update/doc.go`, `docs/runbooks/update-a-project.md`). Its v0.2.0 steps already move the resolvers (`ClusterResolvers`). A step that stops leaves the version uncommitted for `--continue`.
- **`refuseOwnDNS` already refuses** v0.1's external-dns and DNS-01 entries beside the bridge (`entail/dns.go:445`); its message says to remove the writer file.
- **ADI lists only the grants a driver made** (`adi.proto:65-71`), so a zone granted by `dns.tf` shows a grant on every sync (`azure/grants.go:68,90`).

## Done when

- `autark8s update` to v0.2.0, offline, writes each cluster's `tofu/clusters/<c>/dns-removed.tf` and deletes its `dns.tf` in the version's commit, and stops naming any other file of the root that uses what `dns.tf` declared. Its notes tell the adopter to state DNS and run `cluster sync` per cluster.
- On a cluster whose project states `dns.infra`, the `cluster sync <c>` dry run shows the takeover: the records it marks as the cluster's, the ownership records it writes for external-dns, and the resources OpenTofu forgets. `--apply` does it; no zone is made where one exists, nothing is deleted at a provider, and the second run changes nothing.
- After it, the state holds none of `dns.tf`'s resources, and the zones keep their IDs and name servers.
- The bridge's external-dns updates and deletes the records v0.1's external-dns made.
- A `cluster sync` whose OpenTofu plan deletes a DNS resource stops before applying.
- `docs/` holds the runbook an adopter follows; the release notes say what changes.
- Proven live (below).

## How it works

**Update writes the files; sync takes over, one cluster at a time.** Update stays offline: it only moves files. The takeover needs drivers, credentials, the dry run and the OpenTofu plan, which sync has.

### `autark8s update`: v0.2.0's step `DNSRemoved`

- For each `tofu/clusters/<c>/dns.tf`: writes `dns-removed.tf`, a `removed` block with `lifecycle { destroy = false }` for each `resource` in `dns.tf` and each `from` of its `moved` blocks, then deletes `dns.tf`, in the same commit. The two never part: `dns.tf` gone without the `removed` blocks destroys the zones.
- Another file of the root, or a `*.tfvars`, that names anything `dns.tf` declared (a resource, a `data`, a `local`, a `variable`) is a stop, naming the file and the name (apadua's `outputs.tf:23`, `azurerm_dns_a_record.api`). The operator removes the use, and `--continue` commits.
- A root with no `dns.tf` is left as it is, so a run after a stop or a second update changes nothing.
- The first `cluster sync` after the merge forgets the resources, whether or not DNS is stated yet. Until it is, the records stay at the provider as they are, unmanaged: the API record doesn't follow a control plane's address. The notes say so.

### `cluster sync`: the takeover

**Before it, the operator** (the runbook): states `dns` in `autark8s.yaml` (one Azure provider per resource group: apadua's `apadua.app` gets its own) and the cluster file's `app_zones` and `writers`; pins the drivers; makes `dns/<p>.sops.yaml` and `controllers/dns-<p>.sops.yaml` with `autark8s secret new`; removes v0.1's external-dns and DNS-01 entries, which `refuseOwnDNS` otherwise refuses.

**What sync does differently is general, not a takeover mode:**

1. **An unmarked set equal to a wanted one** (name, type, sorted values; TTL not compared) gets its marker, and is the cluster's from then on. One that differs still stops the run, naming both values.
2. **external-dns's ownership:** in each zone the bridge serves for the cluster, every v0.1-form ownership TXT owned by `<c>` with no v0.2 record gets one: `_<type>-owner.<name>` (`_wildcard` for a leading `*`), the same labels with `external-dns/owner=<c>-<p>`. **The parent is read only until the child is delegated.** A v0.1 cluster whose names sat in the parent has them imported into its child zone while the parent holds no NS delegation for `<c>.<infra>`: each run reconciles every record and its twin independently (a twin already written never hides its record), and writes the delegation last, after the records. Once the delegation exists, sync reads the parent no more: the bridge owns the child and re-creates or deletes its records from the cluster's sources, so a later change or deletion by the old external-dns in the parent is irrelevant. Sync reports the stale parent records as left behind. v0.1's TXT and the parent's copies stay.
3. **Any OpenTofu plan that deletes a DNS resource** (`azurerm_dns_*`, `aws_route53_*`, `google_dns_*`, or `azurerm_role_assignment` whose scope is a DNS zone) is refused before the confirmation, naming each and the way through (`autark8s cluster tofu <c> -- apply`).

`--apply` keeps 2a's order: DNS per zone (the zone, its records and twins and copies, its delegation), then the files, then the OpenTofu plan made before them, which already forgets, since update removed `dns.tf`. The dry run shows all of it: step 1's lines and the plan's forgets.

**Run again after a failure:** the DNS part is idempotent (marked sets, existing twins), and a plan applied halfway forgets the rest on the next run.

**`dns-removed.tf` stays,** since deleting it before its forget is applied destroys the zones. If spike 3 finds the forget needs `dns.tf`'s provider and credentials, update copies its `provider` and `sops_file` blocks into `dns-removed.tf` and keeps `dns.sops.yaml`; then sync deletes both once a plan holds no forget for the file's addresses.

**Taken-over zones get no `_autark8s-zone` marker:** autark8s didn't make them, and sync prints its note "exists and autark8s didn't make it" for them on each run. The runbook says so.

**One home for external-dns's ownership names:** the prefix, the wildcard word and the owner ID move from `provider/adi/helmrelease-patch.yaml` into the CLI, which renders them into each instance and reads them for step 2, so a CLI and a platform on different releases can't disagree.

**Grants,** in a PR before this one: an ADI protocol minor where `WriterGrantList` returns every principal that may write the zone, each with whether the driver made it; `WriterGrant` and `WriterRevoke` stay. Sync plans a grant only for a principal not listed. The Azure, Route 53 and Google drivers each take a minor; its notes go in #785's folders once that merges.

## Files

- `adi/` (its own PR): `adi.proto`'s `WriterGrantList`, the SDK and its contract comment, the three drivers' `Grants`, the conformance test, release notes.
- `cli/internal/update/dns_removed.go` (new) and its tests: the step, registered in `snapshot.go`'s v0.2.0 after `ClusterResolvers`; `doc.go` names it.
- `cli/internal/tofu/removed.go` (new): parses `dns.tf` (`hclsyntax`, as `update/pins_hcl.go`), lists what it declares, renders `dns-removed.tf`. Used by the update step, and by sync only if spike 3 makes sync delete the file.
- `cli/internal/dns/ownership.go` (new): external-dns's ownership names and `Twins(listed, cluster, provider) []Set`, a pure function from the listed sets to the missing v0.2 records.
- `cli/internal/dns/plan.go`: marking equal sets in `diff`; placing twins and copies in each zone's batch before its delegation; grants against the new list.
- `cli/internal/entail/dns.go`: renders the prefix, the wildcard word and the owner from `dns/ownership.go`; `refuseOwnDNS`'s message names the runbook. `kubernetes/controllers/external-dns/provider/adi/helmrelease-patch.yaml` loses the three.
- `cli/internal/tofu/plan.go` (new): reads a saved plan's JSON once into its resource changes, `before` included. `volumes.go`'s `DeletedVolumes` becomes a filter over it; `dns.go` (new) holds `DeletedDNS`.
- `cli/autark8s/cmd/cluster/sync.go`: `DeletedDNS` on every plan, before the confirmation; help.
- `docs/runbooks/move-a-cluster-off-dns-tf.md` (new), with the mapping from both `dns.tf` shapes; `docs/runbooks/update-a-project.md` if its stop list needs the new stop; `docs/project/opentofu.md` (`dns.tf`, `dns-removed.tf`); `docs/project/dns.md` (marking existing records, external-dns's ownership); a release note for the update step, the takeover and the DNS-delete refusal; 2a's note's "A project on `dns.tf` keeps working as before" replaced, since the update removes `dns.tf`.
- `design/plans/dns-drivers/findings.md` (new): spike 3's results.

## Steps

0. **Spike 3, before code,** results with their sources in `findings.md`:
   - external-dns of the pinned chart (1.24.0): the TXT names and value it writes with no prefix (`a-<name>` only, or also `<name>`), for A, AAAA, CNAME, a wildcard and an apex name;
   - on the bridge's kind harness against BIND: v0.1-style external-dns (RFC 2136 provider, no prefix, owner `ci`) makes records for an HTTPRoute; twins written by hand; the bridge's instance then updates a changed target and deletes a removed route's record and twin;
   - whether `removed` needs the resource's provider configured (`azurerm` with no credentials);
   - the form of the name servers Azure DNS and Route 53 return, against the NS values `dns.tf` wrote.
     Commit.
1. **(ADI PR) Grants listed whoever made them.** Conformance: a grant made outside the driver is listed as not the driver's, and `WriterRevoke` leaves it. Azure's fake returns an assignment without the mark. Released as the protocol's and each driver's next minor.
2. **The update step.** Golden files: the Route 53 `dns.tf` v0.1's `cluster add` writes → one `removed`, `aws_route53_record.cluster`, and `dns.tf` gone; an apadua-shaped root → seven resources and seven `moved` sources; with apadua's `outputs.tf` → both files written, and a stop naming `outputs.tf:23` and `azurerm_dns_a_record.api`; a `terraform.tfvars` setting `dns_zone_id` → a stop naming it; a root without `dns.tf` → no change. An update test from a v0.1 project with two clusters: one commit, both roots moved. Commit.
3. **Marking existing records.** Fake driver: an unmarked `api.ci.infra.example.com A 10.0.0.10` equal to the wanted set → its marker is the only change, the dry run says `mark api.ci.infra.example.com A in ci.infra.example.com as ci's: it exists, unmarked`, the second run changes nothing; values `10.0.0.11` → stops naming both; an unmarked NS `ci` in `infra.example.com` with the zone's name servers → marked. Commit.
4. **external-dns's ownership.** `Twins`: `grafana.ci.infra.example.com A` with TXT `a-grafana.ci.infra.example.com` `heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana` → `_a-owner.grafana.ci.infra.example.com` with `owner=ci-main`; owner `prod` → none; twin present → none; `*.apps.ci…` → `_a-owner._wildcard.apps.ci…`. Plan, on the fake: the names in `infra.example.com` with `ci.infra.example.com` still to make → the fake's log reads `zone-ensure ci.infra`, `records-apply ci.infra` (the API marker and set, the copied A set, its twin), `records-apply infra` (NS `ci` and its marker); no delete in any log. The rendered instance carries `txtPrefix: _%{record_type}-owner.` and `--txt-wildcard-replacement=_wildcard` (golden file). Commit.
5. **The DNS-delete refusal.** Plan JSON fixtures: deleting `azurerm_dns_zone.cluster` → refused naming it and `autark8s cluster tofu`; forgetting it → passes; deleting `azurerm_role_assignment.dns` scoped to a zone → refused, scoped to a resource group → passes; `DeletedVolumes`' tests unchanged. In `cli/autark8s/cmd/cluster_sync_test.go`: the refusal comes before the confirmation. Commit.
6. **Docs and notes.** Runbook, pages, release note. Commit, push, PR with `DO NOT MERGE`.

## What could bite

- **Two clusters sharing an app zone,** one taken over, one still waiting: each owner's records get their twins only with their own cluster. Step 4's owner `prod` case.
- **A cluster's names in a parent another cluster shares:** only `<c>`'s records are copied to the new zone; the parent's copies stay, hidden below the cut.
- **v0.1's external-dns keeps writing** until the merge removes it: what it writes gets its twin at the next sync, which the runbook asks for after the merge.
- **Between the update's merge and the takeover,** the records are nobody's: forgotten by OpenTofu, not yet marked. Nothing deletes them; a moved control plane's address isn't followed. The notes say to take each cluster over before changing its control planes.
- **A `moved` block never applied:** covered by the `removed` block on its source (checked above).
- **Credentials:** an Azure `dns.sops.yaml` holds `subscription_id`, which the driver refuses as a credential: the runbook makes `dns/<p>.sops.yaml` fresh.
- **A resource removed on purpose** from an adopter's own root is refused by the DNS-delete check; the refusal and the release note name the way through.

## Proven live

- **Azure, in CI** (the `adi-live` job 2a added, OIDC): OpenTofu applies an apadua-shaped root in the sandbox (child zone, delegation, API record, an app zone whose parent is in a second resource group, a grant to the CI writer, an output on the API record); external-dns-style records are seeded through the driver. Then the update step on that root, the runbook's steps, the sync dry run, `--apply`; the plan only forgets, zone IDs and name servers unchanged, a second sync clean, `dig` at Azure's name servers. Removed after.
- **Route 53** (the `adi-live-aws` environment of `adi-live-route53`): the shape v0.1's `cluster add` wrote, the API record and seeded external-dns records in the parent; the takeover makes `<c>.<parent>`, copies them, delegates; `dig` resolves them through the delegation. Removed after.
- **Dev platform** (autark8s-dev 0.2.3, whose namespace key transfers its zones, #761): step 0's external-dns run, repeated with the built CLI writing the twins, on a namespace of my own, removed after. The RFC 2136 driver has no `zones`, so the copy into a new zone is the clouds' to prove.

## Out of scope

Update calling a provider or reading a state; deleting v0.1's TXT records, the parent's hidden copies or `azure-dns-vars.yaml`; removing v0.1's external-dns Components from the platform (a later release); converting v0.1's secret files.

## Decisions (Ahmed, 2026-12-19)

- **A.** **Update writes the files, offline; sync takes over, one cluster at a time.** Update writes `dns-removed.tf` and deletes `dns.tf` in one commit, and its notes send the adopter to `cluster sync` per cluster. Rejected: update taking over every cluster at once; sync doing it all with no update step.
- **B.** **An unmarked set equal to a wanted one is marked as the cluster's,** in any sync. Rejected: a `--adopt` flag.
- **C.** **The CLI writes external-dns's v0.2 ownership records on every sync** and leaves v0.1's. Rejected: external-dns's own owner migration (covers the owner, not the prefix); leaving the records unmanaged.
- **D.** **The CLI holds external-dns's ownership names** and renders them. Rejected: keeping the prefix and the wildcard word in the platform's YAML.
- **E.** **A v0.1 cluster whose names sat in the parent moves into its own zone,** records copied before the delegation. Rejected: a setting keeping it in the parent.
- **F.** **Update deletes `dns.tf`** in the commit that writes `dns-removed.tf`; `dns-removed.tf` stays, unless spike 3 makes it carry credentials, when sync deletes it once nothing is left to forget.
- **G.** **Sync refuses an OpenTofu plan that deletes a DNS resource,** on every cluster.
- **H.** **Taken-over zones are not marked as autark8s's.**
- **I.** **ADI's grant list names every writer, flagged by who made it:** a protocol minor and Azure, Route 53 and Google driver minors, in their own PR before this one.

- **The name** `tofu/clusters/<c>/dns-removed.tf`.
- **Two PRs:** the ADI grant change, then this one from `main` after #768.
