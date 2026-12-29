Status: approved 2026-12-29

# `cluster sync` holds the version skew policy: scenarios

Iteration 10 of [the plan](../design.md#iterations). [The policy and the order](../../../kubernetes-upgrades.md#the-policy-it-follows) are upstream's; [what the guard holds](../decisions.md#what-the-guard-from-the-policy-holds-in-cluster-sync) is decided.

- **The danger:** a sync can move a node's Kubernetes to the file's version outside `autark8s cluster upgrade`: a node it makes joins on it, and a running node whose machine config it changes gets it at once. Across a minor that breaks the policy.
- **What the adopter types does not change:** `autark8s cluster sync <cluster>`, with no new flag.
- **Not in this iteration:** sync running the upgrade itself (iteration 12), and a line on a sync that carries only the version.

## The rule

**Sync reads the nodes only when its plan would give a node the file's version:** when it makes a node, added or made again, or changes a running node's machine config beyond the version. It reads which Kubernetes version each node's machine config names for the API server, the controller manager, the scheduler and the kubelet, as the guard before it did.

| The plan                                                         | Nodes read | Sync                                                                             |
| ---------------------------------------------------------------- | ---------- | -------------------------------------------------------------------------------- |
| creates the cluster: it is new                                   | no         | goes on as today                                                                 |
| carries only the version, or touches no node                     | no         | goes on as today, and says nothing of versions                                   |
| makes a node, added or made again                                | yes        | goes on, unless an API server names a lower minor than the file: then it refuses |
| changes the machine config of a running node on the file's minor | yes        | goes on, and says before its question which nodes move to the file's version     |
| changes the machine config of a running node on another minor    | yes        | refuses                                                                          |
| destroys a node                                                  | no         | goes on as today                                                                 |

- **A node is on the file's minor** when all four components its machine config names are. A worker names the kubelet only.
- **A refusal** comes after the plan and before the question, with or without `--apply`, changes nothing and exits 1. Its way on is `autark8s cluster upgrade`.
- **A node that does not answer** within 20 seconds is named and not checked: the nodes that answer decide. **With no node answering, sync never refuses:** it says that it could not read the versions, and goes on ([why](../../../kubernetes-upgrades.md#sync-does-not-look-at-the-nodes-versions) no cluster can be recovered otherwise).
- **A made node whose kubelet would be more than three minors older than an API server** is refused too. It is the policy's other bound.
- **Within a minor nothing is refused.**
- **The plan is judged whole.** One change the policy does not allow refuses the plan, and sync never applies a part of it.

## Scenarios

The cluster is `small`: three control planes and a worker.

### Within a minor: nothing is refused

The nodes run v1.37.3 and the file says v1.37.4.

**1. A config change goes through, and sync says what it moves**

- **Given** I also changed a Talos patch that changes every node's machine config
- **When** I run `autark8s cluster sync small`
- **Then** it shows the plan, and before its question prints on standard error:

  ```text
  this plan also moves small-cp-1, small-cp-2, small-cp-3 and small-worker-1 from Kubernetes v1.37.3 to v1.37.4, all at once: the API may not answer for a few seconds. `autark8s cluster upgrade small` does it in order.
  ```

- **And** on `y`, or with `--apply`, it applies the plan as today; on `n` nothing changes
- **Level:** Go tests; live as a sync answered with `n`

**2. Only the nodes the plan changes are named**

- **Given** I changed a patch that applies to workers only
- **Then** the line names `small-worker-1` alone
- **Level:** a Go test

**3. An added node goes through, and nothing is said**

- **Given** I added a worker to the file
- **When** I run the sync
- **Then** it reads the nodes, prints no line about versions, and asks as today
- **Level:** a Go test

**4. A sync that carries only the version reads nothing**

- **Given** nothing but `kubernetes_version` changed
- **Then** no node is asked, and sync prints what it prints today
- **Level:** a Go test that fails when a node is read

### Across a minor: the policy holds

The nodes run v1.36.8 and the file says v1.37.4.

**5. A config change is refused**

- **Given** I also changed a Talos patch that changes every node's machine config
- **When** I run `autark8s cluster sync small`, with or without `--apply`
- **Then** it shows the plan, asks nothing, changes nothing and fails with:

  ```text
  small runs Kubernetes v1.36.8 and its file says v1.37.4, another minor. This plan would give small-cp-1, small-cp-2, small-cp-3 and small-worker-1 v1.37.4 at once and in no order. Run `autark8s cluster upgrade small` first, which upgrades in order, then sync again.
  ```

- **Level:** Go tests; live on a cluster started on v1.36.8

**6. An added node is refused while an API server is on the lower minor**

- **Given** I added `small-worker-2` to the file
- **Then** it fails with:

  ```text
  small-worker-2 would join on Kubernetes v1.37.4 while small-cp-1, small-cp-2 and small-cp-3 run the API server of v1.36.8. A kubelet must not be a minor newer than an API server. Run `autark8s cluster upgrade small` first, then sync again.
  ```

- **And** a plan that adds a node and changes a machine config fails with both texts, and applies neither
- **Level:** Go tests; live on the same cluster

**7. A node made again is the same case**

- **Given** `small-worker-1`'s VM is gone, and the plan makes it again
- **Then** it fails with the text of scenario 6, naming `small-worker-1`
- **Level:** a Go test

**8. Once every API server is on the file's minor, a made node goes through**

- **Given** an upgrade stopped after the control planes: their machine configs name v1.37.4 for the API server, and the kubelets are on v1.36.8
- **And** the plan makes `small-worker-1` again, or adds `small-worker-2`
- **Then** sync refuses nothing and says nothing of versions
- **Level:** a Go test; live once by hand, with what the made node's kubelet reports

**9. A config change is refused until the upgrade is done**

- **Given** the state of scenario 8, and a patch that changes every node's machine config
- **Then** it fails with the text of scenario 5, which names every version the nodes run:

  ```text
  small runs Kubernetes v1.36.8 and v1.37.4 and its file says v1.37.4, another minor.
  ```

- **Level:** a Go test

**10. The file behind the nodes is refused the same way**

- **Given** the nodes run v1.37.4 and the file says v1.36.8, with a config change
- **Then** it fails with the first two sentences of scenario 5, the versions in their places, and then, since `autark8s cluster upgrade` does not go back a minor:

  ```text
  `autark8s cluster upgrade` does not go back a minor: set kubernetes_version to v1.37.4 (the newest the nodes run), then sync again.
  ```

- **Level:** a Go test

### What it never gets in the way of

**11. A new cluster, a destroyed node, a closed gap**

- **Given** a plan that creates the cluster, or one that only destroys a node, or any plan when every node is on the file's version
- **Then** sync does and prints what it does today
- **Level:** Go tests, one each

**12. A node that does not answer is named and not checked**

- **Given** scenario 5, and `small-worker-1` does not answer within 20 seconds
- **Then** the refusal is decided by the nodes that answered, and a line above it says:

  ```text
  could not read the Kubernetes version of small-worker-1 (10.32.1.11): not checked.
  ```

- **Level:** a Go test

**13. With no node answering, sync never refuses**

- **Given** no node answers, and a plan that changes machine configs or makes nodes
- **Then** before its question it says:

  ```text
  could not read the Kubernetes version of any node of small: this plan is not checked against it.
  ```

- **And** it asks, or with `--apply` goes on
- **Level:** a Go test

**14. Kubelets more than three minors behind**

- **Given** the API servers name v1.37.4, the file says v1.33.9, and the plan adds a node
- **Then** it fails with:

  ```text
  small-worker-2 would join on Kubernetes v1.33.9 while small-cp-1, small-cp-2 and small-cp-3 run the API server of v1.37.4. A kubelet must not be more than three minors older than an API server. `autark8s cluster upgrade` does not go back a minor: set kubernetes_version to v1.37.4 (the newest the nodes run), then sync again.
  ```

- **Level:** a Go test

## For the builder to verify first

- **How the plan shows a node made again:** which resource is created when a VM is gone while its `talos_machine` stays in the state. If the plan can't tell it from a change that makes no node, stop and say so.
- **That the machine config names the API server's version on a control plane whose upgrade stopped halfway,** as scenario 8 assumes, and that a worker made then comes up and stays `Ready`.
- **What the dev platform's `upgrade` stage can show without hurting its own cluster:** a refusal changes nothing, and a sync answered with `n` changes nothing.

## What is shown where

- **Go tests:** every scenario.
- **The dev platform, on VMs:** scenarios 1 (answered with `n`), 5 and 6 on a cluster started on v1.36.8, and scenario 8 once by hand.
- **Release note:** `Changed`: v0.2.4 refused more, and what is on `main` since iteration 9 refuses nothing.
