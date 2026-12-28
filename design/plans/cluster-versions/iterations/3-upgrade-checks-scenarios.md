Status: draft

# `cluster upgrade` checks etcd and the nodes: scenarios

Iteration 3 of [the plan](../design.md#iterations). `talosctl`'s dry run refuses a node that doesn't answer and one whose kubelet is not healthy. It passes with an etcd member that is not healthy, and with a node that is not `Ready` while its kubelet is healthy ([findings](../findings.md#what-the-upgrades-dry-run-catches-on-an-unhealthy-cluster)). `autark8s cluster upgrade <cluster>` gets a check of its own for those two.

- **What the adopter types does not change.** No new flag.
- **The check reports and never refuses,** never changes the exit code and never changes what is upgraded.
- **It builds on [#1632](https://github.com/a-h-i/autark8s/pull/1632),** whose last line of a failed run repeats none of `talosctl`'s words.

## The rule

**The check is:** every node is `Ready`, and etcd is healthy on every control plane of the file.

**It runs** after the dry run, whether that passed or failed, and again after an upgrade that failed or was stopped at the time limit. It does not run after an interrupt or after an upgrade that succeeded.

**Which nodes:** every node Kubernetes lists, and every node of the file. A node is named as the command's other lines name it, `<name> (<address>)`, with the file's name. One the file doesn't have gets Kubernetes' name.

**The lines,** on standard error, one for each finding, etcd first, then the nodes, each group in the file's order:

| Finding                                    | Line                                                                          |
| ------------------------------------------ | ----------------------------------------------------------------------------- |
| etcd not healthy, or not running           | `etcd is not healthy on small-cp-2 (10.32.1.12)`                              |
| a node's `Ready` is not true               | `small-worker-1 (10.32.1.11) is not Ready`                                    |
| a node of the file Kubernetes doesn't list | `small-worker-1 (10.32.1.11) is not in the cluster`                           |
| etcd's health could not be read            | `could not read whether etcd is healthy on small-cp-3 (10.32.1.13): <reason>` |
| the nodes could not be read                | `could not read whether the nodes of small are Ready: <reason>`               |

`<reason>` is one line.

**The time limit:** each read has 20 seconds, the limit a node already has to answer. The reads of etcd and of the nodes run at once, and none is asked twice.

## Scenarios

The cluster is `small`: control planes `small-cp-1` to `small-cp-3` and `small-worker-1`, on v1.37.3, and its file says v1.37.4, unless a scenario says otherwise. The addresses are `10.32.1.10`, `.12`, `.13` and `.11`.

### Before the question

**1. A healthy cluster shows nothing new**

- **Given** every node is `Ready` and etcd is healthy on every control plane
- **When** I run `autark8s cluster upgrade small`, answering yes or no, with `--apply`, or outside a terminal
- **Then** the output is what it is today, line for line
- **And** the exit code is 0. It upgrades on a yes and with `--apply`, and not otherwise
- **Level:** Go test; container test; live on VMs

**2. An unhealthy etcd member is reported before the question**

- **Given** etcd is not healthy on `small-cp-2`, and the other members hold quorum
- **When** I run the command in a terminal
- **Then** after the dry run's output, directly above the question, I see:

  ```text
  etcd is not healthy on small-cp-2 (10.32.1.12)
  an upgrade can stop halfway while this lasts
  upgrade small to Kubernetes v1.37.4? [y/N]
  ```

- **And** on a no: exit 0, nothing upgraded. On a yes: the upgrade runs
- **Level:** Go test; container test, as a dry run

**3. A node that is not `Ready` is reported before the question**

- **Given** `small-worker-1` is not `Ready` and its kubelet is healthy
- **When** I run the command in a terminal
- **Then** as scenario 2, with `small-worker-1 (10.32.1.11) is not Ready`
- **Level:** Go test; container test, as a dry run

**4. With `--apply` it reports and goes on**

- **Given** the fault of scenario 2 or of scenario 3
- **When** I run the command with `--apply`
- **Then** the same two lines come after the dry run's output, no question is asked, and the upgrade starts
- **And** the exit code is the upgrade's: 0 with the usual last line if it finishes, otherwise as scenario 7
- **Level:** Go test for both faults, with a `talosctl` whose upgrade succeeds

**5. Outside a terminal, without `--apply`**

- **Given** the fault of scenario 2
- **When** I run the command with no terminal
- **Then** the two lines come before `dry run: small's Kubernetes version is unchanged; pass --apply to make the change`
- **And** exit 0, nothing upgraded
- **Level:** Go test

**6. Both faults at once**

- **Given** etcd is not healthy on `small-cp-2`, and `small-worker-1` is not `Ready`
- **When** I run the command
- **Then** I see both lines, etcd first, and `an upgrade can stop halfway while this lasts` once
- **And** what follows, the exit code and what is upgraded are as in scenario 2, 4 or 5
- **Level:** Go test

### When `talosctl` fails

**7. A fault that appears after the yes is named when the upgrade fails**

- **Given** the cluster was healthy at the question, and `small-worker-1` stops being `Ready` after my yes
- **When** the upgrade fails
- **Then** the last lines are:

  ```text
  this run finished, on each node:
    ...
  small-worker-1 (10.32.1.11) is not Ready
  run `autark8s cluster upgrade small` again once that is fixed: it carries on from there
  autark8s: talosctl upgrade-k8s failed with exit status 1: what it said is above
  ```

- **And** exit 1. What the list shows is upgraded, the rest is not
- **And** the same holds for etcd, and for an upgrade stopped at the time limit, whose last line is the limit's
- **And** the second-to-last line replaces today's `... it carries on from there once <node> is healthy`, which would name the node of `talosctl`'s last step and not the one at fault
- **Level:** Go tests for a failure and for the limit; live, once, by hand

**8. A failed dry run also gets the check**

- **Given** `small-worker-1` is not `Ready`, and the dry run fails for that or for another reason, such as a skipped minor
- **When** I run the command, with or without `--apply`
- **Then** after `talosctl`'s output I see `small-worker-1 (10.32.1.11) is not Ready`, then the error, which ends `; no version changed`
- **And** there is no question, no `can stop halfway` line, exit 1, nothing upgraded
- **Level:** Go test

**9. `talosctl` fails and the check finds nothing**

- **Given** every node is `Ready` and etcd is healthy
- **When** the dry run or the upgrade fails
- **Then** the output is what it is without the check, with `... it carries on from there once <node> is healthy` after a failed upgrade
- **And** exit 1. What is upgraded is what the list shows
- **Level:** Go test for each

### When the check can't read

**10. A control plane doesn't answer the etcd read**

- **Given** `small-cp-3` does not answer within 20 seconds, and the dry run passed
- **When** I run the command
- **Then** I see `could not read whether etcd is healthy on small-cp-3 (10.32.1.13): <reason>`, the other findings as usual, and the question or the upgrade follows
- **And** the line alone does not add `an upgrade can stop halfway`
- **And** exit code and upgrade are as on a healthy cluster
- **Level:** Go test, for an answer that fails, one that hangs, and one that is not understood

**11. The Kubernetes API doesn't answer the nodes read**

- **Given** no kubeconfig can be fetched, or `kubectl` fails, hangs or prints something that is not a list of nodes
- **When** I run the command
- **Then** I see one `could not read whether the nodes of small are Ready: <reason>` line, and no node is reported as `not Ready` or as missing
- **And** exit code and upgrade are as on a healthy cluster
- **And** an empty list is "could not read", not a healthy cluster
- **Level:** Go test

**12. A check that can't read never hides `talosctl`'s failure**

- **Given** a control plane is off, so the dry run fails
- **When** I run the command
- **Then** I see the `could not read` lines, then the same error as today, exit 1, nothing upgraded
- **Level:** Go test

**13. Ctrl-C during the check**

- **Given** a read that hangs
- **When** I interrupt the command
- **Then** it ends at once, asks nothing, upgrades nothing and prints no `could not read` line
- **And** after a failed upgrade, the list of what this run finished is printed before the check starts, so an interrupt doesn't lose it
- **Level:** Go test

### A cluster with one control plane

**14. One control plane is checked the same way**

- **Given** a cluster with one control plane and one worker
- **When** I run the command, healthy or with a fault
- **Then** the lines, the question and the exit code are as above
- **And** where its etcd is not healthy, the Kubernetes API can't answer either, so I see `etcd is not healthy on <node>` and the `could not read whether the nodes` line
- **Level:** Go test

## What stays as it is

- `cluster sync`, the dry run's and the upgrade's output, the question, the time limit of a step and the interrupt.
- A healthy cluster reads no different. The check costs it a few seconds after the dry run (an estimate, not measured).

## How they are shown

No separate acceptance test: each outcome fits in a few lines, and the builder's tests state it. Review reads them against this page. Read scenarios 1, 4, 7, 10 and 11 one by one.

- **Go tests** with a fake `talosctl` and a fake `kubectl`: every scenario.
- **The container test** (`mise-tasks/tests/manage-clusters/upgrade-containers`), before its upgrade, with no `--apply`, so nothing is upgraded:
  - freeze `etcd` on `small-cp-2`, wait until its health turns, run the command, expect scenario 2's lines and no line about a node, then resume it;
  - remove the worker's CNI config, wait until the node is `NotReady`, run the command, expect scenario 3's line, then put the file back.

  Only this shows that real Talos and Kubernetes answer in the shapes the fakes copy. Its cost: an estimated 2 more minutes, and one more thing that can be flaky. The upgrade that follows also shows scenario 1.

- **Live, once, by hand, in containers:** scenario 7 with the CNI removed between the dry run and the yes.
- **Live on the dev platform:** the existing `upgrade` stage, to show scenario 1 on VMs with Cilium.

**Not automated:**

- **Scenario 7 on real nodes:** it takes about 9 minutes and a fault timed between two steps.
- **A node that doesn't answer, on real nodes:** the dry run already refuses it, and the Go tests hold the check's lines.
- **Lost quorum and one control plane, on real nodes:** the container test has three control planes, and the lines are the same.

## What the builder verifies first

Read in source (Talos v1.15.0) or in this repo, none run:

1. **etcd's health** is the `Service` resource: `talosctl -n <address> get services --output yaml`, a document per service with `metadata.id` and `spec` of `running`, `healthy` and `unknown` ([`service.go`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/resources/v1alpha1/service.go)). Healthy means running, healthy and not unknown.
2. **A service that is not running has no resource** ([the controller](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/v1alpha1/service.go)). So the check lists the services, and `etcd` absent from a list with others is not healthy. Asking for `etcd` by name would turn that into an error whose words would have to be read.
3. **The resource follows the health `talosctl service` shows.** The spike saw `HEALTH Fail` there with a frozen `etcd`, and did not read the resource.
4. **etcd's health is up to about 35 seconds old:** Talos asks every 20 seconds with 15 seconds to answer, a read through that member that needs quorum ([`etcd.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/system/services/etcd.go)). A younger fault is missed, and without quorum every member fails.
5. **`Ready`** is `status.conditions[type=Ready].status == "True"` in `kubectl get nodes --output json`, with the kubeconfig and the limit `cluster sync` uses (`cli/autark8s/cmd/cluster/sync.go`, `volumes`). A node is matched to the file by its `InternalIP`, as Talos's upgrade matches it ([`kubelet.go`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go)).
6. **The API still answers with one etcd member frozen,** because the proxy drops an API server whose `/readyz` fails (`api_proxy/templates/haproxy.cfg.j2`). Not checked. If it is wrong, scenario 2 also shows the `could not read` line of the nodes.

## Not covered

- A fault younger than etcd's health or Kubernetes' node status shows. A dead kubelet turns its node `NotReady` only after some tens of seconds.
- A cordoned node, a full disk, memory pressure, and pods that are not ready.
- Verification after a successful upgrade: iteration 4.

## What the pages say

- **[The procedure](../../../../docs/procedures/upgrade-kubernetes.md):** "What the dry run does not see" becomes what the command reports and what to do then. The commands to look closer stay.
- **[The design page](../../../kubernetes-upgrades.md):** what the check reads, when, and that it never refuses.
- **`cluster upgrade --help`:** the check and that it refuses nothing.
- **A release note:** `Added`.
