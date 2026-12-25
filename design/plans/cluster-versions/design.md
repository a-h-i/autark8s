# Design

Status: approved 2026-12-25

What is wanted is in [the outline](outline.md); why each choice was made is in [the decisions](decisions.md).

## How versions work today

- **One version of each per cluster:** `talos_version` and `kubernetes_version` in `topology/clusters/<cluster>.yaml`.
- **A `kubernetes_version` bump and `cluster sync` already upgrade Kubernetes,** through the provider's `talos_cluster` ([findings](findings.md)). It has no dry run and no check of the cluster's health, and nothing reads the version a cluster runs.
- **A Talos bump upgrades every node in one apply;** one node at a time only with `-target`, by hand ([Upgrading Talos](../../../docs/procedures/upgrade-talos.md)).
- **Upstream's upgrade refuses a skipped minor and a Kubernetes version the nodes' Talos does not support.** Nothing checks before that, and nothing checks the versions a platform release supports.
- **No command shows each node's version.**

## The upgrade

- **The file states the version.** `autark8s cluster upgrade <cluster>` brings the cluster to it with `talosctl upgrade-k8s`: a dry run first, then the upgrade.
- **OpenTofu takes no part:** `talos_cluster` ignores changes to `kubernetes_version`, and `talos_machine` already ignores the component images.

## Spikes

On the dev platform, before iteration 1 is specified. Their findings go to [findings.md](findings.md).

1. **`talosctl upgrade-k8s` on a patch bump,** v1.37.3 to v1.37.4, the dry run and then the upgrade: what each prints, how long it takes, and what a second run does after the first is interrupted. On the project's `talosctl`, 1.15.0. Also whether the dry run pulls images on the nodes, whether a wait can hang without a limit, and how the refusal of a skipped minor reads.
2. **`ignore_changes` on `talos_cluster`:** a new cluster still bootstraps, and after an upgrade and the file's bump, sync plans no change.
3. **A bump with another machine config change:** the file is bumped, the upgrade has not run, and a sync carries another change to the machine config. What happens to the nodes, what a node added in that gap starts on, and what a guard in sync would have to read.

## Iterations

Each is one pull request, proven live. An iteration's detail is written when the one before it is accepted.

1. **`cluster upgrade`: the dry run, then the upgrade.** Kubernetes only. With it: `ignore_changes` on `talos_cluster`, a procedure page and the release note.
2. **Sync guards the gap:** it refuses a machine config change, or a new node, while the cluster's running version differs from the file's, and says to run the upgrade.
3. **Checks before the upgrade:** etcd is healthy and every node is Ready. A skipped minor is refused upstream; ours comes first only if spike 1 shows that refusal is unclear.
4. **Verification after:** every node is Ready on the new version.
5. **A view of the version each node runs.**
6. **An etcd snapshot before the upgrade,** from [the snapshot procedure](../../../docs/procedures/take-an-etcd-snapshot.md), once taking and restoring one are commands.
7. **Minor upgrades,** proven live from v1.36 to v1.37.

**Until iteration 2,** a sync between the bump and the upgrade that carries another machine config change pushes the new images to every node. The procedure page of iteration 1 says to run the upgrade right after the bump.

## Deferred until after Kubernetes

Talos upgrades get their own discovery. What was proposed for them, not decided:

- **Talos:** one version per cluster, with room for an optional value per node pool, never per node.
- **Checks:** Kubernetes within the range the cluster's Talos release supports, and both versions within the range the platform release supports.
- **The upgrade** goes one node at a time, control planes first, waits for each node to be healthy, and carries on when run again after a stop.
- **Spikes it needs:** `talosctl upgrade` on one worker against `talos_machine` with `drain_on_upgrade`; control planes one at a time with etcd's health checked; a cluster that can't fit its pods once a node is cordoned; draining a node whose pods hold TopoLVM volumes; a minor upgrade whose config contract changes; a failed upgrade and `talosctl rollback`.
