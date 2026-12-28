Status: approved 2026-12-28

# `cluster upgrade` verifies the cluster after the upgrade: scenarios

Iteration 4 of [the plan](../design.md#iterations). After an upgrade that succeeded, `autark8s cluster upgrade <cluster>` reads the cluster once more and says in its own words whether the outcome happened: every node `Ready` on the new version.

- **What the adopter types does not change.** No new flag.
- **It reuses [the check of etcd and the nodes](../../../kubernetes-upgrades.md#the-check-of-etcd-and-the-nodes):** the same reads, the same lines, the same time limit. It adds the version each node's kubelet reports.
- **It is the same check in the code,** called once more, and [one serializer prints its state](../decisions.md#the-check-returns-a-state-and-one-serializer-prints-it) at every point.
- **It is small on purpose.** `talosctl` already waits on each node for its kubelet to restart and its node to update, so this mostly confirms. What it adds is a node that passed its step and broke later in the run, and a statement of our own.

## The rule

**After an upgrade that succeeded,** the command reads once: etcd's health on every control plane of the file, and the nodes Kubernetes lists, with each node's `Ready` and kubelet version. It does not wait and asks nothing twice. Each read has 20 seconds.

**The lines:**

| What it reads                                          | Line                                                                          | Where           |
| ------------------------------------------------------ | ----------------------------------------------------------------------------- | --------------- |
| every listed node is `Ready` and on the file's version | `all 4 nodes of small are Ready on Kubernetes v1.37.4`                        | standard output |
| a node's kubelet is on another version                 | `small-worker-1 (10.32.1.11) runs Kubernetes v1.37.3`                         | standard error  |
| a node's `Ready` is not true                           | `small-worker-1 (10.32.1.11) is not Ready`                                    | standard error  |
| etcd not healthy, or not running                       | `etcd is not healthy on small-cp-2 (10.32.1.12)`                              | standard error  |
| etcd's health could not be read                        | `could not read whether etcd is healthy on small-cp-3 (10.32.1.13): <reason>` | standard error  |
| the nodes could not be read                            | `could not read whether the nodes of small are Ready: <reason>`               | standard error  |

- **The order:** etcd first, then the nodes in the file's order, a node's `is not Ready` before its `runs Kubernetes`. The line on standard output comes last, directly above the command's last line.
- **The number** is the nodes Kubernetes lists. A node of the file that Kubernetes doesn't list is not a finding, as before the upgrade.
- **The line on standard output is about the nodes only.** It is printed whenever the nodes could be read and every one is `Ready` on the version, whatever etcd's read says.

**The exit code** (maintainer, 2026-12-28):

- **A kubelet on another version is exit 1.** The outcome did not happen, so the command does not say `upgraded`. Its last line is ``small is not on Kubernetes v1.37.4 on every node: run `autark8s cluster upgrade small` again``.
- **Anything else is exit 0,** with the usual last line: a node that is not `Ready`, an etcd member that is not healthy, a read that failed. The upgrade happened; the cluster's health is reported and not judged.

## Scenarios

The cluster is `small`: control planes `small-cp-1` to `small-cp-3` and `small-worker-1`, upgraded from v1.37.3 to the file's v1.37.4, unless a scenario says otherwise. The addresses are `10.32.1.10`, `.12`, `.13` and `.11`.

**1. A healthy cluster is confirmed**

- **Given** the upgrade succeeded, every node is `Ready` with its kubelet on v1.37.4, and etcd is healthy on every control plane
- **When** the upgrade ends, after a yes or with `--apply`
- **Then** the output ends with:

  ```text
  all 4 nodes of small are Ready on Kubernetes v1.37.4
  upgraded small to Kubernetes v1.37.4: run `autark8s cluster sync small` next
  ```

- **And** nothing is on standard error from the check, and the exit code is 0
- **Level:** Go test; container test; live on VMs

**2. A kubelet on another version fails the run**

- **Given** the upgrade succeeded and `small-worker-1` is `Ready` with its kubelet on v1.37.3
- **When** the upgrade ends
- **Then** I see, in this order:

  ```text
  small-worker-1 (10.32.1.11) runs Kubernetes v1.37.3
  autark8s: small is not on Kubernetes v1.37.4 on every node: run `autark8s cluster upgrade small` again
  ```

- **And** the exit code is 1, and neither the `all 4 nodes` line nor the `upgraded` line is printed
- **Level:** Go test

**3. A node that is not `Ready` is reported, and the run succeeds**

- **Given** the upgrade succeeded, every kubelet is on v1.37.4, and `small-worker-1` is not `Ready`
- **When** the upgrade ends
- **Then** `small-worker-1 (10.32.1.11) is not Ready` is on standard error, the `all 4 nodes` line is not printed, and the `upgraded` line is
- **And** the exit code is 0
- **Level:** Go test

**4. An unhealthy etcd member is reported, and the run succeeds**

- **Given** the upgrade succeeded, every node is `Ready` on v1.37.4, and etcd is not healthy on `small-cp-2`
- **When** the upgrade ends
- **Then** `etcd is not healthy on small-cp-2 (10.32.1.12)` is on standard error, followed by the `all 4 nodes` line and the `upgraded` line
- **And** the exit code is 0
- **Level:** Go test

**5. A node that is not `Ready` and on another version gets both lines**

- **Given** the upgrade succeeded and `small-worker-1` is not `Ready` with its kubelet on v1.37.3
- **When** the upgrade ends
- **Then** I see `small-worker-1 (10.32.1.11) is not Ready`, then `small-worker-1 (10.32.1.11) runs Kubernetes v1.37.3`, then scenario 2's last line
- **And** the exit code is 1
- **Level:** Go test

**6. The nodes can't be read**

- **Given** the upgrade succeeded and the read of the nodes fails or passes 20 seconds
- **When** the upgrade ends
- **Then** `could not read whether the nodes of small are Ready: <reason>` is on standard error, the `all 4 nodes` line is not printed, and the `upgraded` line is
- **And** the exit code is 0: a read that failed is no finding
- **Level:** Go test, for a failure and for the limit

**7. etcd's health can't be read on one control plane**

- **Given** the upgrade succeeded, every node is `Ready` on v1.37.4, and `small-cp-3` does not answer the read of its services
- **When** the upgrade ends
- **Then** the `could not read whether etcd is healthy on small-cp-3 (10.32.1.13)` line is on standard error, followed by the `all 4 nodes` line and the `upgraded` line
- **And** the exit code is 0
- **Level:** Go test

**8. A run that carries on is verified the same way**

- **Given** an earlier run stopped halfway, and this run finishes the upgrade
- **When** the upgrade ends
- **Then** as scenario 1
- **Level:** Go test; the dev platform's `upgrade` stage already interrupts and carries on

**9. An interrupt during the read ends it quietly**

- **Given** the upgrade succeeded and a read hangs
- **When** I press Ctrl-C
- **Then** no line of the check is printed, the `upgraded` line is, and the exit code is 0
- **Level:** Go test

**10. The file's version is written without the `v`**

- **Given** the cluster's file says `1.37.4` and every kubelet reports `v1.37.4`
- **When** the upgrade ends
- **Then** as scenario 1: the versions are compared, not their spelling
- **Level:** Go test, if the file accepts both spellings; otherwise this scenario is dropped, and the builder says so

**11. Nothing is verified when nothing was upgraded**

- **Given** any cluster
- **When** I answer no, run outside a terminal without `--apply`, or the dry run or the upgrade fails or is interrupted
- **Then** the output is what it is today, line for line
- **Level:** Go test: the existing tests pass unchanged

## What stays as it is

- `cluster sync`, the dry run, the check before the question, the question, the time limit of a step, the interrupt of an upgrade, and what a failed upgrade prints.
- The `upgraded` line's words.

## How they are shown

No separate acceptance test: each outcome fits in a few lines, and the builder's tests state it. Review reads them against this page. Read scenarios 1, 2, 3 and 9 one by one.

- **Go tests** with a fake `talosctl` and a fake `kubectl`: every scenario.
- **The container test** (`mise-tasks/tests/manage-clusters/upgrade-containers`): its upgrade expects scenario 1's two last lines. No new fault is made in it.
- **Live on the dev platform:** the existing `upgrade` stage, to show scenario 1 on VMs with Cilium, for the run that carries on too.

**Not automated, and not shown live:**

- **Scenario 2:** nothing we know makes `talosctl` report success with a kubelet left behind. The Go test holds the line and the exit code.
- **Scenarios 3 and 4 on real nodes:** the fault would have to appear between a node's last step and the end of the run. The lines are iteration 3's, which the container test shows before the upgrade.

## What the builder verifies first

1. **The kubelet's version** is `status.nodeInfo.kubeletVersion` in the `kubectl get nodes --output json` the check already reads. Seen in the recording (`cli/internal/upgrade/testdata/kubectl-get-nodes.json`), not compared with a version yet.
2. **A node is `Ready` when `talosctl` reports success.** The recording shows `waiting for kubelet restart` and `waiting for node update` for each node; whether the second waits for `Ready` is not read. Run the container upgrade several times and read the nodes directly after: if a node is ever not `Ready` then, stop and tell the line lead before adding a wait.
3. **Whether the cluster's file accepts the version with and without `v`,** for scenario 10.
4. **What a second `cluster upgrade` does with a kubelet left behind,** as far as the source says: scenario 2's last line tells the adopter to run it again. If it would not help, stop and tell the line lead.

## Not covered

- The versions of the API server, the controller manager and the scheduler: `cluster sync` reads them from each machine config before it applies ([sync guards the gap](../../../kubernetes-upgrades.md#sync-guards-the-gap)).
- A fault that appears after the command ends.
- Pods that are not ready, a cordoned node, a full disk and memory pressure.
- A node of the file that Kubernetes doesn't list.

## What the pages say

- **[The procedure](../../../../docs/procedures/upgrade-kubernetes.md):** the expected last lines, and what a `runs Kubernetes` line means and what to do then.
- **[The design page](../../../kubernetes-upgrades.md):** the check also runs after a success, what it adds, and the one case that changes the exit code, with the reason.
- **`cluster upgrade --help`:** that it verifies the nodes after the upgrade.
- **A release note:** `Changed`: the command prints a new line and can exit 1 after an upgrade `talosctl` reported as done.
