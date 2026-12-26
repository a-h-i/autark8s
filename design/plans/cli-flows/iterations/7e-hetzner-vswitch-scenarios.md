Status: approved 2026-12-22

# Manage a Hetzner vSwitch (#442, 7e)

Use `autark8s vswitch add <name> [--cluster ...] [--vlan ...]` locally.
Only its explicit `--hetzner` import and the following commands use Robot.

- `autark8s hetzner vswitch list`
- `autark8s hetzner vswitch status <name>`
- `autark8s hetzner vswitch sync <name> [--apply]`
- `autark8s hetzner vswitch delete <name> [--apply]`

Read 3 and 5–17d individually as critical cases. Ahmed approved A–F and amendments D1–D3.

## Declare, import and inspect

1. Given a project without Robot credentials, when I add a network with or without a cluster, then the existing offline allocation and validation rules apply. An explicit valid free VLAN is kept. No ordinary topology or cluster operation contacts Robot or starts a provider sync.
2. Given exactly one active Robot network named blue even alongside cancelled predecessors, when I add blue with `--hetzner`, then I get its confirmed `provider_id`, VLAN and ordered subnets locally. With `--cluster ci` I also get ci attached locally. Robot membership stays untouched.
3. Given `--hetzner` together with `--vlan`, an existing local declaration, no active match or multiple active matches, conflicting local ID or VLAN, or invalid cluster association, when I import, then I see the conflict and neither side changes. A miss never falls back to local allocation.
4. Given networks in different states, when I list, then I can distinguish each by name, ID, VLAN and state. When I request status for blue by its unique active name, even without a local declaration, then I see its identity, subnets, cancellation state and each server’s identity and readiness. Neither read writes anything.

## Preview and reconcile

5. Given any proposed change, when I sync or delete without `--apply`, even in a terminal, then I see the target and every planned local and remote change without prompts or writes. Apply checks current state again and shows what it will do. No previous preview authorizes a write.
6. Given local blue on VLAN 4012 without an ID and no Robot conflict, when I apply sync, then Robot gets one blue on 4012. The project records its confirmed ID and sync uses that network for membership. Repeating after convergence reports no changes and writes nothing.
7. Given no local declaration, a new declaration missing its VLAN, or an unbound declaration sharing a name with an active Robot network, when I sync, then I see why it cannot proceed. Nothing is created, adopted or overwritten.
8. Given blue is bound to 42 but 42 is missing, cancelled or points at a different name, when I sync or delete, then the command identifies the stale binding and refuses writes, even if another ID now owns blue. The declaration stays intact. No replacement is created or targeted.
9. Given Robot changed the VLAN and reports subnets B, C, A where the project has A, B, when I apply sync, then the project has Robot’s confirmed ID, VLAN and current subnet details in order A, B, C. Comments, unrelated ordering, clusters and address assignments survive. Robot receives no edits to these fields.
   - **9a.** Given IPv4 subnets A, B, C and D in that order and Robot has removed unused B, when I preview or apply sync, then both warn that C moves from routing table 212 to 211 and D from 213 to 212. Each warning names the subnet by CIDR and tells me to reapply the affected nodes’ configuration. Preview leaves the project unchanged. Apply removes B and keeps A, C and D in order.
10. Given refresh would duplicate a local VLAN or strand an assigned address outside its subnet, when I preview or apply sync, then it refuses before any local or Robot write and identifies the affected network or address.
11. Given ci uses hosts A and B, prod uses B and C, and Robot has B, D and E where E has no project entry, when I preview sync, then I see additions A and C and removals D and E individually identified. One `sync --apply` sends A and C in one addition request. Immediately on acceptance it sends D and E in one removal request without waiting for readiness. Each nonempty phase uses one form with repeated `server[]` numbers. Empty phases send nothing. Once Robot finishes, exactly A, B and C remain. B stays connected throughout.
12. Given missing, null or malformed clusters, a missing cluster, an empty or malformed host list, a missing host, provider ID or IPv4, an ambiguous server identity or a host whose provider ID and IPv4 identify different servers, when I sync, then I see which reference failed and nothing changes. A partially resolved union never authorizes removals.
13. Given explicit `clusters: {}`, when I apply sync to a new declaration, then it creates an empty network. On an existing network, even immediately after a clusterless import, preview and apply warn that all servers will disconnect and list each server. Apply queues removal of every member, including those outside the project.

## Failures and cancellation

14. Given missing credentials, denied access or incomplete or unreadable provider observations, when I request a Robot operation, then it fails with a safe reason before acting on uncertain data. No credentials or raw provider replies appear. An unreadable list never means an available name or zero members.
15. Given Robot accepts every membership request for blue, when I apply, then the command reports each accepted change as queued, prints `autark8s hetzner vswitch status blue` to check readiness and exits successfully without sleeping or polling. No second sync is needed.
    - **15a.** Given only servers in process need attention, when I rerun apply, then it succeeds with status guidance. It neither guesses which way a change is going nor resubmits it.
    - **15b.** Given the addition batch in 11 is refused or loses its reply, when I apply, then I see A and C together as refused or uncertain respectively and D and E as unattempted. The command fails without retrying or assigning individual outcomes within a batch.
    - **15c.** Given Robot accepts the additions then refuses removals with `409 VSWITCH_IN_PROCESS`, when I apply, then I see A and C queued, D and E refused as busy and instructions to check status and rerun once ready. The command exits unsuccessfully without polling or retrying. A lost removal reply leaves the entire removal batch uncertain.
    - **15d.** Given some members are still in process and other changes remain, when I rerun apply, then it fails without writes and identifies the outstanding work. Once ready, a fresh apply submits only confirmed remaining differences.
    - **15e.** Given a failed or unknown server state, when I sync, then it identifies the problem and refuses writes.
