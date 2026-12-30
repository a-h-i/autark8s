Status: draft

# `cluster sync` upgrades past a lost node and makes it again: scenarios

Iteration 13 of [the plan](../design.md#iterations). It builds on [what the maintainer decided](../decisions.md#what-the-guard-from-the-policy-holds-in-cluster-sync) and on [what sync does with a version today](../../../kubernetes-upgrades.md#what-sync-does-with-a-version).

- **The outcome:** a node is lost while the cluster's file is a Kubernetes minor ahead, and one `autark8s cluster sync` upgrades the cluster and makes the node again. Today sync refuses, and the way on is two syncs with the version set back and forward by hand.
- **What the adopter types does not change:** `autark8s cluster sync <cluster>`, with no new flag.

## The rule

Only a plan that sync refuses today because of a lost node changes. Sync then goes in this order:

1. It shows the plan, says what it does first, and asks its one question.
2. It deletes the lost node's Node object from Kubernetes.
3. It runs `talosctl`'s dry run, the check of etcd and the nodes, and the upgrade, on the nodes that are left.
4. It applies the plan it showed, which makes the node on the file's version.

It does so only when all of these hold for every lost node. Otherwise it deletes nothing and refuses with today's text.

| What has to hold                                                                    | Why                                                                                                                                                                                                                 |
| ----------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The plan creates its VM and its system disk, and deletes no VM or disk of it        | A node whose disk is kept starts on what the disk holds. One that moves to another host [counts as lost while it runs](../../../kubernetes-upgrades.md#what-it-does-not-hold)                                       |
| It does not answer `talosctl`                                                       | A running node whose Node object is deleted drops out of Kubernetes. Sync does not ask a node the plan makes today, so this is a new read                                                                           |
| Its Node object has no finalizer                                                    | A finalizer starts another controller's clean-up. TopoLVM's [deletes the claims of the node's volumes](../../../research/topolvm.md#a-node-that-is-deleted) without asking, also when the data disk outlived the VM |
| A control plane answers, and etcd is healthy on more than half of those in the file | No upgrade runs without the API or without quorum                                                                                                                                                                   |

- **Every step is decided from the cluster and the plan at that moment.** Sync edits no file, hands OpenTofu no version and keeps no state.
- **A lost node that Kubernetes no longer lists** needs no deletion. Sync then does what it does for any upgrade: the dry run comes before the question. That is how the next sync carries on after a stop.
- **The upgrade talks to a control plane that answers.** `talosctl upgrade-k8s` takes its kubeconfig from the node its configuration names, which is always the first control plane of the file. With that one lost, the upgrade can't start. `cluster upgrade` has the same fault and gets the same fix, because it is the way on after a stop.

## Scenarios

The cluster is `small`: three control planes and a worker without a data disk. Unless a scenario says otherwise, the nodes run v1.36.8 and the file says v1.37.4.

### One sync upgrades and makes the node

**1. A lost worker**

- **Given** `small-worker-1` is lost, VM and disk, and Kubernetes still lists it
- **When** I run `autark8s cluster sync small`
- **Then** it shows the plan, and then on standard output:

  ```text
  would delete small-worker-1 from Kubernetes: its VM and disk are gone, and no upgrade runs while it is listed
  would upgrade small from Kubernetes v1.36.8 to v1.37.4 first, one component and one node at a time, and then make this plan's changes
  talosctl's dry run comes after your yes, once small-worker-1 is deleted
  delete small-worker-1 from Kubernetes, upgrade small to Kubernetes v1.37.4 and then make these changes? [y/N]
  ```

- **And** on `y` it deletes the Node object, shows the dry run, upgrades and applies the plan, with no other question. Around the output of the tools it says:

  ```text
  deleted small-worker-1 from Kubernetes
  all 3 nodes of small are Ready on Kubernetes v1.37.4
  upgraded small to Kubernetes v1.37.4: now the plan's changes
  small-worker-1 joins Kubernetes within a few minutes: look for it with `kubectl get nodes`
  ```

- **And** it exits 0 without waiting for the node. `small-worker-1` becomes `Ready` on v1.37.4, and the next sync says `small matches its topology: nothing changed`
- **And** with `--apply` it prints the same, asks nothing, deletes, upgrades and applies
- **Level:** Go tests; by hand on VMs

**2. A lost control plane, the first one of the file, beside a config change**

- **Given** `small-cp-1` is lost, VM and disk, and I changed a Talos patch of every node
- **When** I sync and say yes
- **Then** sync does what scenario 1 says, on `small-cp-2`, `small-cp-3` and the worker
- **And** the dead etcd member stays listed during the upgrade. The check says it could not read etcd on `small-cp-1`, and stops nothing
- **And** once `small-cp-1` is back, etcd has three members, with a new ID for `small-cp-1`, and nobody ran `talosctl etcd remove-member`
- **And** every node has the patch
- **Level:** Go tests; by hand on VMs

**3. A no, or no `--apply`, changes nothing at all**

- **Given** scenario 1
- **When** I answer `n`, or run it outside a terminal without `--apply`
- **Then** sync exits 0, and Kubernetes still lists `small-worker-1`. No dry run has run, so no image was pulled
- **And** it ends with today's line for each, such as `nothing changed: small still runs Kubernetes v1.36.8`
- **Level:** Go tests; by hand on VMs

**4. What else is not healthy is named before the question**

- **Given** scenario 1, and etcd is not healthy on `small-cp-2`
- **Then** above the question sync says on standard error what it says today after a dry run, and refuses nothing:

  ```text
  etcd is not healthy on small-cp-2 (10.32.1.12)
  an upgrade can stop halfway while this lasts
  ```

- **And** the lost node is not among those named
- **Level:** a Go test

### When it stops

**5. The dry run fails after the deletion**

- **Given** scenario 1, and I said yes
- **When** `talosctl`'s dry run fails, such as for a removed feature gate
- **Then** sync exits 1 with today's error, which says that no version changed and none of the plan's changes are made. Above it, sync says:

  ```text
  small-worker-1 is no longer in Kubernetes. To make it again without the upgrade, set kubernetes_version back to v1.36.8 and sync
  ```

- **And** the next sync runs the dry run before its question. If it fails again, sync says the same and asks nothing. If it passes, sync asks today's question, `upgrade small to Kubernetes v1.37.4 and then make these changes?`
- **And** following that line makes the node on v1.36.8
- **Level:** Go tests

**6. A sync that is interrupted or killed carries on**

- **Given** scenario 2, and I said yes
- **When** sync is stopped after the deletion, or after the first API server moved
- **Then** nothing of the plan is applied, and an interrupt prints today's lines, with `autark8s cluster upgrade small`, then `autark8s cluster sync small`, as the way on. Both commands work with `small-cp-1` lost
- **And** a plain `autark8s cluster sync small` carries on too: it deletes nothing, shows the dry run, asks, finishes the upgrade and applies
- **And** where the stop came after the last API server moved, the next sync makes the node at once and names the upgrade for the kubelets left behind, as today
- **Level:** Go tests; the interrupt after the first API server by hand on VMs

**7. The Node object can't be deleted**

- **Given** scenario 1, and I said yes
- **When** `kubectl` fails or does not end within 20 seconds
- **Then** sync runs no dry run, exits 1 and says:

  ```text
  could not delete small-worker-1 from Kubernetes: no version changed, and none of the plan's changes are made
  ```

- **Level:** a Go test

### When sync deletes nothing and refuses

Each refusal comes before the question, with or without `--apply`, and exits 1. Its text is today's: `No upgrade runs without small-worker-1: set kubernetes_version back to v1.36.8, sync, then set it forward and sync again.` The first two also print a line on standard error that says why.

**8. The Node object has a finalizer**

- **Given** `small-worker-1` has a data disk, so TopoLVM's finalizer is on its Node object, and it is lost
- **Then** sync refuses and says:

  ```text
  small-worker-1 is not deleted from Kubernetes: its finalizer topolvm.io/node starts a clean-up, which can delete the claims of its volumes
  ```

- **And** no claim and no TopoLVM volume is deleted, whether or not the data disk still exists
- **Level:** Go tests

**9. The node answers**

- **Given** the plan makes `small-worker-1` again, and it answers `talosctl`
- **Then** sync refuses and says:

  ```text
  small-worker-1 is not deleted from Kubernetes: it still answers
  ```

- **Level:** a Go test

**10. The other cases that stay refused**

- **Given** one of these: two of three control planes are lost; the only control plane is lost and a config change touches a worker; a lost node keeps its system disk and a config change across a minor stands beside it; the plan moves the node to another host; the nodes can't be listed
- **Then** sync refuses with today's text
- **And** where two nodes are lost and one of them does not meet the rule, it deletes neither
- **Level:** Go tests, one case each

### What it must not change

**11. A plan that sync applies today is applied the same way**

- **Given** a lost node, and one of these: the file is within the nodes' minor; every API server is on the file's minor and the plan changes no machine config; the node keeps its disk and the plan changes no machine config
- **Then** sync deletes nothing, upgrades nothing and applies the plan, with today's lines
- **Level:** today's Go tests, unchanged, with a check that nothing is deleted

**12. A node taken out of the file is still the adopter's to delete**

- **Given** `small-cp-3` is lost, I took it out of the file, and Kubernetes still lists it
- **Then** sync names `kubectl delete node small-cp-3`, as today, and does not run it
- **Level:** today's Go test, unchanged

## Not in this iteration

- **A lost node with a data disk.** It stays on today's two syncs. TopoLVM's clean-up runs in one controller pod: if that pod was on the lost node, the deletion hangs until it runs elsewhere, and with a single worker it may have nowhere to run. A Node object left half deleted could then disappear under the node made next.
- **A node whose disk is kept.** Today's sync starts it, and the next one upgrades.
- **An upgrade without quorum.** Etcd is recovered first.
- **A wait for the made node.** Sync waits for no made node today. Its Node object is new here, so `kubectl get nodes` can't show the lost node's old `Ready`.
- **Finishing the upgrade in the same sync where the policy already allows the plan.** The next sync does it, with no edit of the file.

## For the builder to verify first

Nobody has run this order. On VMs, by hand, before building. If one fails, stop and say so.

- **The whole order for a lost worker and for a lost control plane, from v1.36.8:** `kubectl delete node`, `cluster upgrade`, then the plan with the file's version. An upgrade was run past a deleted Node object only once every API server had already moved.
- **The first control plane lost.** Every run so far lost `small-cp-3`. That `talosctl upgrade-k8s` fails with the first one lost is read in [its source](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes.go), not seen. Check that it works through another control plane.
- **That a plan saved before the upgrade makes the lost node after it.** A saved plan was applied after an upgrade with a node to destroy or a config to change, never with a VM to create.
- **That the made node registers by itself** once its Node object was deleted, with its labels and taints from the machine config, and that Cilium runs on it.
- **That nothing puts the deleted Node object back** before the upgrade ends, and that the lost control plane's static pods, which Kubernetes still lists for a while, don't hold up `talosctl`.
- **Which nodes have a finalizer** on a cluster with TopoLVM: only those with a data disk is what is expected.

## What is shown where

- **Go tests:** every scenario. The answers of `kubectl` and `talosctl` are recorded from the runs above. The order of the calls is part of what they check: no deletion before the yes, no dry run before the deletion, no apply before the upgrade.
- **The live proof, by hand on the dev platform's VMs,** each on a cluster built at v1.36.8:
  - **A lost worker:** sync without `--apply` (3), then with a yes at a terminal (1), then the next sync.
  - **`small-cp-1` lost, with a patch of every node:** `--apply`, interrupted after the first API server (6), then sync again to the end (2), with etcd's members before and after.
- **Not in the `upgrade` stage:** it takes about an hour and loses no node. The Go tests hold the order afterwards.
- **Not shown live:** a failed dry run after the deletion, a deletion that fails, a node with a finalizer, two lost workers.
- **Pages that change with it:** the design page and its flowchart, [the upgrade procedure](../../../../docs/procedures/upgrade-kubernetes.md), [replacing a control plane](../../../../docs/runbooks/control-plane-failure/replace-a-control-plane-while-etcd-has-quorum.md), which says that no node is deleted, [removing a host that is gone for good](../../../../docs/runbooks/remove-a-host-that-is-gone-for-good.md), and the help of `cluster sync`.
- **Release note:** the unreleased note of the sync that upgrades says that it does not upgrade beside a lost node. It changes to say when it does, and that `--apply` then deletes the Node object without asking.

## Open, for the maintainer

1. **A lost node with a data disk stays refused** (scenario 8). Recommended. The cost is large: every worker of the reference project has a data disk, so there this iteration helps a lost control plane and no worker. The alternative deletes the Node object when the plan makes every data disk again, names the claims that go before the question, and needs an answer to the clean-up that hangs.
2. **`--apply` deletes the Node object unattended.** Recommended: `--apply` already upgrades without asking, and the rule above guards the deletion. The cost is that no person sees it first. The alternative refuses without a terminal, and a job then stays stuck.
3. **The check of etcd and the nodes also runs before the question** (scenario 4), not only after the dry run. Recommended: after the yes, nobody can act on it. It costs up to 20 seconds.
