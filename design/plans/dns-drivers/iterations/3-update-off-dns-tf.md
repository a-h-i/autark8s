# Iteration 3: a cluster moves off `dns.tf`

Status: draft. Approved 2026-12-19 in an earlier form; decisions A, E and F changed on 2026-12-20 and this page is rewritten to them; F's `moved` blocks changed after review round 1 of the rebuild.

Serves [outline.md](../outline.md): "a project runs its clusters with no `dns.tf` and no zone was recreated", and its failure "a sync that recreates or deletes a zone it didn't make". Builds on iteration 2 (#760, #768) and the grant listing (#802).

**The goal is one thing:** DNS management moves out of `dns.tf`. What exists is adopted as it is: zones, records, writers. Nothing moves at a provider.

Decisions in force: "Without the zones capability, a cluster lives in the parent zone for good", "Azure writer-grant: succeed without claiming", "The bridge's names" (`txtPrefix: _%{record_type}-owner.`, `_wildcard`, `txtOwnerId: <c>-<p>`), "A driver's sidecar image is a setting".

## What a v0.1 project holds today

- **Two shapes of `dns.tf`.** The one v0.1's `cluster add` writes (Route 53 or Azure) declares a variable, a `sops_file`, a `provider` and the API's A record, in a zone that exists. An adopter's own, like apadua's, makes the cluster's zone `<c>.<infra>`, its NS delegation, the API record, app zones with their delegations (one parent in another resource group), and a role assignment per zone; its `locals` and a `data` zone sit there too, seven `moved` blocks brought the resources out of `module.cluster`, and `outputs.tf` names `azurerm_dns_a_record.api`.
- **The state holds every resource `dns.tf` declares.** None has `prevent_destroy`; apadua's infra zone has it, in its own `tofu/dns` root, which nothing here touches.
- **Deleting `dns.tf` destroys what it made,** while the state still holds it. Checked with OpenTofu 1.13.11 and `terraform_data`.
- **external-dns owns its records by TXT** with no prefix and `txtOwnerId: <c>` (v0.1's `controllers/external-dns`). The bridge's instance reads only `_<type>-owner.<name>` with owner `<c>-<p>`: without that record per name, it never updates or deletes what v0.1's served (spike 0).
- **Sync refuses a wanted record that exists unmarked** (`dns/plan.go`, `diff`): the API record and the delegations `dns.tf` made are exactly that.
- **Sync refuses a cluster with a `dns.tf` whose project states DNS** (`dns/cluster.go`, `refuseTofuDNS`).
- **A project on v0.2 with a `dns.tf` and no stated DNS works as on v0.1:** `autark8s update` doesn't touch it.

## Done when

- On a cluster with a `dns.tf` whose project states `dns`, the `cluster sync <c>` dry run shows the takeover: the records it marks as the cluster's, the ownership records it writes for external-dns, each state address it removes with its provider ID, and `dns.tf` deleted. `--apply` does it.
- No zone is made where one exists, and nothing is deleted at a provider but one thing: the cluster's own v0.1 ownership TXT whose record is gone. The zones keep their IDs and name servers.
- The takeover run makes no OpenTofu plan and applies none. After it, the state holds none of `dns.tf`'s resources and `dns.tf` is gone; the next sync plans OpenTofu as any sync, with no DNS change, and a sync after that changes nothing.
- The bridge's external-dns updates and deletes the records v0.1's external-dns made.
- A run stopped at any point is finished by running it again, and at no point does an OpenTofu plan of the root delete a DNS resource.
- A `cluster sync` whose OpenTofu plan deletes a DNS resource stops before applying.
- `docs/` holds the runbook an adopter follows; the release notes say what changes.
- Proven live (below).

## How it works

**The person states DNS; sync takes over, one cluster at a time.** `autark8s update` has no part in it.

**Before it, the operator** (the runbook): states `dns` in `autark8s.yaml` (one Azure provider per resource group: apadua's `apadua.app` gets its own) and the cluster file's `app_zones` and `writers`; pins the drivers; makes `dns/<p>.sops.yaml` and `controllers/dns-<p>.sops.yaml` with `autark8s secret new`; removes v0.1's external-dns and DNS-01 entries, which `refuseOwnDNS` otherwise refuses.

**A `dns.tf` beside stated DNS is the takeover.** Sync, in this order:

1. **Lists what `dns.tf` declares** (resources, `data`, `locals`, variables, provider configurations, `moved` blocks; another file's resource that takes `dns.tf`'s default provider configuration uses it too). Another file of the root (`*.tf`, `*.tofu`, `*.tfvars`) that names any of it, or an override file that redeclares it, stops the run, naming the file, the line and the name (apadua's `outputs.tf:23`, `azurerm_dns_a_record.api`). A root holding `dns.tofu` or JSON configuration stops it too: sync doesn't read those. Modules are not read. A block it can't map stops the run too, named; so does a `moved` block whose `to` is not a `resource` `dns.tf` declares.
2. **Adopts at the provider,** by two rules that hold in every sync, not only here:
   - An unmarked set equal to a wanted one (name, type, sorted values; TTL not compared) gets its marker, and is the cluster's from then on. One that differs stops the run, naming both values.
   - In each zone the bridge serves for the cluster, every v0.1-form ownership TXT owned by `<c>` with no v0.2 record gets one: `_<type>-owner.<name>` (`_wildcard` for a leading `*`), the same labels with `external-dns/owner=<c>-<p>`, when the record it names (name, type) is listed. v0.1's TXT stays while its record does.
   - In the same zones, a v0.1-form ownership TXT whose every value is external-dns's label with owner exactly `<c>`, and whose record is not listed, is deleted, and the dry run shows it. A set with any other value, or another owner, is left.
   - A grant that exists is seen through the grant list and not made again.
3. **Maps `dns.tf` to state addresses:** each `resource` block's `<type>.<name>`, kept when the state holds it (read with the same `tofu state pull` as the IDs). `tofu state rm` takes a resource with all its instances. When the state still holds a `moved` block's `from`, the run stops before anything changes, naming the block, the address and the way through: apply the move first, with `dns.tf` as it is (`autark8s cluster tofu <c> -- apply`).
4. **Prints each address with its provider ID,** read with `tofu state pull`: the pair `tofu import` needs to bring it back. `dns.tf` itself comes back from git.
5. **Removes them from the state** (`tofu state rm`), **then deletes `dns.tf`.**
6. **Writes the files and ends:** it makes no OpenTofu plan and applies none, and says to run `autark8s cluster sync <c>` again for OpenTofu's plan. The dry run shows the same, and says the plan comes with the sync after the takeover.

**Why this order.** Adoption comes before the state changes, so a record that differs or a zone a driver can't see stops the run with the state untouched. The state goes before the file, so a run cut between the two leaves a `dns.tf` with nothing in the state: a plan then tries to make what exists and the provider refuses. The other order would plan a destroy.

**Run again after a failure:** each part is idempotent. Marked sets and existing twins are left; an address already gone from the state is skipped; step 5 finishes what is left.

**Any OpenTofu plan that deletes a DNS resource** (`azurerm_dns_*`, `aws_route53_*`, `google_dns_*`, or `azurerm_role_assignment` whose scope is a DNS zone) is refused before the confirmation, naming each and the way through (`autark8s cluster tofu <c> -- apply`). On every cluster.

**Taken-over zones get no `_autark8s-zone` marker:** autark8s didn't make them, and sync prints its note "exists and autark8s didn't make it" for them on each run. The runbook says so.

**One home for external-dns's ownership names:** the prefix, the wildcard word and the owner ID are in the CLI, which renders them into each instance and reads them for the twins, so a CLI and a platform on different releases can't disagree.

**`dns.sops.yaml` and `azure-dns-vars.yaml`** are left; the runbook says to delete them when nothing else uses them.

## Files

- `cli/internal/tofu/removed.go` and its tests, renamed for what is left: parses `dns.tf` (`hclsyntax`), lists what it declares and the addresses to remove, finds another file's uses of them. The rendering of `dns-removed.tf` and the kept `provider` and `sops_file` blocks go.
- `cli/internal/tofu/`: reading the state's addresses with their IDs, and the `state rm`, beside the existing plan calls.
- `cli/internal/dns/cluster.go`: `refuseTofuDNS` goes; a `dns.tf` beside stated DNS is a takeover to do.
- `cli/autark8s/cmd/cluster/sync.go`: the takeover's steps, dry run and `--apply`; `dnsRemovedToDelete` goes; `DeletedDNS` on every plan stays.
- `cli/internal/dns/plan.go`: marking equal sets and the twins in place stay. The import from the parent goes: `ownership`'s second half and `place`'s copy.
- `cli/internal/dns/ownership.go`, `cli/internal/entail/ownership.go`, `cli/internal/tofu/plan.go`, `cli/internal/tofu/dns.go`: as built.
- `cli/internal/update/`: `dns_removed.go` and its tests go, with its registration in `snapshot.go`, its line in `doc.go`, and the DNS fields and recheck in `state.go` and `resume.go`.
- `docs/runbooks/move-a-cluster-off-dns-tf.md`: state DNS, run sync. `docs/project/opentofu.md` and `docs/project/dns.md`: no `dns-removed.tf`, no import from a parent. The release note: one entry, for the takeover and the DNS-delete refusal, with the line on a cluster whose names sit in the parent (below).
- `design/plans/dns-drivers/findings.md`: the `state rm` trial.

## Steps

0. **`tofu state rm`, tried** ([findings.md](../findings.md)): it needs no provider and no credentials; an address the state doesn't hold fails the command; the IDs come from `tofu state pull`, since `tofu show -json` needs the provider installed. Left to try, on the state backend a real project uses: the same three commands after `tofu init`.
1. **Take out what goes:** the parent import and its tests (`cutover_test.go`, the copy cases), the update step and its state, `dns-removed.tf`'s rendering. `go test ./...` passes. Commit.
2. **The parse and the mapping.** Golden cases: the Route 53 `dns.tf` v0.1's `cluster add` writes → `aws_route53_record.cluster`; an apadua-shaped root → seven resources and seven `moved` blocks, each to one of them; a `moved` block to another file's resource, or a module's → a stop naming it; with apadua's `outputs.tf` → a stop naming `outputs.tf:23` and `azurerm_dns_a_record.api`; a `terraform.tfvars` setting `dns_zone_id` → a stop naming it; a `module` block → a stop naming it. Commit.
3. **The takeover in sync,** on the fake driver and a fake `tofu`: the dry run lists marks, twins, each address with its ID and the deletion of `dns.tf`, and changes nothing; `--apply` runs them in order; a record that differs stops it with the state and `dns.tf` untouched; a run cut after the `state rm` is finished by the next one; an address the state doesn't hold is skipped; a second sync changes nothing. Commit.
4. **Docs and notes.** Runbook, pages, release note, the PR's description rewritten. Commit, push.

## What could bite

- **A cluster whose names sit in the parent** (the shape v0.1's `cluster add` wrote): sync makes `<c>.<infra>` and delegates it, as for any cluster. From then the parent's records under that name are not answered. Names from routes are missing until the bridge's external-dns makes them in the new zone, after the merge; a hand-made record there stays hidden. No real project is known to have this shape, so it gets a line in the release note and the runbook, and no code.
- **Two clusters sharing an app zone,** one taken over, one still waiting: each owner's records get their twins only with their own cluster.
- **v0.1's external-dns keeps writing** until the merge removes it: what it writes after the sync gets its twin at the next sync, which the runbook asks for after the merge.
- **Another operator during the run** (a `tofu apply`, a topology edit, a `git pull`) is not guarded against: operators coordinate that among themselves. (Ahmed, 2026-12-20.)
- **A cluster whose v0.1 external-dns had its own `txtPrefix`** gets no twins; skipped, the hand-over leaves its records to no external-dns. Sync notes, per zone, how many TXT sets it holds with external-dns's label owned by `<c>` under a name it doesn't read, with one example and the runbook's step; a note, never a stop, and nothing is written or deleted for them. The runbook's step covers it.
- **A sync while v0.1's external-dns still runs** could list between its writing a TXT and writing the record, and delete that TXT. The window is a provider call wide, and the runbook's order (sync, merge, sync) keeps it small. Accepted. (Ahmed, 2026-12-20.)
- **`state rm` is outside plan and apply.** The dry run is the only preview, and undoing it is `tofu import` with the printed pairs.
- **Credentials:** an Azure `dns.sops.yaml` holds `subscription_id`, which the driver refuses as a credential: the runbook makes `dns/<p>.sops.yaml` fresh.
- **A resource removed on purpose** from an adopter's own root is refused by the DNS-delete check; the refusal and the release note name the way through.

## Proven live

- **Azure, in CI** (`dns-live-azure`, OIDC): OpenTofu applies an apadua-shaped root in the sandbox (child zone, delegation, API record, an app zone, a grant to the CI writer); external-dns-style records are seeded through the driver. Then the takeover: the marks, the twins, the state emptied of `dns.tf`'s addresses, no OpenTofu plan in the takeover run, zone IDs and name servers unchanged; then a second sync whose OpenTofu plan is clean. Names are asked of the zones' own name servers. The test removes the role assignment itself, since the driver leaves a grant it didn't make.
- **Route 53** (`adi-live-route53`): the same in place, on the shape v0.1's `cluster add` wrote with the cluster's zone made beforehand.
- **The bridge's kind harness,** against BIND in a container as iteration 2's 2b proof ran: v0.1-style external-dns makes records for HTTPRoutes; the built CLI's sync writes the twins; the bridge's instance then updates a changed target and deletes a removed route's record; the next sync deletes v0.1's ownership record of it and writes no twin, and the sync after that changes nothing.
- **The commands, by hand:** `autark8s cluster sync <c>` and `--apply` from a source build, on a throwaway project with a `dns.tf`, recorded in the PR: the takeover run makes no OpenTofu plan, and the sync after it plans with no changes.

## Out of scope

`autark8s update` doing anything for DNS; writing `autark8s.yaml`'s `dns` from `dns.tf` or the state; moving a cluster's names from a parent zone into its own; deleting v0.1's TXT records whose record exists, `dns.sops.yaml` or `azure-dns-vars.yaml`; removing v0.1's external-dns Components from the platform (a later release); converting v0.1's secret files.

## Decisions

- **A.** **Sync does the whole takeover, one cluster at a time; update has no part.** (Ahmed, 2026-12-20.) Why: update stays a mover of files, a project keeps its `dns.tf` until it states DNS, and sync can adopt before it forgets. Rejected: update writing `removed` blocks and sync applying them (2026-12-19's form): two files that must never part, a `removed` block needs the provider and its credentials, and the records are nobody's between the two commands. Rejected: update removing the state itself: it forgets before adoption is checked.
  - **A takeover run ends after the files are written;** it makes no OpenTofu plan and applies none, and the next sync plans as any sync. (Ahmed, 2026-12-20, after the board on `0a30572e`.) Why: one run, one job; the second plan and its comparison with the dry run were where the review kept finding faults, for the price of one more command once per cluster. Rejected: a dry-run plan with `dns.tf`'s resources excluded, and a second plan after the `state rm` refusing changes the dry run didn't show (the build up to `0a30572e`).
- **B.** **An unmarked set equal to a wanted one is marked as the cluster's,** in any sync. (2026-12-19.) Rejected: a `--adopt` flag.
- **C.** **The CLI writes external-dns's v0.2 ownership records on every sync for records that exist; v0.1's TXT stays while its record does, and goes when the record is gone.** (2026-12-19; the deletion, Ahmed, 2026-12-20, after the board on `0a30572e`.) Why the deletion: once the bridge's external-dns deletes a route's record and its twin, v0.1's TXT is a standing claim on a name with no record.
  - **The deletion is only for a name sync reads without doubt:** a TXT whose name another external-dns form could tie to a listed record (a wildcard of its type under its rest, a record whose first label begins or ends the one it owns) stays and is counted in the unread note. (Lead, review round 4.) Why: a left-over TXT costs nothing; a deleted live one orphans its record.
  - **A v0.1 wildcard's TXT (`a-*.<rest>`) is never deleted:** ADI refuses a star inside a label in every driver, so it stays, counted in the note; its twin's name (`_wildcard`) is writable. (Lead, review round 4.) Why: the delete failed the zone's whole apply.
  - **Only v0.1's default form is read:** a cluster whose external-dns set its own `txtPrefix` or wildcard word (`extdns-%{record_type}.`, `wildcard`) gets no twins, and the adopter hands its records over by hand, as the runbook says. The bridge's names (`_%{record_type}-owner.`, `_wildcard`, owner `<c>-<p>`) are fixed, and sync gets no setting or flag for another prefix. (Ahmed, 2026-12-20, after reading a real v0.1 project.) Why: a setting for a move made once per cluster is a name adopters' files would carry for good. Rejected: external-dns's own owner migration (covers the owner, not the prefix); the bridge keeping v0.1's names: in a zone others write too, only the underscore prefix keeps an ownership record off a real name.
- **D.** **The CLI holds external-dns's ownership names** and renders them. (2026-12-19.)
- **E.** **Nothing moves a cluster's names from a parent zone into its own.** (Ahmed, 2026-12-20.) Why: the goal is who manages DNS, not where names live, and no real project has the shape. Rejected: copying the records before the delegation (2026-12-19's form): three review rounds found a new race each time, since another writer owns the parent while sync copies. Rejected: a refusal to delegate over the parent's records: the gap until the bridge re-makes them is accepted.
- **F.** **The resources leave the state by `tofu state rm`, from the addresses `dns.tf` declares,** each printed with its provider ID first. (Ahmed, 2026-12-20.) Why: the mapping is one to one and, with the IDs, can be reversed by `tofu import`. Rejected: `dns-removed.tf`.
  - **A `moved` block's `from` is never removed;** a state that still holds one stops the run before anything changes, and a `moved` block must move to a `resource` `dns.tf` declares. (Ahmed, after review round 1 of the rebuild.) Why: an unapplied move is the adopter's root not at rest, not sync's to resolve, and once `dns.tf` is deleted with its `moved` block, the `from` the state still holds has no configuration and a plan would destroy it; with no plan in the takeover run, this stop is the only thing that catches it. Rejected: removing the `from` with the resources (the build's first form): the dry run's plan failed on it.
- **G.** **Sync refuses an OpenTofu plan that deletes a DNS resource,** on every cluster. (2026-12-19.)
- **H.** **Taken-over zones are not marked as autark8s's.** (2026-12-19.)
- **I.** **ADI's grant list names every writer, flagged by who made it.** (2026-12-19; built in #802.)
- **The person states DNS by hand;** sync suggests nothing from the state. (Ahmed, 2026-12-20.)
