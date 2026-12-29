Status: draft

# `cluster sync` runs the Kubernetes upgrade: scenarios

Iteration 12 of [the plan](../design.md#iterations). It builds on [what the maintainer decided](../decisions.md#what-the-guard-from-the-policy-holds-in-cluster-sync) and on [what sync holds today](../../../kubernetes-upgrades.md#what-sync-holds).

- **The outcome:** where `autark8s cluster sync` is held back only because the upgrade has not run, it runs the upgrade itself, in order, and then applies its plan.
- **What the adopter types does not change:** `autark8s cluster sync <cluster>`, with no new flag. `autark8s cluster upgrade` stays as it is.

## The rule

The plan is judged whole, after it is shown and before the question. It is never split.

| The plan, by what the nodes that answer run                                                               | Sync                                                                                          |
| --------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| changes a machine config or adds a node, while a running node is a minor behind the file                  | upgrades first, then applies the plan                                                         |
| gives no node a version, and the file is ahead of a running node, within a minor or across one            | upgrades first, then applies the plan                                                         |
| the same two, but the file is behind the nodes or two minors ahead, a node is lost, or etcd has no quorum | refuses a plan the policy does not allow, or one two minors ahead; applies any other as it is |
| makes a node or changes a machine config, and the policy allows it                                        | applies the plan as it is                                                                     |
| anything else, or no node answers                                                                         | as today                                                                                      |

- **The upgrade is the one `cluster upgrade` runs,** in the same order: `talosctl`'s dry run, the check of etcd and the nodes, the question, the upgrade with its limit per step, and the read after it. The question is sync's own, and the only one.
- **It goes before everything else sync changes:** DNS, the rendered files and the VMs.
- **Sync keeps no state of an upgrade.** Each run reads the versions the nodes' machine configs name and compares them with the file, and `talosctl` skips what is done. So it reads the nodes on every run of a cluster that exists, not only when the plan gives a node a version: a cluster whose bump an earlier sync already carried has an empty plan and nodes behind the file. The cost is one call per node, at once, and up to 20 seconds for a node that does not answer ([to confirm](#for-the-maintainer-to-decide)).
- **Only the plan the adopter saw is applied.** Sync makes no new one after the upgrade.
- **A lost node** is one the cluster had whose VM is gone, with its disk or without, and that the plan makes or starts again. The upgrade fails on it at once while Kubernetes lists it ([seen live](../findings.md#a-control-plane-lost-in-the-middle-of-a-minor-upgrade)), so sync does not start one. A node new to the file is not lost.
- **Etcd has its quorum** when it is healthy on more than half of the control planes in the file. Sync reads this before the dry run. A cluster with one control plane has no quorum to lose while that node runs, so this never holds it back.

### What each refusal of iteration 10 becomes

| Refused today                                                           | Now                | Why                                                                                                                                           |
| ----------------------------------------------------------------------- | ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- |
| a config change, the file one minor ahead or an upgrade stopped halfway | upgrades first     | the upgrade removes the reason                                                                                                                |
| an added node, an API server one minor behind                           | upgrades first     | the upgrade moves the API servers first                                                                                                       |
| a lost node made again, an API server one minor behind                  | refuses            | the policy forbids making it before the upgrade, and the upgrade fails without it ([iteration 13](13-sync-rebuilds-a-lost-node-scenarios.md)) |
| a config change across a minor beside a lost node                       | refuses            | the upgrade fails without the node, so the way on named today fails too                                                                       |
| the file two minors or more ahead                                       | refuses, same text | `talosctl` skips no minor                                                                                                                     |
| the file a minor or more behind the nodes                               | refuses, same text | `talosctl` does not go back a minor                                                                                                           |

## Scenarios

The cluster is `small`: three control planes and a worker. Unless a scenario says otherwise, the nodes run v1.36.8 and the file says v1.37.4.

### Sync upgrades first

**1. A config change: one sync upgrades and applies**

- **Given** I changed `kubernetes_version`, and a Talos patch that changes every node's machine config
- **When** I run `autark8s cluster sync small`
- **Then** it shows the plan, and then on standard output what it does first:

  ```text
  would upgrade small from Kubernetes v1.36.8 to v1.37.4 first, one component and one node at a time, and then make this plan's changes
  ```

- **And** it runs `talosctl`'s dry run and shows it: each component's change on each node. Then it asks its one question:

  ```text
  upgrade small to Kubernetes v1.37.4 and then make these changes? [y/N]
  ```

- **And** on `y` it upgrades, showing its progress, with no second dry run and no other question, then says:

  ```text
  all 4 nodes of small are Ready on Kubernetes v1.37.4
  upgraded small to Kubernetes v1.37.4: now the plan's changes
  ```

- **And** it applies the plan I said yes to, and exits 0. The next sync says `small matches its topology: nothing changed`
- **And** with `--apply` it prints the same, asks nothing, upgrades and applies
- **Level:** Go tests; the `upgrade` stage

**2. A no, or no `--apply`, changes no version and nothing of the plan**

- **Given** scenario 1
- **When** I answer `n`, or run it outside a terminal without `--apply`
- **Then** it has shown the plan, the `would upgrade` line and the dry run, and exits 0. It ends with the first line on an `n`, and with the second outside a terminal:

  ```text
  nothing changed: small still runs Kubernetes v1.36.8
  dry run: nothing changed: small still runs Kubernetes v1.36.8; pass --apply to make the change
  ```

- **And** the new images are on the nodes, and each control plane's machine config was applied again, unchanged: that is [what `talosctl`'s dry run does](../../../kubernetes-upgrades.md#the-dry-run). No component restarted, and DNS, the files and the VMs are as before
- **Level:** Go tests; the `upgrade` stage

**3. An added node joins after the upgrade**

- **Given** I added `small-worker-2` to the file
- **Then** sync upgrades the four running nodes first, and `small-worker-2` joins on v1.37.4 after it
- **And** it does the same when an earlier upgrade stopped with every API server on v1.37.4 and kubelets on v1.36.8. The policy would allow the plan then, but no later sync would finish the upgrade
- **Level:** Go tests

**4. A bump alone upgrades too, within a minor and across one**

- **Given** I changed nothing but `kubernetes_version`, from what the nodes run to v1.36.9 or to v1.37.4
- **Then** sync does what scenario 1 says, and the plan it then applies writes the version to the config ISOs
- **And** with the file on v1.38.1 it refuses:

  ```text
  small runs Kubernetes v1.36.8 and its file says v1.38.1. `autark8s cluster upgrade` skips no minor: set kubernetes_version to a version of v1.37, run `autark8s cluster upgrade small`, and go on from there.
  ```

- **Level:** Go tests; the `upgrade` stage

**5. What is not healthy is named before the question**

- **Given** scenario 1, and etcd is not healthy on `small-cp-2`
- **Then** after the dry run and above the question it says, on standard error:

  ```text
  etcd is not healthy on small-cp-2 (10.32.1.12)
  an upgrade can stop halfway while this lasts
  ```

- **And** it refuses nothing: the question follows, and `--apply` goes on
- **Level:** a Go test

### When the upgrade does not start or finish

**6. Its dry run fails: sync ends before its question**

- **Given** scenario 1
- **When** `talosctl`'s dry run fails, for a removed feature gate, an image that can't be pulled or a node that does not answer
- **Then** sync passes on what `talosctl` said, names what the check finds, asks nothing, changes nothing of the plan, and exits 1 with or without `--apply`:

  ```text
  talosctl upgrade-k8s failed with exit status 1: what it said is above; no version changed, and none of the plan's changes are made
  ```

- **And** a dry run that passes the limit, or whose steps sync can't follow, ends it there too, with the reason `cluster upgrade` gives
- **Level:** Go tests

**7. The upgrade stops halfway: the plan waits, and the next sync carries on**

- **Given** scenario 1, and I said yes
- **When** the kubelet of `small-cp-2` takes more than 10 minutes, or `talosctl` fails in the middle
- **Then** sync lists what the run finished on each node and what the check finds, as `cluster upgrade` does, exits 1 with the error that command gives, and says:

  ```text
  none of the plan's changes are made. Run `autark8s cluster sync small` again: it carries on from there once small-cp-2 (10.32.1.12) is healthy
  ```

- **And** where the check found a fault, the line ends `again once that is fixed: it carries on from there`
- **And** the next sync shows the same plan, finishes the upgrade on a yes or `--apply`, and applies the plan
- **Level:** Go tests; the `upgrade` stage, after an interrupt

**8. Ctrl-C stops the sync**

- **Given** scenario 1
- **When** I press Ctrl-C while the upgrade runs
- **Then** no `talosctl` is left running, sync says what scenario 7 says, and applies nothing of the plan
- **And** during the dry run it ends sync before its question
- **And** during the read after the upgrade, sync says that the upgrade is done and the plan's changes are not made, and fails
- **Level:** Go tests; the first on the `upgrade` stage

**9. A kubelet on another version stops the plan; a node that is not `Ready` does not**

- **Given** `talosctl` ended well
- **When** the read after it finds a kubelet on another version
- **Then** sync exits 1, applies nothing of the plan, and says:

  ```text
  small is not on Kubernetes v1.37.4 on every node, and none of the plan's changes are made: run `autark8s cluster sync small` again
  ```

- **And** a node that is not `Ready`, an etcd that is not healthy or a read that failed is named, and the plan is applied
- **Level:** Go tests

**10. The plan can't be applied after the upgrade**

- **Given** scenario 1, and the upgrade is done
- **When** OpenTofu does not apply the plan I said yes to, such as when someone else's sync changed the state meanwhile
- **Then** sync passes on what OpenTofu said, makes no other plan, exits 1, and says:

  ```text
  small runs Kubernetes v1.37.4, but this plan was not applied in full: run `autark8s cluster sync small` again, which shows a new one
  ```

- **Level:** a Go test

### When sync can't upgrade

A refusal comes before the question, with or without `--apply`, changes nothing and exits 1.

**11. A lost node while an API server is a minor behind is refused**

- **Given** `small-worker-1` is lost, VM and disk, and the plan makes it again
- **Then** sync refuses with:

  ```text
  small-worker-1 would join on Kubernetes v1.37.4 while small-cp-1, small-cp-2 and small-cp-3 run the API server of v1.36.8. A kubelet must not be a minor newer than an API server. No upgrade runs without small-worker-1: set kubernetes_version back to v1.36.8, sync, then set it forward and sync again.
  ```

- **And** that way on ends healthy: the first sync makes the node on v1.36.8, and the second upgrades
- **Level:** Go tests. The same steps [were seen live](../findings.md#a-control-plane-lost-in-the-middle-of-a-minor-upgrade), with `cluster upgrade` as the last

**12. A config change across a minor beside a lost node is refused**

- **Given** an upgrade stopped with every API server on v1.37.4 and every kubelet on v1.36.8, then `small-cp-3` was lost, and I changed a patch of every node
- **Then** sync refuses with:

  ```text
  small runs Kubernetes v1.36.8 and v1.37.4 and its file says v1.37.4, another minor. This plan would give small-cp-1, small-cp-2 and small-worker-1 v1.37.4 at once and in no order. No upgrade runs without small-cp-3: take the change of the machine configs out, sync, then put it back and sync again.
  ```

- **And** a plan that breaks both this and scenario 11 is refused with both texts
- **Level:** Go tests

**13. A lost node goes through once every API server is on the file's minor**

- **Given** scenario 12 without the patch
- **Then** sync applies the plan as it is, upgrades nothing, and before its question says on standard error:

  ```text
  this plan does not bring small-cp-1, small-cp-2 and small-worker-1 to Kubernetes v1.37.4: run `autark8s cluster upgrade small` after it
  ```

- **And** `small-cp-3` joins on v1.37.4, and that command then finishes the upgrade
- **And** a lost node whose disk is still there goes through the same way on any version: it starts on what the disk holds
- **Level:** Go tests; once by hand on VMs

**14. A dead node taken out of the file**

- **Given** `small-cp-3` is lost, I took it out of the file, and Kubernetes still lists it
- **When** a sync would upgrade
- **Then** the dry run fails as in scenario 6, and above the error sync also says:

  ```text
  small-cp-3 is not in the cluster's file, but Kubernetes still lists it. If it is gone for good, run `kubectl delete node small-cp-3`, then sync again
  ```

- **And** the sync after that upgrades and applies the plan. Sync never deletes the node object itself
- **Level:** Go tests; once by hand on VMs

**15. No upgrade while etcd has lost its quorum**

- **Given** etcd is healthy on `small-cp-1` alone
- **When** a sync would upgrade
- **Then** it runs neither the dry run nor the upgrade. A bump alone is applied as it is, and before its question sync says on standard error:

  ```text
  etcd of small has no quorum, so this sync does not upgrade: run `autark8s cluster upgrade small` once etcd is recovered
  ```

- **And** a config change across a minor or an added node is refused with the text of scenario 12 or 11, with `without an etcd quorum` in place of the node, and `once etcd is recovered` at its end
- **Level:** Go tests

### What it must not change

**16. Within a minor a config change or a made node is applied as it is**

- **Given** the nodes run v1.37.3 and the file says v1.37.4
- **When** the plan changes a machine config, adds a node or makes a lost one again
- **Then** sync does not upgrade. A config change keeps today's line, `this plan also moves ...`
- **And** where the plan leaves running nodes on v1.37.3, sync also prints the line of scenario 13. Without it, the next sync would say `nothing changed` with the cluster still on the old patch
- **Level:** Go tests; the `upgrade` stage has the config change today

**17. Sync never goes back a version**

- **Given** the file is behind the nodes
- **Then** a config change or a made control plane across a minor is refused with today's texts, and any other plan is applied as today
- **And** with the file a patch behind, sync also prints the line of scenario 13: `cluster upgrade` can go back a patch
- **Level:** Go tests, most of them iteration 10's

**18. Nodes that do not answer**

- **Given** scenario 1, and `small-worker-1` does not answer though its VM is there
- **Then** sync names it as today, and the nodes that answered decide: it would upgrade, and the dry run then fails as in scenario 6
- **And** with no node answering, sync upgrades nothing, prints today's line and goes on, so a cluster that is down can still be recovered
- **Level:** Go tests

## Not in this iteration

- **Making a lost node again across a minor in one sync:** [iteration 13](13-sync-rebuilds-a-lost-node-scenarios.md).
- **An upgrade on a sync whose plan is empty.** Such a sync still reads no node. The reminder belongs to iteration 5.
- **Draining** (iteration 11), and the check of the versions the platform's components support (iteration 8).

## For the maintainer to decide

- **The line for nodes a plan leaves on the old version** (scenarios 13, 16 and 17). Pick: print it. It ends the silence iteration 10 approved for a node added within a minor, because people will now expect sync to upgrade.
- **Sync reads the nodes on every run.** Pick: yes. Reading only when the plan carries a version would leave a cluster whose bump was carried earlier, as v0.2.4 does, behind its file until someone runs `cluster upgrade`.

## For the builder to verify first

- **That a plan saved before the upgrade applies cleanly after it,** on VMs, and changes no version. If OpenTofu or the provider refuses it, or it moves a component, stop and say so.
- **That the plan tells a lost node from one that is replaced while it runs,** by a create with no delete of its system disk or VM, and from a new one, by its `talos_machine`.
- **That a bump alone can be told from the plan,** and from a change of `talos_version` alone, which must upgrade no Kubernetes.
- **That a cut-off reader does not end sync before `talosctl` does:** `cluster upgrade` handles `SIGPIPE` for this, and sync does not.
- **That the certificates last:** the upgrade needs its 12-hour one, and OpenTofu a new one for the apply after it.
- **That the `upgrade` stage can start at v1.36.8,** and how much longer it then takes.

## What is shown where

- **Go tests:** every scenario. Those of `cluster upgrade` stay unchanged.
- **The dev platform's [`upgrade` stage](../../../../docs/contributing/dev-platform-tests.md#the-upgrade-stage), on VMs:** the cluster starts at v1.36.8 and the file says v1.37.3, with a patch of every node.
  - A sync without `--apply` restarts nothing (2), one with `--apply` is interrupted after the first API server (8), and the next one finishes and applies the patch (1, 7).
  - Then the file says v1.37.4, and the steps of `cluster upgrade` run as they do today. The step that syncs a bump alone with `--apply` and expects no upgrade becomes one without `--apply` that shows the dry run (4).
- **Once by hand, on VMs:** the lost nodes of 13 and 14.
- **Not shown live:** a step past its limit, a failed dry run, an added node, a lost quorum, and a cluster with one control plane.
- **Pages that change with it:** the design page and its flowchart, [the upgrade procedure](../../../../docs/procedures/upgrade-kubernetes.md) with its warning, and the runbooks that say what a sync does with an open upgrade.
- **Release note:** `Changed`: a sync now upgrades Kubernetes when the file is ahead, `--apply` does it unattended, and a sync without `--apply` pulls the images. v0.2.4's notes said that a sync no longer upgrades.