16. Given creation succeeded but its reply was lost or the local save failed, when I rerun sync, then it reports the conflict and recovery steps without duplicating or silently binding the network. A confirmed ID saved before a later failure remains usable.
17. Given ingress lacks a matching local binding or still has cluster references, when I preview or apply delete, then I see the reason and neither side changes.
    - **17a.** Given ingress is bound to active ID 42 without cluster references, when I preview delete, then I see immediate cancellation of 42, its VLAN, every affected server and subnet and deletion of `topology/vswitches/ingress.yaml`. Apply shows the same impact and requests immediate cancellation of 42 once. Only after Robot confirms cancellation does it remove that file, provided it is unchanged. Nothing else is deleted locally.
    - **17b.** Given Robot accepted immediate cancellation, when a fresh read confirms ID 42 and name ingress marked cancelled, or detail for 42 returns `404 NOT_FOUND` and a complete successful fresh list omits 42, then cleanup may proceed. A different ID with the same name is never targeted. A failed or lost cancellation reply, absence alone, an active target, conflicting identity or incomplete or failed evidence leaves the file intact. I see what to verify without a blind retry.
    - **17c.** Given Robot confirms cancellation but the declaration changed, was replaced even with identical contents or cannot be removed, when cleanup runs, then it preserves the file and reports partial failure with the cancelled ID, exact path and manual recovery guidance. Retrying never resubmits cancellation for the cancelled ID.
    - **17d.** Given cleanup succeeded and only cancelled predecessors named ingress remain, when I run `autark8s vswitch add ingress` then `autark8s hetzner vswitch sync ingress --apply`, then I get a fresh network with a confirmed ID distinct from every predecessor. No old binding is reused.

## Cutover and documentation

18. Given rescue has moved in #945, when I install the new release, then `autark8s-robot` is retired. Help and generated references expose the commands above without standalone create, pull or manual membership commands.
19. Given I follow create-cluster or add-host-to-cluster, when I reach private networking, then the main procedure works with my own provider. Optional Hetzner tabs or a linked guide cover declaration and creation, import, normal sync after ordering a subnet, every removal including unmanaged servers, readiness and immediate cancellation. The guide warns that syncing an explicit empty cluster map after import removes all members and explains how to repair stale identities. It shows one apply queuing additions then removals before replacements are ready, explains the connectivity risk and uses `autark8s hetzner vswitch status blue` to check readiness. It distinguishes full acceptance from a busy refusal, explains batch outcomes and shows when to rerun after readiness. It shows the table changes in 9a, how to reapply affected node configuration and why an assigned address blocks subnet removal. Topology and troubleshooting link to the same guidance.
20. Given I used the script, when I read the migration guidance and new release note, then I can replace create and pull, refresh a bound network, move membership changes into topology and preview sync or cancellation before applying. The guide walks through 17–17d, including the binding and cluster checks, the full preview with the local path, both ways to confirm cancellation before local deletion, how to verify uncertain cancellation or recover failed cleanup without blind retries, and how to recreate ingress with a new ID. Historical release notes remain intact.

## Approved decisions

- **A. Import and reads (approved by Ahmed).** Reject `--hetzner` with `--vlan` to avoid two sources of truth. Allow status by unique remote name without a declaration, checking any local binding first. For name lookup ignore cancelled predecessors and require one active match. Never redirect a bound ID.
- **B. Empty membership (approved by Ahmed).** Only an explicit empty cluster map authorizes empty membership. See 12–13.
- **C. Identity (approved by Ahmed).** Each project host’s provider ID and IPv4 must identify the same unique Robot server. Stale or conflicting bindings require explicit repair before retry. Extra Robot members need no local declaration to be removed.
- **D. Subnet removal (approved by Ahmed).** Remove unused subnets at any position. Preview and apply warn for every shifted IPv4 subnet as in 9a under [topology rule A8](../../../../docs/project/topology.md#vswitchesnameyaml-one-per-vswitch). Scenario 10 still protects assigned addresses.
- **E. Membership requests (approved by Ahmed).** Save confirmed provider fields first. Queue removals once Robot accepts additions. Success means all requests were accepted. Check readiness separately with status. See 11 and 15–15e for pending work and recovery.
- **F. Cancellation (approved by Ahmed).** Require a matching binding and no cluster references. Preview both sides. Request immediate cancellation once on apply and remove only the unchanged declaration after confirmation. Follow 17–17d for recovery and name reuse.

## Acceptance evidence still needed

Exercise the CLI against disposable projects and a shared fake Robot, comparing complete project changes and provider effects. Walk the published procedures and installed help. Test protection and access to isolated Robot resources remain unverified.

Only a separately authorized disposable network and servers can demonstrate real identity matching, asynchronous readiness, subnet data and cancellation timing. Preview before and after each change and verify cleanup. Keep ambiguous replies and destructive failure injection in the fake.
