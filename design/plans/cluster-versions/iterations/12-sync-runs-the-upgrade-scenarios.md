Status: draft

# `cluster sync` runs the Kubernetes upgrade: scenarios

Iteration 12 of [the plan](../design.md#iterations). [What the maintainer decided](../decisions.md#what-the-guard-from-the-policy-holds-in-cluster-sync) is the base; [what sync holds today](../../../kubernetes-upgrades.md#what-sync-holds) is iteration 10's.

- **The outcome:** where `autark8s cluster sync` refuses a plan only because the upgrade has not run, it runs the upgrade itself, in order, and then applies the plan.
- **What the adopter types does not change:** `autark8s cluster sync <cluster>`, with no new flag.
- **`autark8s cluster upgrade` stays as it is:** its output, question and exit codes.

## The rule

The plan is judged whole, after it is made and before the question. It is never split.

| The plan, by what the nodes that answer run                                                                                | Sync                                                                                                                                  |
| -------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| changes a machine config or adds a node, while a running node is a minor behind the file and an upgrade can bring it there | **upgrade first:** upgrades, then applies the plan                                                                                    |
| gives no node a version, and the file is ahead of a running node, within a minor or across one                             | **upgrade first**                                                                                                                     |
| brings back a lost node, while an API server is a minor behind the file and an upgrade can bring it there                  | **node first:** applies the whole plan with the version the cluster runs, upgrades, then writes the file's version to the config ISOs |
| breaks the policy, and neither order can hold it                                                                           | refuses                                                                                                                               |
| brings back a lost node, and every API server is on the file's minor                                                       | applies the plan as it is, and names the nodes it leaves behind                                                                       |
| changes a machine config or makes a node within a minor                                                                    | applies the plan as it is, and names the nodes it leaves behind                                                                       |
| anything else, or no node answers                                                                                          | as today                                                                                                                              |

- **The upgrade is the one `cluster upgrade` runs,** in the same order: `talosctl`'s dry run, the check of etcd and the nodes, the question, the upgrade with its limit per step, and the read after it. The question is sync's own, and the only one.
- **So a sync without `--apply` runs `talosctl`'s dry run too** when it would upgrade. That pulls the new images onto every node and applies each control plane's machine config again, unchanged ([why](../../../kubernetes-upgrades.md#the-dry-run)). A dry run that fails ends the sync before the question.
- **Upgrade first goes before everything else sync changes:** DNS, the rendered files and the VMs. An upgrade that does not finish leaves all of them as they were.

### Node first

- **A lost node** is one the cluster had whose VM is gone, with its disk or without, and that this plan makes or starts again. A node that is new to the file is not lost.
- **Why the upgrade can't go first:** it fails on the lost node at once while Kubernetes lists it ([seen live](../findings.md#a-control-plane-lost-in-the-middle-of-a-minor-upgrade)). And the policy forbids making the node on the file's version while an API server is a minor behind.
- **`talosctl`'s dry run can't go before the question here,** for the same reason: it fails while Kubernetes lists a node that does not answer. It runs once the lost node is back and `Ready`, after the yes.
- **The version the cluster runs** is the oldest API server's among the nodes that answer. With every node on one version it is that one. After an upgrade that stopped between two API servers it is the older minor, which the policy allows for the lost node.
- **The plan made with that version is held to the same policy.** If it would take a component of a changed node back a minor, sync refuses.
- **Why it is not the order for everything:** after an upgrade that stopped halfway, a machine config applied with the older version would take changed control planes back a minor. Upgrading first never does. It also lets `talosctl` find what the new version removed before anything has changed.

### What each refusal of iteration 10 becomes

| Refused today                                                                         | Now           | Why                                                                            |
| ------------------------------------------------------------------------------------- | ------------- | ------------------------------------------------------------------------------ |
| a config change, the file one minor ahead                                             | upgrade first | the upgrade removes the reason                                                 |
| a config change, an upgrade stopped halfway                                           | upgrade first | the upgrade carries on                                                         |
| an added node, an API server one minor behind                                         | upgrade first | the upgrade moves the API servers first                                        |
| a lost node made again, an API server one minor behind                                | node first    | the node is made on the version the cluster runs, and the upgrade can then run |
| a config change beside a lost node, the changed nodes on the version the cluster runs | node first    | the change is applied with that version                                        |
| a config change beside a lost node, a changed node on both minors                     | refuses       | the file's version skips the order, and the older one takes the node back      |
| the file two minors or more ahead                                                     | refuses       | `talosctl` skips no minor                                                      |
| the file a minor behind the nodes, a config change or a made control plane            | refuses       | `talosctl` does not go back a minor                                            |
| a made kubelet more than three minors older, or API servers two minors apart          | refuses       | the file is behind there too                                                   |

The last three keep their texts and their ways on.

## Scenarios

The cluster is `small`: three control planes and a worker. Unless a scenario says otherwise, the nodes run v1.36.8 and the file says v1.37.4. The numbers name the scenarios and are not in order.

### Sync upgrades first

**1. A config change: one sync upgrades and applies**

- **Given** I changed `kubernetes_version`, and a Talos patch that changes every node's machine config
- **When** I run `autark8s cluster sync small`
- **Then** it shows the plan, and then on standard output what it does first:

  ```text
  would upgrade small from Kubernetes v1.36.8 to v1.37.4 first, one component and one node at a time, and then make this plan's changes
  ```

- **And** it runs `talosctl`'s dry run and shows it, as `cluster upgrade` does: each component's change on each node. Then it asks its one question:

  ```text
  upgrade small to Kubernetes v1.37.4 and then make these changes? [y/N]
  ```

- **And** on `y` it upgrades, with no second dry run, showing its progress and asking nothing more, then says:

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
- **Then** it prints the same, the dry run included, asks nothing, upgrades and applies
- **Level:** a Go test; the `upgrade` stage

**3. A dry run or a no changes no version and nothing of the plan**

- **Given** scenario 1
- **When** I answer `n`, or run it outside a terminal without `--apply`
- **Then** it has shown the plan, the `would upgrade` line and `talosctl`'s dry run, and exits 0
- **And** it ends with the first line on an `n`, and with the second outside a terminal:

  ```text
  nothing changed: small still runs Kubernetes v1.36.8
  dry run: nothing changed: small still runs Kubernetes v1.36.8; pass --apply to make the change
  ```

- **And** what it has done is what the dry run does: the new images are on the nodes, and each control plane's machine config was applied again, unchanged. No component restarted, and DNS, the files and the VMs are as before. A later upgrade finds the images there
- **Level:** Go tests; the `upgrade` stage

**4. An added node joins after the upgrade**

- **Given** I added `small-worker-2` to the file
- **Then** sync upgrades the four running nodes first, and `small-worker-2` joins on v1.37.4 after it
- **And** it does the same when an earlier upgrade stopped with every API server on v1.37.4 and kubelets still on v1.36.8
- **Level:** Go tests

**5. An etcd or a node that is not healthy is named before the question**

- **Given** scenario 1, and etcd is not healthy on `small-cp-2`
- **Then** after the dry run and above the question it says, on standard error:

  ```text
  etcd is not healthy on small-cp-2 (10.32.1.12)
  an upgrade can stop halfway while this lasts
  ```

- **And** it refuses nothing: the question follows, and `--apply` goes on
- **And** it is the check `cluster upgrade` makes, at the same point
- **Level:** a Go test

### When the upgrade does not start or finish

**6. Its dry run fails: sync ends before its question**

- **Given** scenario 1
- **When** `talosctl`'s dry run fails, for a removed feature gate, an image that can't be pulled or a node that does not answer
- **Then** sync passes on what `talosctl` said, names what the check finds, asks nothing, and exits 1 with or without `--apply`:

  ```text
  talosctl upgrade-k8s failed with exit status 1: what it said is above; no version changed, and none of the plan's changes are made
  ```

- **And** a dry run that takes more than 10 minutes for a step, or whose steps sync can't follow, ends it there too, with the reason `cluster upgrade` gives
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
- **And** a Ctrl-C during the dry run ends sync before its question, with nothing changed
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

### A lost node comes back first

**11. One sync brings the node back and upgrades**

- **Given** `small-worker-1` is lost, VM and disk, and every other node runs v1.36.8
- **When** I run `autark8s cluster sync small`
- **Then** it shows one plan, the one it applies first, made with v1.36.8. Then on standard output, above its one question:

  ```text
  would bring back small-worker-1 on Kubernetes v1.36.8, which small runs, with all of this plan's changes
  would then upgrade small from Kubernetes v1.36.8 to v1.37.4, one component and one node at a time, and write v1.37.4 to the nodes' config ISOs
  the upgrade's dry run needs small-worker-1: it runs once the node is back, and if it fails, no version changes
  make these changes to small and then upgrade it to Kubernetes v1.37.4? [y/N]
  ```

- **And** above the question it names what the check of etcd and the nodes finds, as in scenario 5, but not the lost node itself
- **And** on `y`, or with `--apply`, it applies that plan and waits until `small-worker-1` is `Ready`. Then it runs `talosctl`'s dry run, the check and the upgrade, asking nothing more, and says between the steps:

  ```text
  small-worker-1 is Ready on Kubernetes v1.36.8: now the upgrade
  all 4 nodes of small are Ready on Kubernetes v1.37.4
  upgraded small to Kubernetes v1.37.4: now the nodes' config ISOs
  ```

- **And** it writes v1.37.4 to the config ISOs, as a sync of the version alone does today, and exits 0. The last lines are OpenTofu's, as in any sync
- **And** the next sync says `small matches its topology: nothing changed`
- **And** a node whose VM alone is gone, and a lost control plane, go the same way. For a control plane sync also waits until its etcd is healthy
- **And** on an `n`, or without `--apply` outside a terminal, nothing has changed at all: no image was pulled
- **Level:** Go tests; once by hand on VMs, with a lost worker

**21. A config change beside the lost node is applied with the running version**

- **Given** scenario 11, and a patch that changes every node's machine config
- **Then** the first step also changes those configs. The running nodes stay on v1.36.8 until the upgrade
- **And** above the `would then upgrade` line sync says:

  ```text
  the changed machine configs run on Kubernetes v1.36.8 until the upgrade: a setting only v1.37 knows can stop a component
  ```

- **Level:** Go tests; once by hand on VMs, together with 11

**22. A control plane lost between two API servers' upgrades**

- **Given** an upgrade stopped with the API server of `small-cp-1` on v1.37.4, `small-cp-2` on v1.36.8 and every kubelet on v1.36.8, and then `small-cp-3` was lost
- **When** I run the sync, with no config change
- **Then** it does what scenario 11 says: `small-cp-3` comes back on v1.36.8, `small-cp-1` keeps what it runs, and the upgrade carries on
- **Level:** Go tests; once by hand on VMs

**23. The node does not come back, or the upgrade stops**

- **Given** scenario 11, and I said yes
- **When** `small-worker-1` is not `Ready` 10 minutes after the apply
- **Then** sync starts no upgrade and exits 1 with:

  ```text
  small-worker-1 (10.32.1.11) is not Ready 10 minutes after it was brought back. The plan's changes are made, and the upgrade to Kubernetes v1.37.4 is not started: run `autark8s cluster sync small` again once small-worker-1 is healthy
  ```

- **And** when the node came back and the upgrade's dry run then fails, or the upgrade stops, sync does what scenarios 6 and 7 say. In place of `none of the plan's changes are made` it says:

  ```text
  the plan's changes are made, and the nodes' config ISOs still hold Kubernetes v1.36.8
  ```

- **And** a kubelet found on another version after the upgrade fails the sync in the same way
- **And** Ctrl-C in the wait or the upgrade ends the same way, with no `talosctl` left running
- **And** in each case the cluster has its node back, and what the upgrade did not reach runs v1.36.8. The next sync finds a bump alone (scenario 19): it upgrades, then writes the config ISOs
- **And** when OpenTofu fails in the first step, sync ends with its error, as today, and starts no upgrade
- **Level:** Go tests

**24. Too many control planes are lost for an upgrade**

- **Given** `small-cp-2` and `small-cp-3` are lost and `small-cp-1` answers, so etcd has no quorum
- **Then** sync brings both back on v1.36.8, does not wait, and runs neither the dry run nor the upgrade. Before its question it says, in place of the lines about the upgrade:

  ```text
  small has lost too many control planes to upgrade now: run `autark8s cluster upgrade small` once it is back, then sync again
  ```

- **And** the [recovery of its etcd](../../../../docs/runbooks/restore-etcd-after-quorum-is-lost.md) goes on from there
- **Level:** Go tests

**12. A lost node once every API server is on the file's minor**

- **Given** an upgrade stopped with every API server on v1.37.4 and every kubelet on v1.36.8, and then `small-cp-3` was lost
- **When** I run the sync
- **Then** the policy allows the plan: sync applies it as it is, upgrades nothing, and before its question says on standard error:

  ```text
  this plan does not bring small-cp-1, small-cp-2 and small-worker-1 to Kubernetes v1.37.4: run `autark8s cluster upgrade small` after it
  ```

- **And** `small-cp-3` joins on v1.37.4, and that command then finishes the upgrade
- **Level:** Go tests; once by hand on VMs

### What stays a refusal

Each comes before the question, with or without `--apply`, changes nothing and exits 1.

**13. A config change beside a lost node, with control planes on both minors**

- **Given** scenario 12 or 22, and a patch that changes every node's machine config
- **Then** sync refuses, in both cases with:

  ```text
  small runs Kubernetes v1.36.8 and v1.37.4 and its file says v1.37.4, another minor. This plan would give small-cp-1, small-cp-2 and small-worker-1 v1.37.4 at once and in no order. No upgrade runs without small-cp-3: take the change of the machine configs out, sync, then put it back and sync again.
  ```

- **And** that way on works. The first sync is scenario 12 or 22, and the second upgrades first where nodes are still behind
- **Level:** Go tests

**14. The file is behind the nodes, or two minors ahead**

- **Given** a config change, with the file on v1.36.8 and the nodes on v1.37.4, or the file on v1.38.1 and the nodes on v1.36.8
- **Then** sync refuses with today's texts, and no `would upgrade` line is printed
- **Level:** the Go tests of iteration 10, unchanged

### A dead node that leaves the file

**15. A dead node taken out of the file**

- **Given** `small-cp-3` is lost, I took it out of the file, and Kubernetes still lists it
- **When** a sync would upgrade
- **Then** the upgrade's dry run fails before the question, as in scenario 6, and above the error sync also says:

  ```text
  small-cp-3 is not in the cluster's file, but Kubernetes still lists it. If it is gone for good, run `kubectl delete node small-cp-3`, then sync again
  ```

- **And** the sync after that upgrades and applies the plan. Sync never deletes the node object itself
- **And** node first does not change this: the file no longer has the node, so no plan makes it again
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
- **Then** sync says `could not read the Kubernetes version of small-worker-1 (10.32.1.11): not checked.`, and the nodes that answered decide: it would upgrade first. The dry run then fails before the question, as in scenario 6
- **And** to sync something else before that node is healthy, I set `kubernetes_version` back to what the nodes run
- **And** with no node answering, sync upgrades nothing, prints today's line and goes on, so a cluster that is down can still be recovered
- **Level:** Go tests

**18. `cluster upgrade` alone**

- **Given** any state above
- **When** I run `autark8s cluster upgrade small`
- **Then** it does and prints what it does today
- **Level:** its Go tests and its steps of the `upgrade` stage, unchanged

### A bump with nothing else

Until now such a sync writes the version to the config ISOs and upgrades nothing.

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

- **Given** the same, but the file is behind the nodes, or the plan also starts a lost node's VM again and every API server is on the file's minor
- **Then** sync applies the plan as today. With the VM, or the file a patch behind, it also prints the line of scenario 12. With the file a minor behind it says nothing: no upgrade goes back
- **Level:** Go tests

**What it costs:** a bump alone reads the nodes, up to 20 seconds with one that does not answer, and runs `talosctl`'s dry run, also without `--apply`. Anything that runs `sync --apply` by itself upgrades the cluster when the bump is merged. v0.2.4's notes told adopters that a sync no longer upgrades Kubernetes.

## Not in this iteration

- **Going on to the upgrade in scenario 12.** The node is made on the file's version, so the next plan is empty and no later sync could carry on an upgrade that stopped. One command finishes it.
- **Removing a lost node from Kubernetes and adding it again.** The maintainer rejected it as too complicated.
- **An upgrade on a sync whose plan is empty.** Such a sync still reads no node. The reminder belongs to iteration 5.
- **Going back a patch.** Only `cluster upgrade` does that.
- **Draining** (iteration 11), and the check of the versions the platform's components support (iteration 8).

## For the maintainer to decide

1. **An added node after an upgrade stopped past the API servers** (scenario 4). Two decisions meet: the policy allows this plan as it is, and the next sync carries a stopped upgrade on. Pick: carry on first. Otherwise the node is added, the plan is then empty, and no later sync finishes the upgrade. It holds for a config change of a node already on the file's minor too, which iteration 10 lets through while others are behind.
2. **The plan is not made again after the upgrade.** Pick: apply the plan the yes was given to, even with a node that is not `Ready`, which sync names. A new plan could hold changes nobody saw. Node first can't avoid a second plan, for the config ISOs: sync applies it only when it carries the version and nothing else, and otherwise fails and says to sync again.
3. **A line for nodes a plan leaves on the old version** (scenarios 12 and 16). Pick: print it. It ends the silence iteration 10 approved for a node added within a minor, because people will now expect sync to upgrade.
4. **A node whose VM alone is gone, across a minor** (scenario 11). Pick: node first too, though the policy allows its plan as it is. One sync then does it all, and a disk left empty by an apply that stopped is never installed on the newer version.
5. **No upgrade when etcd has lost its quorum** (scenario 24). Pick: bring the nodes back and stop there. An upgrade can't succeed before the recovery, and waiting for it would hold the recovery up.

## For the builder to verify first

- **How sync gives OpenTofu another Kubernetes version than the file states.** Settle it before building. The `topology` module reads the version from the cluster's file (`tofu/modules/topology/outputs.tf`), and no variable replaces it.
  - **A variable** needs a change to the modules and to each project's `tofu/clusters/<cluster>/main.tf`, which has to declare it and pass it on. That file is a starter, so the [update journey](../../../../docs/contributing/update-journey.md) applies. OpenTofu ignores a `TF_VAR_` that a root does not declare, so a project without the change would make the node on the file's version, with no error.
  - **A file sync writes and the module reads,** such as in the root's `.terraform/`, needs a change to the modules alone. One left behind by a killed sync must never reach a later plan.
  - **Never by editing the cluster's file,** which is the adopter's.
  - **Either way,** sync has to see that the plan holds the version it asked for before it applies it. Where it can't, it refuses as iteration 10 does.
- **That a node made on the running version and then upgraded leaves a version-only plan,** and that sync can tell such a plan from any other.
- **That only the plan to be applied is shown.** Sync has to make one with the file's version to judge it, and today a plan is printed while it is made.
- **That the wait can't take a lost node for `Ready`** from what Kubernetes last knew of it.
- **That a plan saved before the upgrade applies cleanly after it,** on VMs, and changes no version. If OpenTofu or the provider refuses it, or it moves a component, stop and say so.
- **That the plan tells a lost node from one that is replaced while it runs,** by a create with no delete of its system disk or VM, and from a new one, by its `talos_machine`.
- **That a bump alone can be told from the plan,** and from a change of `talos_version` alone, which must upgrade no Kubernetes.
- **That a cut-off reader does not end sync before `talosctl` does:** `cluster upgrade` handles `SIGPIPE` for this, and sync does not.
- **That the certificates last:** the upgrade needs its 12-hour one, and OpenTofu a new one for the apply after it.
- **That the `upgrade` stage can start at v1.36.8,** and how much longer it then takes.

## What is shown where

- **Go tests:** every scenario.
- **The dev platform's [`upgrade` stage](../../../../docs/contributing/dev-platform-tests.md#the-upgrade-stage), on VMs:** the cluster starts at v1.36.8 and the file says v1.37.3, with a patch of every node.
  - A sync without `--apply` shows both dry runs and restarts nothing (3), a sync with `--apply` is interrupted after the first API server (9), and the next one finishes and applies the patch (1, 2, 8).
  - Then the file says v1.37.4, and the steps of `cluster upgrade` run as they do today (18). The step that syncs a bump alone with `--apply` and expects no upgrade becomes one without `--apply` that shows the upgrade's dry run (19).
- **Once by hand, on VMs:** the lost nodes of 11 with 21, 12, 15 and 22.
  - **Nobody has run node first yet.** The nearest is a spike that did the same by hand on VMs, with a lost control plane: set the version back, sync, set it forward, upgrade ([findings](../findings.md#a-control-plane-lost-in-the-middle-of-a-minor-upgrade)). A lost worker, a config change beside it and the wait between the steps have not been run at all.
- **Not shown live:** a step past its limit, a failed dry run, an added node, a node that does not come back, a lost quorum, and a cluster with one control plane.
- **Pages that change with it:** the design page and its flowchart, [the upgrade procedure](../../../../docs/procedures/upgrade-kubernetes.md) with its warning, and the runbooks that say what a sync does with an open upgrade.
- **Release note:** `Changed`: a sync can now upgrade Kubernetes, and `--apply` does it unattended.
