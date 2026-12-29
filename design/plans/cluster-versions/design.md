# Design

Status: approved 2026-12-25

What is wanted is in [the outline](outline.md); why each choice was made is in [the decisions](decisions.md).

## How versions work today

- **One version of each per cluster:** `talos_version` and `kubernetes_version` in `topology/clusters/<cluster>.yaml`.
- **Kubernetes is upgraded by `autark8s cluster upgrade`** ([how and why](../../kubernetes-upgrades.md)). It checks that every node is `Ready` and etcd healthy, and refuses nothing. `cluster sync` does not look at the versions the nodes run.
- **A Talos bump upgrades every node in one apply;** one node at a time only with `-target`, by hand ([Upgrading Talos](../../../docs/procedures/upgrade-talos.md)).
- **Upstream's upgrade refuses a skipped minor and a Kubernetes version the nodes' Talos does not support.** Nothing checks the versions a platform release supports.
- **No command shows each node's version.**

What the spikes showed, with its evidence, is in [findings.md](findings.md).

## Iterations

Each is one pull request, proven live. An iteration's detail is written when the one before it is accepted.

After iteration 3 they are built in this order: 4, 9, 10, 12, 7, then [Talos upgrades](#talos-upgrades), then 5 and 8 ([why](decisions.md#the-order-after-iteration-3)). 6 and 11 are designed with Talos.

1. **`cluster upgrade`: the dry run, then the upgrade** is built ([how and why](../../kubernetes-upgrades.md)).
   - **1b: a container test guards the recorded output.** It runs `autark8s cluster upgrade` on three control planes and a worker in rootless podman, from an earlier patch of the fixture's minor, pinned in the test, checks every component's version, and compares `talosctl`'s step lines with the recording the Go tests use ([decision](decisions.md#the-guard-of-the-recorded-output-is-a-container-test), [findings](findings.md#cluster-upgrade-on-talos-nodes-in-rootless-containers)).
   - **The dev platform's [`upgrade` stage](../../../docs/contributing/dev-platform-tests.md#the-upgrade-stage) stays the live proof** of what containers can't show: what `cluster sync` does before and after an upgrade, VMs with their config ISOs, and Cilium. The interrupt and the resume are also run there only. The refusals are covered by the Go tests' recording only.
2. **Sync guards the gap** is built and removed again by iteration 9 ([how and why](../../kubernetes-upgrades.md#sync-does-not-look-at-the-nodes-versions)).
3. **Checks of our own, with our own messages** is built ([how and why](../../kubernetes-upgrades.md#the-check-of-etcd-and-the-nodes)).
4. **Verification after** is built ([how and why](../../kubernetes-upgrades.md#after-a-successful-upgrade)).
5. **A view of the version each node runs.** The reminder of an upgrade still to be run, on a sync with nothing to do, belongs here.
6. **An etcd snapshot before the upgrade,** from [the snapshot procedure](../../../docs/procedures/take-an-etcd-snapshot.md), once taking and restoring one are commands.
7. **Minor upgrades,** proven live from v1.36 to v1.37. A spike ran it on containers and VMs with nothing changed ([findings](findings.md#a-minor-upgrade-from-v136-to-v137)).
8. **The CLI knows the Kubernetes versions it supports,** and warns, never refuses, when a cluster is outside them or behind. The platform's own components declare theirs as semver ranges ([decision](decisions.md#the-platforms-own-components-declare-the-kubernetes-versions-they-support)).
9. **The guard of the gap leaves `cluster sync`** is built ([how and why](../../kubernetes-upgrades.md#sync-does-not-look-at-the-nodes-versions)).
10. **A guard from upstream's version skew policy** in `cluster sync` ([what it holds](decisions.md#what-the-guard-from-the-policy-holds-in-cluster-sync); the policy and the order are in [the design page](../../kubernetes-upgrades.md#the-policy-it-follows)). When a plan makes a node or changes a running node's machine config, sync reads the versions the API servers and kubelets run. A node made from the file goes through unless its kubelet would be a minor ahead of an API server. A config change with the file ahead goes through within a minor, with a line that says so, and is refused across one. The plan is judged whole ([scenarios](iterations/10-sync-skew-guard-scenarios.md)).
11. **An upgrade that attempts to drain each node first,** for those who want it ([decision](decisions.md#syncs-guards-follow-upstreams-version-skew-policy)).
12. **`cluster sync` runs the upgrade as a step** where iteration 10 refuses, as part of its plan and with no question of its own ([decision](decisions.md#what-the-guard-from-the-policy-holds-in-cluster-sync)). It is built right after 10.

**Not checked yet:** a recovery of a control plane with `ignore_changes` in place, a control plane replaced between the bump and the upgrade, a node reinstalled from its ISO, and a large cluster.

## Talos upgrades

They come after minor upgrades, and their discovery runs beside the iterations. The first two spikes say a command that drives `talosctl upgrade` can do it, once `talos_machine` ignores a change of its image, and that the command has to check etcd and the nodes itself and take one node at a time ([findings](findings.md#a-talos-upgrade-with-talosctl-outside-opentofu)). A third spike on failures says the command reads each node's version and schematic itself, names what blocks a drain, sets its own limit on a reboot, and takes one worker first ([findings](findings.md#when-a-talos-upgrade-fails-and-the-way-back)). What was proposed for them, not decided:

- **Talos:** one version per cluster, with room for an optional value per node pool, never per node.
- **Checks:** Kubernetes within the range the cluster's Talos release supports, and both versions within the range the platform release supports.
- **The upgrade** goes one node at a time, control planes first, waits for each node to be healthy, and carries on when run again after a stop.
- **Spikes it needs:** `talosctl upgrade` on one worker against `talos_machine` with `drain_on_upgrade`; control planes one at a time with etcd's health checked; a cluster that can't fit its pods once a node is cordoned; draining a node whose pods hold TopoLVM volumes; a minor upgrade whose config contract changes; a failed upgrade and `talosctl rollback`.
