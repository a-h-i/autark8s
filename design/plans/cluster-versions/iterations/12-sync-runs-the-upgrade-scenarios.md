Status: draft

# `cluster sync` runs the Kubernetes upgrade: scenarios

Iteration 12 of [the plan](../design.md#iterations). [What the maintainer decided](../decisions.md#what-the-guard-from-the-policy-holds-in-cluster-sync) is the base; [what sync holds today](../../../kubernetes-upgrades.md#what-sync-holds) is iteration 10's.

- **The outcome:** where `autark8s cluster sync` refuses a plan only because the upgrade has not run, it runs the upgrade itself, in order, and then applies the plan.
- **What the adopter types does not change:** `autark8s cluster sync <cluster>`, with no new flag.
- **`autark8s cluster upgrade` stays as it is:** its output, question and exit codes.

## The rule

The plan is judged whole, after it is shown and before the question. It is never split.

| The plan, by what the nodes that answer run                                                                                | Sync                                                            |
| -------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------- |
| changes a machine config or adds a node, while a running node is a minor behind the file and an upgrade can bring it there | upgrades first, then applies the plan                           |
| breaks the policy, and an upgrade can't reach the file's version, or can't run because a node is lost                      | refuses                                                         |
| makes a lost node again, and the policy allows it                                                                          | applies the plan as it is, and names the nodes it leaves behind |
| changes a machine config or makes a node within a minor                                                                    | applies the plan as it is, and names the nodes it leaves behind |
| gives no node a version, and the file is ahead of a running node ([to confirm](#a-bump-with-nothing-else))                 | upgrades first, then applies the plan                           |
| anything else, or no node answers                                                                                          | as today                                                        |

- **A lost node** is one the cluster had whose VM is gone, with its disk or without, and that this plan makes or starts again. The upgrade fails on it at once while Kubernetes lists it ([seen live](../findings.md#a-control-plane-lost-in-the-middle-of-a-minor-upgrade)). A node that is new to the file is not lost.
- **The upgrade is the one `cluster upgrade --apply` runs:** `talosctl`'s dry run, the check, the upgrade with its limit per step, and the read after it.
- **It goes before everything else sync changes:** DNS, the rendered files and the VMs. An upgrade that does not finish leaves all of them as they were.

### What each refusal of iteration 10 becomes

| Refused today                                                                | Now            | Why                                                                               |
| ---------------------------------------------------------------------------- | -------------- | --------------------------------------------------------------------------------- |
| a config change, the file one minor ahead                                    | upgrades first | the upgrade removes the reason                                                    |
| a config change, an upgrade stopped halfway                                  | upgrades first | the upgrade carries on                                                            |
| an added node, an API server one minor behind                                | upgrades first | the upgrade moves the API servers first                                           |
| a lost node made again, an API server one minor behind                       | refuses        | the policy forbids making it before the upgrade, and the upgrade fails without it |
| a config change across a minor in a plan that also brings back a lost node   | refuses        | the same: the upgrade fails without the node. The way on named today fails here   |
| the file two minors or more ahead                                            | refuses        | `talosctl` skips no minor                                                         |
| the file a minor behind the nodes, a config change or a made control plane   | refuses        | `talosctl` does not go back a minor                                               |
| a made kubelet more than three minors older, or API servers two minors apart | refuses        | the file is behind there too                                                      |

The last three keep their texts and their ways on.

## Scenarios

The cluster is `small`: three control planes and a worker. Unless a scenario says otherwise, the nodes run v1.36.8 and the file says v1.37.4.

### Sync upgrades first

**1. A config change: one sync upgrades and applies**

- **Given** I changed `kubernetes_version`, and a Talos patch that changes every node's machine config
- **When** I run `autark8s cluster sync small`
- **Then** it shows the plan, and then on standard output what it does first, above its one question:

  ```text
  would upgrade small from Kubernetes v1.36.8 to v1.37.4 first, one component and one node at a time, and then make this plan's changes
  upgrade small to Kubernetes v1.37.4 and then make these changes? [y/N]
  ```

- **And** on `y` it runs the upgrade, showing its progress and asking nothing more, then says:

  ```text
  all 4 nodes of small are Ready on Kubernetes v1.37.4
  upgraded small to Kubernetes v1.37.4: now the plan's changes
  ```

- **And** it applies the plan I said yes to, and exits 0. Every node runs v1.37.4 with the changed config
- **And** the next sync says `small matches its topology: nothing changed`
- **Level:** Go tests; the `upgrade` stage

**2. `--apply` does the same unattended**

- **Given** scenario 1
- **When** I run it with `--apply`
- **Then** it prints the `would upgrade` line, asks nothing, upgrades and applies
- **Level:** a Go test; the `upgrade` stage

**3. A dry run or a no changes nothing**

- **Given** scenario 1
- **When** I answer `n`, or run it outside a terminal without `--apply`
- **Then** it has printed the `would upgrade` line, ends as today with `nothing changed` or `dry run: nothing changed; pass --apply to make the change`, and exits 0
- **And** `talosctl upgrade-k8s` was not run, not even its dry run: that pulls images onto every node and applies each control plane's config again
- **Level:** Go tests; the `upgrade` stage

**4. An added node joins after the upgrade**

- **Given** I added `small-worker-2` to the file
- **Then** sync upgrades the four running nodes first, and `small-worker-2` joins on v1.37.4 after it
- **And** it does the same when an earlier upgrade stopped with every API server on v1.37.4 and kubelets still on v1.36.8
- **Level:** Go tests

**5. An etcd or a node that is not healthy is named before the question**

- **Given** scenario 1, and etcd is not healthy on `small-cp-2`
- **Then** above the question it says, on standard error:

  ```text
  etcd is not healthy on small-cp-2 (10.32.1.12)
  an upgrade can stop halfway while this lasts
  ```

- **And** it refuses nothing: the question follows, and `--apply` goes on
- **And** this is the check `cluster upgrade` makes after its dry run. Sync makes it before its question, and not again after a dry run that passed
- **Level:** a Go test

### When the upgrade does not finish

**6. Its dry run fails: nothing has changed**

- **Given** scenario 1, and I said yes
- **When** `talosctl`'s dry run fails, for a removed feature gate or a node that does not answer
- **Then** sync passes on what `talosctl` said, names what the check finds, and exits 1 with:

  ```text
  talosctl upgrade-k8s failed with exit status 1: what it said is above; no version changed, and none of the plan's changes are made
  ```

- **And** DNS, the rendered files and the VMs are as before
- **Level:** Go tests

**7. The upgrade stops halfway: the plan waits**

- **Given** scenario 1, and I said yes
- **When** the kubelet of `small-cp-2` takes more than 10 minutes, or `talosctl` fails in the middle
- **Then** sync lists what the run finished on each node and what the check finds, as `cluster upgrade` does, then says:

  ```text
  none of the plan's changes are made. Run `autark8s cluster sync small` again: it carries on from there once small-cp-2 (10.32.1.12) is healthy
  ```

- **And** it exits 1 with the error `cluster upgrade` gives, and has applied nothing of the plan
- **And** where the check found a fault, the line ends `again once that is fixed: it carries on from there`
- **Level:** Go tests

**8. The next sync carries on**

- **Given** scenario 7, and the node is healthy again
- **When** I run the same sync
- **Then** it shows the same plan and the `would upgrade` line, finishes the upgrade on a yes or `--apply`, and applies the plan
- **And** `autark8s cluster upgrade small` and then a sync ends the same way
- **Level:** Go tests; the `upgrade` stage, after an interrupt

**9. Ctrl-C during the upgrade stops the sync**

- **Given** scenario 1, and the upgrade is running
- **When** I press Ctrl-C
- **Then** no `talosctl` is left running, sync says what scenario 7 says, exits as an interrupted `cluster upgrade` does, and applies nothing of the plan
- **And** a Ctrl-C after the last node, while sync reads the nodes once more, also applies nothing. It says that the upgrade is done and the plan's changes are not made, and it fails
- **Level:** Go tests; the first part on the `upgrade` stage

**10. A kubelet that is not on the version stops the plan; a node that is not `Ready` does not**

- **Given** `talosctl` ended well
- **When** the read after it finds a kubelet on another version
- **Then** sync exits 1, applies nothing of the plan, and says:

  ```text
  small is not on Kubernetes v1.37.4 on every node, and none of the plan's changes are made: run `autark8s cluster sync small` again
  ```

- **And** a node that is not `Ready`, an etcd that is not healthy or a read that failed is named, and the plan is applied
- **Level:** Go tests

### What stays a refusal

Each comes before the question, with or without `--apply`, changes nothing and exits 1.

**11. A lost node while an API server is a minor behind**

- **Given** `small-worker-1` is lost, VM and disk, and the plan makes it again
- **Then** sync refuses with:

  ```text
  small-worker-1 would join on Kubernetes v1.37.4 while small-cp-1, small-cp-2 and small-cp-3 run the API server of v1.36.8. A kubelet must not be a minor newer than an API server. No upgrade runs without small-worker-1: set kubernetes_version back to v1.36.8, sync, then set it forward and upgrade.
  ```

- **And** that way on ends healthy. It takes two syncs, because the node has to be made on the old version. The first sync makes it on v1.36.8, with no word of an upgrade
- **Level:** Go tests. The way on [was seen live](../findings.md#a-control-plane-lost-in-the-middle-of-a-minor-upgrade)

**12. A lost node once every API server is on the file's minor goes through**

- **Given** an upgrade stopped with every API server on v1.37.4 and every kubelet on v1.36.8, and then `small-cp-3` was lost
- **When** I run the sync
- **Then** it upgrades nothing, applies the plan as it is, and before its question says on standard error:

  ```text
  this plan does not bring small-cp-1, small-cp-2 and small-worker-1 to Kubernetes v1.37.4: run `autark8s cluster upgrade small` after it
  ```

- **And** `small-cp-3` joins on v1.37.4, and that command then finishes the upgrade
- **Level:** Go tests; once by hand on VMs

**13. A config change beside a lost node**

- **Given** scenario 12, and a patch that changes every node's machine config
- **Then** sync refuses with:

  ```text
  small runs Kubernetes v1.36.8 and v1.37.4 and its file says v1.37.4, another minor. This plan would give small-cp-1, small-cp-2 and small-worker-1 v1.37.4 at once and in no order. No upgrade runs without small-cp-3: take the change of the machine configs out, sync, then put it back and sync again.
  ```

- **And** a plan that breaks both this and scenario 11 is refused with both texts
- **Level:** Go tests

**14. The file is behind the nodes, or two minors ahead**

- **Given** a config change, with the file on v1.36.8 and the nodes on v1.37.4, or the file on v1.38.1 and the nodes on v1.36.8
- **Then** sync refuses with today's texts, and no `would upgrade` line is printed
- **Level:** the Go tests of iteration 10, unchanged

**15. A dead node taken out of the file**

- **Given** `small-cp-3` is lost, I took it out of the file, and Kubernetes still lists it
- **When** sync starts the upgrade
- **Then** the upgrade's dry run fails as in scenario 6, and above the error sync also says:

  ```text
  small-cp-3 is not in the cluster's file, but Kubernetes still lists it. If it is gone for good, run `kubectl delete node small-cp-3`, then sync again
  ```

- **And** the sync after that upgrades and applies the plan. Sync never deletes the node object itself
- **Level:** Go tests; once by hand on VMs

### What it must not change

**16. Within a minor a config change or a made node is applied as it is**

- **Given** the nodes run v1.37.3 and the file says v1.37.4
- **When** the plan changes a machine config, adds a node or makes a lost one again
- **Then** sync does not upgrade: the policy allows the plan. A config change keeps today's line, `this plan also moves ...`
- **And** where the plan leaves running nodes on v1.37.3, sync also prints the line of scenario 12, naming them. Without it, the next sync would say `nothing changed` with the cluster still on the old patch
- **Level:** Go tests; the `upgrade` stage has the config change today

**17. Nodes that do not answer**

- **Given** scenario 1, and `small-worker-1` does not answer
- **Then** sync says `could not read the Kubernetes version of small-worker-1 (10.32.1.11): not checked.`, and the nodes that answered decide: it would upgrade first. On a yes, the dry run fails as in scenario 6
- **And** with no node answering, sync upgrades nothing, prints today's line and goes on, so a cluster that is down can still be recovered
- **Level:** Go tests

**18. `cluster upgrade` alone**

- **Given** any state above
- **When** I run `autark8s cluster upgrade small`
- **Then** it does and prints what it does today
- **Level:** its Go tests and its steps of the `upgrade` stage, unchanged

### A bump with nothing else

**To confirm by the maintainer.** Today such a sync writes the version to the config ISOs and upgrades nothing. These two scenarios can be cut without changing the others.

**19. A bump alone upgrades too, within a minor and across one**

- **Given** I changed `kubernetes_version` and nothing that gives a node a version, and the file is ahead of a running node
- **When** I run the sync
- **Then** it does what scenarios 1 to 10 say: upgrades first, then writes the config ISOs
- **And** with the file two minors or more ahead it refuses:

  ```text
  small runs Kubernetes v1.36.8 and its file says v1.38.1. `autark8s cluster upgrade` skips no minor: set kubernetes_version to a version of v1.37, run `autark8s cluster upgrade small`, and go on from there.
  ```

- **Level:** Go tests; the `upgrade` stage

**20. A bump that sync does not upgrade for**

- **Given** the same, but the file is behind the nodes, or the plan only starts a lost node's VM again
- **Then** sync applies the plan as today. With the VM, or the file a patch behind, it also prints the line of scenario 12. With the file a minor behind it says nothing: no upgrade goes back
- **Level:** Go tests

**The two readings:**

- **Yes, it upgrades (my pick).** The file is declarative, and the bump alone is the most common way to ask for an upgrade. Without it, a sysctl changed beside the bump would trigger a minor upgrade, and the bump itself would not. The plain sync would also end in success with the cluster on the old version, and the next one would say `nothing changed`.
- **No, it stays as today.** This is the letter of "a plan the policy allows is applied as it is", and the smaller build. Then the sync should at least print the line of scenario 12.
- **The cost of yes:** a bump alone reads the nodes, up to 20 seconds with one that does not answer, and anything that runs `sync --apply` by itself upgrades the cluster when the bump is merged. v0.2.4's notes told adopters that a sync no longer upgrades Kubernetes.

## Not in this iteration

- **`talosctl`'s dry run before sync's question.** `autark8s cluster upgrade small` shows it, and asks before it upgrades.
- **Bringing back a lost node across a minor in one sync.** It needs the node made on a version the file does not state, and a second plan: the split that was decided against.
- **An upgrade on a sync whose plan is empty.** Such a sync still reads no node. The reminder belongs to iteration 5.
- **Going back a patch.** Only `cluster upgrade` does that.
- **Draining** (iteration 11), and the check of the versions the platform's components support (iteration 8).

## For the maintainer to decide

1. **Does a bump alone upgrade?** Pick: yes ([scenarios 19 and 20](#a-bump-with-nothing-else)).
2. **An added node after an upgrade stopped past the API servers** (scenario 4). Two decisions meet: the policy allows this plan as it is, and the next sync carries a stopped upgrade on. Pick: carry on first. Otherwise the node is added, the plan is then empty, and no later sync finishes the upgrade. It holds for a config change of a node already on the file's minor too, which iteration 10 lets through while others are behind.
3. **A lost node across a minor stays a refusal** (scenarios 11 and 13). Pick: refuse before the question, with a way on that was seen to work, and not start an upgrade that is known to fail.
4. **What sync shows before its question.** Pick: the versions, and the check of etcd and the nodes, which only reads. `talosctl`'s dry run comes after the yes. Its cost: a removed flag is found only then, with nothing changed yet.
5. **The plan is not made again after the upgrade.** Pick: apply the plan the yes was given to, even with a node that is not `Ready`, which sync names. A new plan could hold changes nobody saw, and the upgrade changes nothing OpenTofu keeps in its state.
6. **A line for nodes a plan leaves on the old version** (scenarios 12 and 16). Pick: print it. It ends the silence iteration 10 approved for a node added within a minor, because people will now expect sync to upgrade.

## For the builder to verify first

- **That a plan saved before the upgrade applies cleanly after it,** on VMs, and changes no version. If OpenTofu or the provider refuses it, or it moves a component, stop and say so.
- **That the plan tells a lost node from one that is replaced while it runs,** by a create with no delete of its system disk or VM, and from a new one, by its `talos_machine`.
- **That a bump alone can be told from the plan,** and from a change of `talos_version` alone, which must upgrade no Kubernetes.
- **That a cut-off reader does not end sync before `talosctl` does:** `cluster upgrade` handles `SIGPIPE` for this, and sync does not.
- **That the certificates last:** the upgrade needs its 12-hour one, and OpenTofu a new one for the apply after it.
- **That the `upgrade` stage can start at v1.36.8,** and how much longer it then takes.

## What is shown where

- **Go tests:** every scenario.
- **The dev platform's [`upgrade` stage](../../../../docs/contributing/dev-platform-tests.md#the-upgrade-stage), on VMs:** the cluster starts at v1.36.8 and the file says v1.37.3, with a patch of every node.
  - A dry run changes nothing (3), a sync with `--apply` is interrupted after the first API server (9), and the next one finishes and applies the patch (1, 2, 8).
  - Then the file says v1.37.4, and the steps of `cluster upgrade` run as they do today (18). The step that syncs a bump alone with `--apply` and expects no upgrade becomes a dry run that says it would upgrade (19).
- **Once by hand, on VMs:** the lost nodes of 12 and 15.
- **Not shown live:** a step past its limit, a failed dry run, an added node, and a cluster with one control plane.
- **Pages that change with it:** the design page and its flowchart, [the upgrade procedure](../../../../docs/procedures/upgrade-kubernetes.md) with its warning, and the runbooks that say what a sync does with an open upgrade.
- **Release note:** `Changed`: a sync can now upgrade Kubernetes, and `--apply` does it unattended.
