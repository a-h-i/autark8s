# Talos and Kubernetes versions: plan

A plan, not a description of the repo: nothing here is built yet.

**Goal:** an adopter changes a cluster's Talos or Kubernetes version in its file and runs one command, which upgrades the cluster node by node, safely, and can be run again after it stops partway.

**Tracked in:** [#527](https://github.com/a-h-i/autark8s/issues/527).

**Guided by:** [the project model](../../the-project-model.md): a version is something you state; what it entails follows from it; the upgrade is what acts.

**State:** not started. It is picked up after [the CLI plan](../cli-flows/README.md) is done and the [dev platform](../dev-platform/README.md) runs a cluster end to end. Spikes on the dev platform come first (below); the design is written from their findings.

## How versions work today

- **One version of each per cluster.** `talos_version` and `kubernetes_version` are required in `topology/clusters/<cluster>.yaml`. Nothing sets a version per node pool or per node. Clusters already differ from each other: each has its own file, and Renovate bumps each one.
- **A Talos bump upgrades every node in one apply.** OpenTofu turns `talos_version` into the installer image of each node's `talos_machine`, which drains and upgrades the node. A plain apply upgrades every node; [Upgrading Talos](../../../docs/procedures/upgrade-talos.md) gets one node at a time only with `-target`, by hand.
- **No Kubernetes upgrade procedure.** A `kubernetes_version` change reaches the machine config and `talos_cluster`. What the provider does with it, against what `talosctl upgrade-k8s` does, is unverified.
- **No compatibility checks:** not the Kubernetes versions a Talos release supports, not one minor version at a time, not the versions a platform release supports. The `talosctl` and `kubectl` a project uses come from its release, and nothing ties them to a cluster's versions.
- **No command shows each node's version,** or that an upgrade stopped halfway.

## Proposed direction

Proposed, not decided: the spikes settle the mechanism.

- **What you state:**
  - Kubernetes: one version per cluster. Kubernetes tolerates a mixed state only during an upgrade, so it is not something to declare.
  - Talos: one version per cluster, with room for an optional per-pool value later, for a canary pool or hardware that needs another release's extensions. The field can be added without breaking anything.
  - Never per node. A node is an instance of its pool, so a node on another version is a state to finish, not a fact to state.
- **What follows,** as `check` rules:
  - Kubernetes is within the range the cluster's Talos release supports.
  - A version change moves one minor version at a time, compared with the last committed value.
  - Both versions are within the range the platform release says it supports: a small file in the release, which also covers its `talosctl` and `kubectl`.
- **What acts:** `cluster sync` performs the upgrade as a rolling action, not a separate `upgrade` command.
  - It compares the stated version with each node's.
  - The dry run lists each node with its current and new version, in order, control planes first.
  - `--apply` upgrades one node at a time and waits for it to be healthy before the next, then Kubernetes.
  - A run that stops partway carries on from what the nodes report when run again.
- **The alternative** is a separate `cluster upgrade` command, keeping `sync` to config and infrastructure. It is simpler to build, but the operator has to know which command a version change needs, and `sync` after a bump would either upgrade every node at once or have to refuse. The spikes may favour it if an upgrade's waits and checks don't fit `sync`'s plan, then apply.

## Spikes

On local VMs on the dev platform. Each spike records its question, setup, what was run, what happened and its findings; the findings are then consolidated by topic, and the design is written from them.

0. **A base cluster** at an older Talos and Kubernetes, with data disks, TopoLVM and test workloads: a Deployment with a PodDisruptionBudget, a StatefulSet on a TopoLVM volume and a DaemonSet. About 3 control planes and 2 to 3 workers, sized to the workstation. The other spikes reuse it; it is rebuilt after the destructive ones.
1. **`talosctl upgrade` on one worker,** a patch release: what it cordons, drains and waits for. Then what `tofu plan` sees, and whether it still wants to change `talos_machine` or the host's install ISO.
2. **The OpenTofu path today** (`talos_machine` with `drain_on_upgrade`), compared with 1.
3. **Control planes,** one at a time with etcd's health checked, on 1 and on 3 control planes.
4. **Kubernetes:** `talosctl upgrade-k8s` compared with a `kubernetes_version` change through OpenTofu, and what OpenTofu sees after each.
5. **Capacity:** the cluster can't fit its pods once a node is cordoned. Pending pods, a PodDisruptionBudget blocking the drain, timeouts, and what could be detected beforehand.
6. **TopoLVM:** draining a node whose pods hold TopoLVM volumes, which can't move to another node. What the drain does, whether the pods return after the reboot, and the options: skip evicting them, accept the downtime, or refuse.
7. **A minor upgrade** whose config contract changes (v1.N to v1.N+1), with nodes on two versions meanwhile: what OpenTofu renders and applies.
8. **Failure:** an upgrade that fails partway, `talosctl rollback`, and what OpenTofu sees after.

## Open questions

- Whether a per-pool Talos version is needed at all.
- `cluster sync` or a separate `cluster upgrade` command (above).
- How the upgrade waits for a node: OpenTofu `-target` steps, or `talosctl upgrade` driven by the CLI.
- What an upgrade does with pods it can't move: TopoLVM volumes (spike 6) and a cluster without spare capacity (spike 5).
