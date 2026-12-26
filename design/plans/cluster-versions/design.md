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

- **The file states the version.** `autark8s cluster upgrade <cluster>` brings the cluster to it with `talosctl upgrade-k8s`, on one control plane and always with `--to`, whose default is a newer minor.
- **The dry run is `talosctl`'s own, with its image pre-pull.** It prints each component's change on each node, pulls the new images onto every node, and applies each control plane's machine config again, with no image changed.
- **The order is bump, upgrade, sync.** The sync after the upgrade changes no running node and writes the new version into each node's config ISO.
- **OpenTofu takes no part:** `talos_cluster` ignores changes to `kubernetes_version`, and `talos_machine` already ignores the component images' tags.

What the spikes showed, with its evidence, is in [findings.md](findings.md).

## Iterations

Each is one pull request, proven live. An iteration's detail is written when the one before it is accepted.

1. **`cluster upgrade`: the dry run, then the upgrade.** Kubernetes only, with a limit of 10 minutes on each node's step, since a kubelet that does not come back makes `talosctl` wait without one. When it stops it says what is done on each node, and running it again carries on from there. With it: `ignore_changes` on `talos_cluster`, a procedure page, which also says how to look at a kubelet that does not come back, and the release notes.
   - **1b, right after it: a CI job guards the recorded output.** It runs `talosctl` itself on a docker cluster with one control plane, and compares its step lines, refusals, interrupt messages and exit codes with the recording the Go tests use. It runs when the `talosctl` pin, the recording or the job changes ([findings](findings.md#a-job-that-guards-the-recorded-output)).
2. **Sync guards the gap:** while the images in a node's machine config differ from the file's version, it refuses a plan that changes a machine config beyond the version or adds a node, and says to run the upgrade. A sync that carries only the bump goes through: its plan keeps each machine's `machine_configuration_hash`. While the images still differ, it prints that the cluster's running version differs from the file's, and to run `autark8s cluster upgrade <cluster>`. The sync after the upgrade has the same plan and prints nothing.
3. **Checks before the upgrade:** etcd is healthy and every node is Ready. `talosctl`'s upgrade alone fails on a control plane whose kubelet is dead after 5 minutes, without naming the kubelet. The dry run of iteration 1 comes first and should fail at once, with the node and `kubelet is not healthy` ([`kubelet.go#L90`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go#L90), source read, not run), which leaves less to do here.
4. **Verification after:** every node is Ready on the new version.
5. **A view of the version each node runs.**
6. **An etcd snapshot before the upgrade,** from [the snapshot procedure](../../../docs/procedures/take-an-etcd-snapshot.md), once taking and restoring one are commands.
7. **Minor upgrades,** proven live from v1.36 to v1.37.
8. **The CLI knows the Kubernetes versions it supports,** and warns, never refuses, when a cluster is outside them or behind.

**Until iteration 2,** a sync between the bump and the upgrade that carries another machine config change gives every node the new images at once, with no order, wait or check, and a node added then joins on a kubelet newer than the API server. A sync that carries only the bump upgrades nothing and doesn't say so. The procedure page of iteration 1 says to run the upgrade right after the bump, and the release note that sync no longer upgrades.

**Not checked yet:** a recovery of a control plane with `ignore_changes` in place, a control plane replaced between the bump and the upgrade, a node reinstalled from its ISO, and a large cluster.

## Deferred until after Kubernetes

Talos upgrades get their own discovery. What was proposed for them, not decided:

- **Talos:** one version per cluster, with room for an optional value per node pool, never per node.
- **Checks:** Kubernetes within the range the cluster's Talos release supports, and both versions within the range the platform release supports.
- **The upgrade** goes one node at a time, control planes first, waits for each node to be healthy, and carries on when run again after a stop.
- **Spikes it needs:** `talosctl upgrade` on one worker against `talos_machine` with `drain_on_upgrade`; control planes one at a time with etcd's health checked; a cluster that can't fit its pods once a node is cordoned; draining a node whose pods hold TopoLVM volumes; a minor upgrade whose config contract changes; a failed upgrade and `talosctl rollback`.
