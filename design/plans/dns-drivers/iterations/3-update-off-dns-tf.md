# Iteration 3: a cluster moves off `dns.tf`

Status: draft

Serves [outline.md](../outline.md): "a project runs its clusters with no `dns.tf` and no zone was recreated", and its failure "a sync that recreates or deletes a zone it didn't make". Builds on iteration 2 (#760, #768), from `main` once #768 is merged.

Decisions in force: "Without the zones capability, a cluster lives in the parent zone for good", "Azure writer-grant: succeed without claiming", "The bridge's names" (`txtPrefix: _%{record_type}-owner.`, `_wildcard`, `txtOwnerId: <c>-<p>`), "A driver's sidecar image is a setting", "Iteration 2's names" (`dns.resolvers`, already moved by v0.2.0's update step `ClusterResolvers`).

## What a v0.1 project holds today

- **Two shapes of `dns.tf`.** The one v0.1's `cluster add` writes (Route 53 or Azure) declares a variable, a `sops_file`, a `provider` and the API's A record, in a zone that exists. An adopter's own, like apadua's, makes the cluster's zone `<c>.<infra>`, its NS delegation, the API record, app zones with their delegations (one parent in another resource group), and a role assignment per zone; its `locals` and a `data` zone sit there too, seven `moved` blocks brought the resources out of `module.cluster`, and `outputs.tf` names `azurerm_dns_a_record.api`.
- **The state holds every resource `dns.tf` declares.** None has `prevent_destroy`; apadua's infra zone has it, in its own `tofu/dns` root, which nothing here touches.
- **Deleting `dns.tf` destroys what it made.** Checked with OpenTofu 1.13.11 and `terraform_data`: config removed with no `removed` block plans a destroy. A `removed { from = …; lifecycle { destroy = false } }` plans "forget" for each instance, also for an address inside a module still declared (a `moved` never applied), and is accepted when its address is not in the state.
- **external-dns owns its records by TXT** with no prefix and `txtOwnerId: <c>` (v0.1's `controllers/external-dns`). The bridge's instance reads only `_<type>-owner.<name>` with owner `<c>-<p>`: without that record per name, it never updates or deletes what v0.1's served (spike 0: a prefix change orphans them).
- **2a refuses a wanted record that exists unmarked** (`dns/plan.go:269`): the API record and the delegations `dns.tf` made are exactly that.
- **`cluster sync` plans OpenTofu before it writes files** and applies that saved plan (`cmd/cluster/sync.go:216-252`).
- **`refuseOwnDNS` already refuses** v0.1's external-dns and DNS-01 entries beside the bridge (`entail/dns.go:445`); its message says to remove the writer file.
- **ADI lists only the grants a driver made** (`adi.proto:65-71`), so a zone granted by `dns.tf` shows a grant on every sync (`azure/grants.go:68,90`).

## Done when

- On a cluster whose root holds `dns.tf` and whose project states `dns.infra`, the `cluster sync <c>` dry run shows the takeover: the records it marks as the cluster's, the ownership records it writes for external-dns, and the resources OpenTofu forgets. `--apply` does it in one run; no zone is made where one exists, nothing is deleted at a provider, and the second run changes nothing.
- After it, the root has no `dns.tf`, a `dns-removed.tf`, and a state with none of `dns.tf`'s resources; the zones keep their IDs and name servers.
- The bridge's external-dns updates and deletes the records v0.1's external-dns made.
- A `cluster sync` whose OpenTofu plan deletes a DNS resource stops before applying.
- `docs/` holds the runbook an adopter follows; the release notes say what changes.
- Proven live (below).

## How it works

**The takeover is `cluster sync --apply`'s, one cluster at a time; `autark8s update` adds nothing.** Update moves files and never touches a provider, a state or a cluster ([update-a-project.md](../../../../docs/runbooks/update-a-project.md)). The takeover needs drivers, credentials, the dry run and the OpenTofu plan, which sync has. A v0.2 project on `dns.tf` keeps working, as 2a's release note says, until its operator moves each cluster with the runbook. This changes the outline's line "`autark8s update` moves a project": decision 1.

**Before it, the operator** (the runbook): states `dns` in `autark8s.yaml` (one Azure provider per resource group: apadua's `apadua.app` gets its own) and the cluster file's `app_zones` and `writers`; pins the drivers; makes `dns/<p>.sops.yaml` and `controllers/dns-<p>.sops.yaml` with `autark8s secret new`; removes v0.1's external-dns and DNS-01 entries; removes what other files of the root take from `dns.tf` (apadua's `outputs.tf`).

**`--check` and `--files-only`** on a root that holds `dns.tf` while `dns.infra` is stated refuse, naming the runbook: rendering the bridge without the takeover leaves v0.1's records with no owner.

**`--apply`, in order:**

1. **DNS, as 2a does, with two additions.** Per zone: the zone, its records, its delegation.
   - **An unmarked set equal to a wanted one** (name, type, sorted values; TTL not compared) gets its marker, and is the cluster's from then on. One that differs still stops the run, naming both values. This holds for any cluster, not only a takeover.
   - **external-dns's ownership,** on every sync, not only a takeover: in each zone the bridge serves for the cluster, every v0.1-form ownership TXT owned by `<c>` with no v0.2 record gets one: `_<type>-owner.<name>` (`_wildcard` for a leading `*`), the same labels with `external-dns/owner=<c>-<p>`. When the zone that now holds the name is one this run makes (a v0.1 cluster whose names sat in the parent), the record set is copied into it too, before the delegation. v0.1's TXT and the parent's copies stay. Run on every sync, it also covers what v0.1's external-dns writes between this run and the merge that replaces it: the runbook says to sync once more after the merge.
2. **Files:** the bridge, as 2b renders it.
3. **The takeover of the root** (`tofu.Takeover`, not in `entail`): writes `dns-removed.tf`, a `removed` block with `lifecycle { destroy = false }` for each `resource` in `dns.tf` and each `from` of its `moved` blocks; then deletes `dns.tf`. Refused before step 1 when another file of the root, or a `*.tfvars`, names anything `dns.tf` declares, naming it.
4. **OpenTofu, planned again** when step 3 ran, so the plan applied is the one that forgets. Any plan that deletes a DNS resource (`azurerm_dns_*`, `aws_route53_*`, `google_dns_*`, or `azurerm_role_assignment` whose scope is a DNS zone) is refused, naming each and the way through (`autark8s cluster tofu <c> -- apply`). That holds on every sync.

**The dry run** prints step 1's lines and "OpenTofu forgets <address>…, and `dns.tf` becomes `dns-removed.tf`", from parsing `dns.tf`. Its OpenTofu plan runs on the files as they are.

**Run again after a failure:** step 1 is idempotent (marked sets, existing twins); after step 3, `dns.tf` is gone and `dns-removed.tf` is there, so the next plan forgets. `dns-removed.tf` stays, since deleting it before its forget is applied destroys the zones, unless spike 3 finds the forget needs `dns.tf`'s provider and credentials: then sync deletes it once a plan holds no forget for its addresses.

**Taken-over zones get no `_autark8s-zone` marker:** autark8s didn't make them, and sync prints its note "exists and autark8s didn't make it" for them on each run. The runbook says so.

**One home for external-dns's ownership names:** the prefix, the wildcard word and the owner ID move from `provider/adi/helmrelease-patch.yaml` into the CLI, which renders them into each instance and reads them for step 1, so a CLI and a platform on different releases can't disagree.

**Grants:** an ADI minor version: `WriterGrantList` returns every principal that may write the zone, each with whether the driver made it; `WriterGrant` and `WriterRevoke` stay. Sync plans a grant only for a principal not listed. A PR of its own, before this one, for the Azure, Route 53 and Google drivers, the SDK's contract and the conformance test.

## Files

- `adi/` (its own PR): `adi.proto`'s `WriterGrantList`, the SDK, the three drivers' `Grants`, the conformance test.
- `cli/internal/dns/ownership.go` (new): external-dns's ownership names (prefix, wildcard word, owner ID) and `Twins(listed, cluster, provider) []Set`, a pure function from the listed sets to the missing v0.2 records.
- `cli/internal/dns/plan.go`: adopting equal sets in `diff`; placing twins and copies in each zone's batch before its delegation; grants against the new list.
- `cli/internal/entail/dns.go`: renders the prefix, the wildcard word and the owner from `dns/ownership.go`; `refuseOwnDNS`'s message names the runbook. `kubernetes/controllers/external-dns/provider/adi/helmrelease-patch.yaml` loses the three.
- `cli/internal/tofu/takeover.go` (new): `Takeover(root)` parses `dns.tf` (`hclsyntax`, as `update/pins_hcl.go`), lists the forgets for the dry run, checks the root's other files, writes `dns-removed.tf` and deletes `dns.tf`.
- `cli/internal/tofu/plan.go` (new): reads a saved plan's JSON once into its resource changes, `before` included. `volumes.go`'s `DeletedVolumes` becomes a filter over it; `dns.go` (new) holds `DeletedDNS`.
- `cli/autark8s/cmd/cluster/sync.go`: the order above, the refusals, help.
- `docs/runbooks/move-a-cluster-off-dns-tf.md` (new), with the mapping from both `dns.tf` shapes; `docs/project/opentofu.md` (`dns.tf`, `dns-removed.tf`); `docs/project/dns.md` (adopting, external-dns's ownership); release note, which names the DNS-delete refusal; 2a's note's "A project on `dns.tf` keeps working as before" gains how to move.
- `design/plans/dns-drivers/findings.md` (new): spike 3's results.

## Steps

0. **Spike 3, before code,** results with their sources in `findings.md`:
   - external-dns of the pinned chart (1.24.0): the TXT names and value it writes with no prefix (`a-<name>` only, or also `<name>`), for A, AAAA, CNAME, a wildcard and an apex name;
   - on the bridge's kind harness against BIND: v0.1-style external-dns (RFC 2136 provider, no prefix, owner `ci`) makes records for an HTTPRoute; twins written by hand; the bridge's instance then updates a changed target and deletes a removed route's record and twin;
   - whether `removed` needs the resource's provider configured (`azurerm` with no credentials); if it does, `dns-removed.tf` also carries `dns.tf`'s `provider` and `sops_file` blocks, and `dns.sops.yaml` stays until sync deletes both;
   - the form of the name servers Azure DNS and Route 53 return, against the NS values `dns.tf` wrote.
     Commit.
1. **(ADI PR) Grants listed whoever made them.** Conformance: a grant made outside the driver is listed as not the driver's, `WriterRevoke` leaves it. Azure's fake returns an assignment without the mark. Released as each driver's next minor.
2. **Adopting.** Fake driver: an unmarked `api.ci.infra.example.com A 10.0.0.10` equal to the wanted set → its marker is the only change, the dry run says `mark api.ci.infra.example.com A in ci.infra.example.com as ci's: it exists, unmarked`, the second run changes nothing; values `10.0.0.11` → stops naming both; an unmarked NS `ci` in `infra.example.com` with the zone's name servers → marked. Commit.
3. **external-dns's ownership.** `Twins`: `grafana.ci.infra.example.com A` with TXT `a-grafana.ci.infra.example.com` `heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana` → `_a-owner.grafana.ci.infra.example.com` with `owner=ci-main`; owner `prod` → none; twin present → none; `*.apps.ci…` → `_a-owner._wildcard.apps.ci…`. Plan, on the fake: the names in `infra.example.com` with `ci.infra.example.com` still to make → the fake's log reads `zone-ensure ci.infra`, `records-apply ci.infra` (API marker and set, the copied A set, its twin), `records-apply infra` (NS `ci` and its marker); no delete in any log. The rendered instance carries `txtPrefix: _%{record_type}-owner.` and `--txt-wildcard-replacement=_wildcard` (golden file). Commit.
4. **The root's takeover.** Golden files: the Route 53 `dns.tf` v0.1 writes → one `removed`, `aws_route53_record.cluster`; an apadua-shaped root → seven resources and seven `moved` sources; with apadua's `outputs.tf` → refused naming `outputs.tf:23` and `azurerm_dns_a_record.api`; a `terraform.tfvars` setting `dns_zone_id` → refused. Commit.
5. **Sync wiring.** `cli/autark8s/cmd/cluster_sync_test.go`, with the fake driver and a fake `tofu` recording its calls: the dry run lists the marks, the twins and the forgets and writes nothing; `--apply`'s log reads DNS, the bridge's files, `dns-removed.tf` written, `dns.tf` deleted, `tofu plan`, `tofu show -json`, `tofu apply` of the second plan; a plan JSON deleting `azurerm_dns_zone.cluster` → refused naming it, one that forgets it → applied; `--files-only` and `--check` with `dns.tf` and `dns.infra` → refused naming the runbook; a run after `tofu apply` failed → no `dns.tf` work, plan, apply. Commit.
6. **Docs and notes.** Runbook, pages, release note. Commit, push, PR with `DO NOT MERGE`.

## What could bite

- **Two clusters sharing an app zone,** one taken over, one still on v0.1: each owner's records get their twins only with their own cluster. Step 3's owner `prod` case.
- **A cluster's names in a parent another cluster shares:** only `<c>`'s records are copied to the new zone; the parent's copies stay, hidden below the cut.
- **v0.1's external-dns keeps writing** until the merge removes it: what it writes gets its twin at the next sync, which the runbook asks for after the merge.
- **A `moved` block never applied:** covered by the `removed` block on its source (checked above).
- **Credentials:** an Azure `dns.sops.yaml` holds `subscription_id`, which the driver refuses as a credential: the runbook makes `dns/<p>.sops.yaml` fresh.
- **A project still on `dns.tf` that removes a resource on purpose** is refused by the DNS-delete check; the refusal and the release note name the way through.

## Proven live

- **Azure, in CI** (the `adi-live` job 2a added, OIDC): OpenTofu applies an apadua-shaped root in the sandbox (child zone, delegation, API record, an app zone whose parent is in a second resource group, a grant to the CI writer, an output on the API record); external-dns-style records are seeded through the driver. The runbook's steps, then the dry run, `--apply`, the plan only forgets, zone IDs and name servers unchanged, a second sync clean, `dig` at Azure's name servers. Removed after.
- **Route 53** (the `adi-live-aws` environment of `adi-live-route53`): the shape v0.1's `cluster add` wrote, the API record and seeded external-dns records in the parent; the takeover makes `<c>.<parent>`, copies them, delegates; `dig` resolves them through the delegation. Removed after.
- **Dev platform** (autark8s-dev 0.2.3, whose namespace key transfers its zones, #761): step 0's external-dns run, repeated with the built CLI writing the twins, on a namespace of my own, removed after. The RFC 2136 driver has no `zones`, so the copy into a new zone is the clouds' to prove.

## Out of scope

`autark8s update` changing DNS; deleting v0.1's TXT records, the parent's hidden copies or `azure-dns-vars.yaml`; removing v0.1's external-dns Components and the `dns.tf` path from the platform (a later release, whose update refuses a root still holding `dns.tf`); converting v0.1's secret files.

## Decisions this plan makes

1. **The takeover is `cluster sync --apply`'s, per cluster; update adds no step.** Rejected: an update step that stops until DNS is stated and the secrets made, then moves every cluster (update would need drivers and credentials and a stop that re-runs steps, and the bridge would deploy before its ownership records exist). Changes the outline's line, and so the file's name, which stays as briefed until this is decided.
2. **An unmarked set equal to a wanted one is marked as the cluster's,** in any sync. Rejected: a `--adopt` flag (one more thing to know, same result).
3. **The CLI writes external-dns's v0.2 ownership records on every sync,** copies sets into a newly made zone, and leaves v0.1's. Rejected: external-dns's own owner migration (covers the owner, not the prefix); leaving the records unmanaged; a trigger on `dns.tf` (misses what v0.1's external-dns writes until the merge).
4. **The CLI holds external-dns's ownership names** and renders them. Rejected: keeping the prefix and the wildcard word in the platform's YAML (two releases that can disagree).
5. **A v0.1 cluster whose names sat in the parent moves into its own zone** when its driver can make zones. Rejected: a setting keeping it in the parent (a new adopter key for one migration).
6. **`dns-removed.tf` stays in the root,** unless the spike makes it carry credentials. Rejected: a later update deleting it.
7. **Sync refuses an OpenTofu plan that deletes a DNS resource,** on every cluster.
8. **Taken-over zones are not marked as autark8s's.** Rejected: marking them (a marker says autark8s made the zone).
9. **ADI's grant list names every writer, flagged by who made it,** as each driver's next minor. Rejected: Azure listing foreign grants alone (breaks `adi.proto`'s contract); accepting a grant line on every sync.
10. **Two PRs:** the ADI grant change, then this one from `main` after #768.
