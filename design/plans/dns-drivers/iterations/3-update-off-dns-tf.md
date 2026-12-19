# Iteration 3: a cluster moves off `dns.tf`

Status: draft

Serves [outline.md](../outline.md): "a project runs its clusters with no `dns.tf` and no zone was recreated", and its failure "a sync that recreates or deletes a zone it didn't make". Builds on iteration 2 (#760, #768), from `main` once #768 is merged.

Decisions in force: "Without the zones capability, a cluster lives in the parent zone for good", "Azure writer-grant: succeed without claiming", "The bridge's names" (`txtPrefix: _%{record_type}-owner.`, `_wildcard`, `txtOwnerId: <c>-<p>`), "A driver's sidecar image is a setting", "Iteration 2's names" (`dns.resolvers`, already moved by v0.2.0's update step `ClusterResolvers`).

## What a v0.1 project holds today

- **Two shapes of `dns.tf`.** The one v0.1's `cluster add` writes (Route 53 or Azure) only makes the API's A record, in a zone that exists, `DNS_DOMAIN`'s or a parent of it. An adopter's own, like apadua's, makes the cluster's zone `<c>.<infra>`, its NS delegation, the API record, app zones with their delegations (one parent in another resource group), and a role assignment per zone; some resources arrived by `moved` blocks from `module.cluster`.
- **The state holds every resource `dns.tf` declares.** None has `prevent_destroy`; apadua's infra zone has it, in its own `tofu/dns` root, which nothing here touches.
- **Deleting `dns.tf` destroys what it made.** Checked with OpenTofu 1.13.11 and `terraform_data`: config removed with no `removed` block plans a destroy. A `removed { from = …; lifecycle { destroy = false } }` plans "forget" for each instance, also for an address inside a module still declared (a `moved` never applied), and is accepted when its address is not in the state.
- **external-dns owns its records by TXT** with no prefix and `txtOwnerId: <c>` (v0.1's `controllers/external-dns`). v0.2's bridge instance reads only `_<type>-owner.<name>` with owner `<c>-<p>`: without a new record per name, it never updates or deletes the records it served (spike 0: a prefix change orphans them).
- **2a refuses a wanted record that exists unmarked.** The API record and the delegations `dns.tf` made are exactly that, so `cluster sync` stops on a v0.1 cluster today.

## Done when

- On a cluster whose root holds `dns.tf` and whose project states `dns.infra`, `autark8s cluster sync <c>` shows the takeover: the records it adopts, the external-dns records whose ownership it carries over, and the resources OpenTofu forgets. `--apply` does it; no zone is made where one exists, nothing is deleted at a provider, and the second run changes nothing.
- After it, the root has no `dns.tf`, a `dns-removed.tf`, and a state with none of `dns.tf`'s resources; the zones keep their IDs and name servers.
- The bridge's external-dns updates and deletes the records the v0.1 external-dns made.
- A `cluster sync` whose OpenTofu plan deletes a DNS resource stops before applying.
- `docs/` holds the runbook an adopter follows; the release notes say what changes.
- Proven live (below).

## How it works

**The takeover is `cluster sync`'s, one cluster at a time; `autark8s update` adds nothing.** Update moves files and never touches a provider, a state or a cluster ([update-a-project.md](../../../../docs/runbooks/update-a-project.md)). The takeover needs drivers, credentials, the dry run and the OpenTofu plan, which sync has. A v0.2 project on `dns.tf` keeps working as 2a's release note says, until its operator moves each cluster with the runbook. This changes the outline's line "`autark8s update` moves a project": see decision 1.

**Trigger:** `dns.infra` is stated and `tofu/clusters/<c>/dns.tf` exists. Before it, the operator states `dns` in `autark8s.yaml` and the cluster file (`app_zones`, `writers`), pins the drivers, makes `dns/<p>.sops.yaml` and `controllers/dns-<p>.sops.yaml` with `autark8s secret new`, and removes v0.1's external-dns and DNS-01 entries from the cluster's kustomizations. The runbook gives each, with the mapping from both `dns.tf` shapes.

**`--apply`, in order:**

1. **DNS, as 2a does, with two additions.** Per zone: the zone, its records, its delegation.
   - **Adopt:** an unmarked set that equals a wanted one (name, type, sorted values; TTL not compared) gets its marker and is then the cluster's. One that differs still stops the run, naming both values.
   - **Carry over external-dns's records:** in each zone the cluster's external-dns writes (the domain filters 2b renders), every TXT in v0.1's form owned by `<c>` gets its v0.2 twin, `_<type>-owner.<name>` (`_wildcard` for a leading `*`), the same labels with `external-dns/owner=<c>-<p>`. When sync is about to make the zone that now holds the name (a v0.1 cluster whose names sat in the parent), the record set is copied into the new zone too, before the delegation. v0.1's TXT and the parent's copies stay.
2. **Files:** `dns.tf` becomes `dns-removed.tf`, a `removed` block with `lifecycle { destroy = false }` for each `resource` in `dns.tf` and each `from` of its `moved` blocks; then the bridge, as 2b renders it.
3. **OpenTofu:** the plan forgets those resources. A plan that deletes a resource of a DNS type (`azurerm_dns_*`, `aws_route53_*`, `google_dns_*`, and `azurerm_role_assignment` on a DNS zone) is refused, naming each, before apply.

**The dry run** prints step 1's lines (`adopt`, `carry over`), and "OpenTofu forgets <address>…; dns.tf becomes dns-removed.tf" from parsing `dns.tf`; its OpenTofu plan runs on the files as they are.

**Run again after a failure:** step 1 is idempotent (adopted sets are marked, twins exist); if step 2 or 3 failed, `dns.tf` is gone and `dns-removed.tf` is there, so the next plan forgets. `dns-removed.tf` stays: deleting it before its forget is applied destroys the zones.

**Refused:** controllers listing `controllers/external-dns` (not `instance`) or a `provider/{azure-dns,route53}` Component, or configs listing `letsencrypt-dns01/provider/{azure-dns,route53}`, while sync renders the bridge: two external-dns would serve one name. `dns.tf` with a resource another file of the root refers to: sync names that file.

## Files

- `cli/internal/dns/plan.go`: adopt in `diff`; the plan's lines.
- `cli/internal/dns/carry.go` (new): v0.1 TXT names and labels, their twins, the copy into a new zone.
- `cli/internal/tofu/takeover.go` (new): parse `dns.tf` (hclparse, as `update/pins_hcl.go`), write `dns-removed.tf`, check references from the root's other files.
- `cli/internal/tofu/volumes.go` beside a new `DeletedDNS(ctx, plan)`, read from the same plan JSON.
- `cli/internal/entail/dns.go`: the refusal of v0.1's entries; `dns-removed.tf` and the deletion of `dns.tf` as changes of the cluster's `entail.Plan`.
- `cli/autark8s/cmd/cluster/sync.go`: the order above, the DNS-delete refusal, help.
- `adi/drivers/azure/grants.go` (a PR of its own, before this one): see "What could bite".
- `docs/runbooks/move-a-cluster-off-dns-tf.md` (new); `docs/project/opentofu.md` (`dns.tf`, `dns-removed.tf`); `docs/project/dns.md` (adopt and carry-over beside the markers); release note; 2a's note's "A project on `dns.tf` keeps working as before" gains how to move.
- `design/plans/dns-drivers/findings.md` (new): spike 3's results.

## Steps

0. **Spike 3, before code,** results with their sources in `findings.md`:
   - external-dns of the pinned chart (1.24.0): the TXT names and value it writes with no prefix (`a-<name>` only, or also `<name>`), for A, AAAA, CNAME, a wildcard and an apex name;
   - on the bridge's kind harness against BIND: v0.1-style external-dns (RFC 2136 provider, no prefix, owner `ci`) makes records for an HTTPRoute; twins written by hand; the bridge's instance then updates a changed target and deletes a removed route's record and twin;
   - whether `removed` needs the resource's provider configured (`azurerm` with no credentials); if it does, `dns-removed.tf` also carries `dns.tf`'s `provider` and `sops_file` blocks and `dns.sops.yaml` stays;
   - the name servers' form Azure DNS returns, against the NS values `dns.tf` wrote, for adopting delegations.
     Commit.
1. **Adopt.** Fake driver: an unmarked `api.ci.infra.example.com A 10.0.0.10` equal to the wanted set → only its marker is created, dry run says `adopt`, second run nothing; values `10.0.0.11` → the run stops naming both; an unmarked NS `ci` in `infra.example.com` with the zone's name servers → adopted. Commit.
2. **Carry over.** Fake: zone `ci.infra.example.com` with `grafana… A` and TXT `a-grafana…` `heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana` → `_a-owner.grafana…` with `owner=ci-main`, nothing else; owner `prod` → untouched; twin present → nothing; `*.apps…` → `_a-owner._wildcard.apps…`; names in `infra.example.com` and the zone still to make → zone, the A set and its twin, then the NS, in the fake's log; no delete in any log. Commit.
3. **`dns-removed.tf`.** Golden files: the Route 53 `dns.tf` v0.1 writes → one block, `aws_route53_record.cluster`; an apadua-shaped one → seven resources and seven `moved` sources; a root whose `outputs.tf` names `azurerm_dns_zone.cluster` → refused naming `outputs.tf`; `tofu validate` passes on each result (the `tofu` from mise, as the `tofu-validate` check runs it). Commit.
4. **Sync wiring.** `cli/autark8s/cmd/cluster_sync_test.go`: dry run lists adopt, carry over and the forgets, writes nothing; `--apply` order; a plan JSON fixture deleting `azurerm_dns_zone.cluster` → refused, `forget` → passes; v0.1's `provider/azure-dns` listed → refused naming the line; rerun after a failed OpenTofu step forgets. Commit.
5. **Docs and notes.** Runbook, pages, release note. Commit, push, PR with `DO NOT MERGE`.

## What could bite

- **A foreign grant shows as a grant on every sync.** The Azure driver's `writer-grant-list` lists only its own assignments, so the zones apadua's `dns.tf` granted are planned again each run (the grant itself is a no-op): the second run is never clean. Proposed: list a principal that holds DNS Zone Contributor at the zone's scope by any assignment, and keep revoking only the driver's own. Test in the driver; Route 53 and Google checked the same way in step 0.
- **Two clusters sharing an app zone,** one taken over, one still on v0.1: each owner's records are carried only with its own cluster. Tested in step 2.
- **A cluster's names in a parent another cluster shares:** only `<c>`'s records move to the new zone; the parent's copies stay, hidden below the cut.
- **The window between the apply and Flux:** v0.1's external-dns keeps writing until the merge removes it; the bridge's instance then owns the twins and fixes any drift. Nothing is deleted in it.
- **A `moved` block never applied:** covered by the `removed` block on its source (checked above).
- **Credentials:** an Azure `dns.sops.yaml` holds `subscription_id`, which the driver refuses as a credential: the runbook makes `dns/<p>.sops.yaml` fresh rather than moving it.

## Proven live

- **Azure, in CI** (the `adi-live` job 2a added, OIDC): OpenTofu applies an apadua-shaped `dns.tf` in the sandbox (child zone, delegation, API record, an app zone, a grant to the CI writer), and external-dns-style records are seeded through the driver. Then the takeover: dry run lines, `--apply`, the plan only forgets, zone IDs and name servers unchanged, a second sync clean, `dig` at Azure's name servers. A second case: records in the sandbox parent, carried into a new child zone. Removed after.
- **Dev platform** (autark8s-dev 0.2.3, whose namespace key transfers its zones, #761): step 0's external-dns run, repeated with the built CLI writing the twins, on a namespace of my own, removed after. The RFC 2136 driver has no `zones`: the copy into a new zone is Azure's to prove.

## Out of scope

`autark8s update` changing DNS; deleting v0.1's TXT records, the parent's hidden copies, `dns-removed.tf` or `azure-dns-vars.yaml`; removing v0.1's external-dns Components and the `dns.tf` path from the platform (a later release, whose update refuses a root still holding `dns.tf`); converting v0.1's secret files.

## Decisions this plan makes

1. **The takeover is `cluster sync`'s, per cluster; update adds no step.** Rejected: an update step that stops until DNS is stated and the secrets made, then moves every cluster (update would need drivers and credentials, a stop that re-runs steps, and the bridge would deploy before the twins exist). Changes the outline's line.
2. **An unmarked set equal to a wanted one is adopted.** Rejected: a `--adopt` flag (one more thing to know, same result).
3. **The CLI writes external-dns's v0.2 ownership records** and copies sets into a newly made zone; v0.1's are left. Rejected: external-dns's own owner migration (covers the owner, not the prefix); leaving records unmanaged.
4. **A v0.1 cluster whose names sat in the parent moves into its own zone** when its driver can make zones. Rejected: a setting keeping it in the parent (a new adopter key for one migration).
5. **`dns-removed.tf` stays in the root.** Rejected: deleting it in a later update (needs reading the state; the file is harmless).
6. **Sync refuses an OpenTofu plan that deletes a DNS resource.**
7. **One PR,** from `main` after #768, and the Azure grant-list fix as its own small ADI PR before it.
