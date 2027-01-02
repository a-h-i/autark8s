# Manage a Hetzner vSwitch

Inventory, status, import and empty vSwitch create/delete have been exercised against Robot. Membership changes, busy responses (`409 VSWITCH_IN_PROCESS`), empty `201` POST replies and name reuse are tested against fixtures only and still need live verification.

Work from the project root. Robot commands use the project's `accounts/hetzner-robot.sops.yaml`. Keep one writer for the topology and the network during each operation. Ordinary [private networking](put-a-cluster-on-a-vswitch.md) works offline from Robot.

## Declare or import

For a new network, choose a free VLAN from 4000 through 4091. Omit `--vlan` to take the lowest free one in the project. Verify that Robot has it free too.

```sh
autark8s hetzner vswitch list
autark8s vswitch add blue --cluster ci --vlan 4012
```

The declaration is local. The first applied sync creates blue and saves its confirmed ID before asking Robot to connect servers.

For an existing network, inspect it and import instead.

```sh
autark8s hetzner vswitch status blue
autark8s vswitch add blue --hetzner --cluster ci
```

Import needs one active network named blue and no local declaration. It copies the ID, VLAN and ordered subnets. Leave off `--vlan` and `--subnet`. Both forms accept repeated `--cluster` and neither changes membership.

**Omitting every cluster writes `clusters: {}`. Applying sync then disconnects every server, including servers outside the project.** After a clusterless import, add the clusters with `autark8s vswitch cluster add blue <cluster>...` before syncing unless you intend to empty it. A new empty network is allowed.

A cluster's public addresses come from those subnets, at Hetzner too: add them with `autark8s vswitch address add blue ci <address>/<prefix>...` once the file has the subnet.

## Review membership and apply

Check each cluster's `hosts` and each host's `provider_id` and IPv4 `address`. Compare both with the same server in Robot. Correct a stale number or address only after verifying ownership. Resolve duplicate identities first. A missing or malformed cluster map or host list cannot stand for an empty network.

```sh
autark8s hetzner vswitch sync blue
autark8s hetzner vswitch sync blue --apply
autark8s hetzner vswitch status blue
```

`sync` refuses a vSwitch with neither a `provider_id` nor a `vlan`.

The preview makes no changes. Running `--apply` reads both sides fresh once (it does not use a saved plan), prints the preview, checks that local files did not change during the run, and applies without prompting. When a local field changes, it writes `topology/vswitches/blue.yaml` anew with the confirmed local fields (so its spacing, comments and order may change). It then requests exactly the union of the clusters' hosts. For example, observability uses A and B, prod uses B and C, and Robot has B, D and E. One batch adds A and C. As soon as Robot accepts it, another removes D and E, even if E is unmanaged. B stays. **Replacements may still be connecting when removals start.** For continuity, add the new hosts first, sync and verify readiness before removing old hosts from the topology and syncing again.

Queued means accepted. Check status until all wanted servers show `ready` and the others disappear. After full acceptance no second sync is needed. Robot limits each write endpoint to 100 requests per hour.

- `sync` refuses a subnet from Robot, or an address block in the file, that breaks one of the [address rules A1 to A8](../project/topology.md#rules-the-module-checks), and changes neither side. `autark8s check` lists what is wrong in the file.
- A wrong subnet or gateway in the file is replaced with Robot's, so `sync` corrects it.
- If adding fails, removals stay unattempted. A refused batch or a lost response gives no proof of individual changes. Check Robot and status before a new preview.
- If Robot refuses removals with `409 VSWITCH_IN_PROCESS`, additions already queued stay queued. Check status and rerun sync once ready. The command exits unsuccessfully and never retries on its own.
- Robot's `in process` status does not say whether a server is being added or removed. Pending work alone succeeds. If other changes remain, sync holds them and exits unsuccessfully. Inspect failed or unknown states in Robot before proceeding.
- If creation is uncertain or the local save failed, list networks and verify the exact ID, name and VLAN in Robot. Preserve the existing file. Reconcile its `provider_id` manually only after checking its identity, clusters and assignments. A bound file never follows another network of the same name. For a stale binding inspect the old ID and any replacement before repairing the file. Preview again before applying.

## Refresh public subnets

Order the subnet in Robot, then use the same sync preview and apply. Review membership too. The file keeps surviving subnets in order and appends new ones. Move or release assigned address blocks (`autark8s vswitch address remove`) before dropping their covering subnet. A block outside all refreshed subnets stops the whole operation.

IPv4 routing tables start at 210. With A, B, C and D in order, removing unused B moves C from 212 to 211 and D from 213 to 212. IPv6 entries do not count. Review each CIDR warning. Reapply the node configuration for every affected cluster with `autark8s cluster sync <cluster>`, review its list before confirming and [check connectivity](../troubleshooting/cross-vswitch-connectivity.md). Verify public replies with `autark8s cluster prove public-reply <cluster> <hostname>`.

## Cancel and recreate a vSwitch

Move workloads and address assignments first. Take every cluster off with `autark8s vswitch cluster remove ingress <cluster>...`, which leaves `clusters: {}`. Check that its ID still belongs to active ingress. Cancellation affects all listed servers and subnets immediately.

```sh
autark8s hetzner vswitch delete ingress
autark8s hetzner vswitch delete ingress --apply
```

Before applying, verify the preview names ingress, its bound ID (for example 42), VLAN, every affected server and subnet, immediate cancellation and deletion of `topology/vswitches/ingress.yaml`. Apply repeats the preview and requests immediate cancellation once.

Preview and apply warn about each server marked `failed` or `in process`. Cancellation still affects every server. An unknown state blocks cancellation. If Robot refuses the request and still shows the vSwitch as active, the file stays in place. Check the network and server states in Robot before trying again.

Only fresh confirmation permits removal of the unchanged file, after Robot accepts the request or answers that the vSwitch is already cancelled or gone. Robot must show the same ID and name as cancelled, or return an explicit missing-ID response followed by a successful complete listing without that ID. A second `404` from the list endpoint leaves the file in place, even when the account normally reports an empty list that way.

If refused, uncertain or still active, keep the declaration. Check `autark8s hetzner vswitch list`, `autark8s hetzner vswitch status ingress` and ID 42 in Robot before taking further action. Never retry blindly. If cancellation succeeded but cleanup failed, compare the reported path with version control and confirm the cancelled ID. Preserve edits and replacements. Remove only the obsolete declaration manually. A retry against a cancelled binding refuses.

Saves and cleanup briefly move the original into a private `.autark8s-vswitch-*` directory beside the file. Stop editors and other writers first, including those holding the file open. After interruption inspect that directory for `original` and `new`, compare them with the current path and Robot, and recover missing work without overwriting a replacement. Keep recovery files out of commits. Use a local filesystem supporting hard links and a regular declaration without other links.

Once the old file is gone and only cancelled predecessors remain, create a fresh binding.

```sh
autark8s vswitch add ingress
autark8s hetzner vswitch sync ingress
autark8s hetzner vswitch sync ingress --apply
autark8s hetzner vswitch status ingress
```

Verify the new ID differs from 42 and all other predecessors.

## Moving from autark8s-robot

Replace `vswitch create` with local declaration and sync. Replace `pull` with import. There is no local-only `pull --force`: bound `sync --apply` refreshes `vlan` and `subnets` and also reconciles server membership (adding missing hosts and removing extra or unmanaged servers), so review the preview first. Replace manual add/remove commands with `autark8s vswitch cluster add` and `remove` and a reviewed sync. Use the new list and status commands above. Replace typed `--confirm` with the delete preview and explicit `--apply`.
