Status: draft

# `cluster sync` brings a lost node back before the upgrade: scenarios

Iteration 13 of [the plan](../design.md#iterations). It is not for approval yet: [how](#what-it-has-to-find-out-first) has to be found out first.

**The outcome:** a node is lost while the file is a minor ahead, and one sync makes the cluster whole and upgrades it. After [iteration 12](12-sync-runs-the-upgrade-scenarios.md) it takes two syncs, with the version set back and forward by hand.

## What is decided

- **The order** ([decision](../decisions.md#what-the-guard-from-the-policy-holds-in-cluster-sync)): sync applies the whole plan with the version the cluster runs, which makes the lost node on it, then upgrades, then writes the file's version to the config ISOs. The plan is still not split.
- **Rejected:** taking the node out of Kubernetes, upgrading, adding it back and upgrading again. Too complicated.
- **Only for a lost node while an API server is a minor behind the file.** Everything else keeps iteration 12's order. After an upgrade that stopped halfway, a machine config applied with the older version would take changed control planes back a minor.
- **No upgrade while etcd has lost its quorum,** as in iteration 12.

**The version the cluster runs** is the oldest API server's among the nodes that answer. After an upgrade that stopped between two API servers that is the older minor, which the policy allows for the lost node.

## What it has to find out first

**How sync gives OpenTofu another Kubernetes version than the file states.** The `topology` module reads the version from the cluster's file. The options:

- **Sync edits the cluster's file** (the maintainer's idea, an option to try): "Sync can simply edit the topology file before calling tofu". It sets `kubernetes_version` to the running version for the first step, and puts it back. It needs no change to a module or a starter file. A spike has to show:
  - how long the file must stay changed: for the plan alone, or until the apply has ended, since OpenTofu may read the file again then;
  - what a sync killed in between leaves. The file then says the old version, so the next sync could find nothing to do, and the bump would be lost without a word;
  - that the file comes back byte for byte, with its comments, also when someone saved it meanwhile;
  - what a diff in git does to a commit, a hook or an editor at that moment;
  - which rendered files and checks read the file while it is changed, in this sync and in another command.
- **A variable:** a change to the modules, and to `tofu/clusters/<cluster>/main.tf` of every project, which is a starter file with [its own rules](../../../../docs/contributing/update-journey.md). OpenTofu ignores a `TF_VAR_` that a root does not declare, so a project without the change would make the node on the file's version with no error.
- **A file of sync's own that the module reads,** such as in the root's `.terraform/`: a change to the modules alone. One left by a killed sync must never reach a later plan.

With any of them, sync checks that the plan holds the version it asked for before it applies it. The spike also has to show:

- **That a node made on the running version and then upgraded leaves a version-only plan,** and that sync can tell such a plan from any other. The last step is a second plan, which nobody said yes to, so sync applies it only when it carries the version and nothing else.
- **That only the plan to be applied is shown.** Sync has to make one with the file's version to judge it, and today a plan is printed while it is made.
- **That the wait for the node can't take it for `Ready`** from what Kubernetes last knew of it.

**Nobody has run this order.** The nearest is [a spike](../findings.md#a-control-plane-lost-in-the-middle-of-a-minor-upgrade) that did the same by hand on VMs, with a lost control plane. A lost worker, a config change beside it and the wait between the steps have not been run.

## Scenarios

The cluster is `small`: three control planes and a worker. The nodes run v1.36.8 and the file says v1.37.4. The levels are set once the how is known.

**1. One sync brings the node back and upgrades**

- **Given** `small-worker-1` is lost, VM and disk
- **When** I run `autark8s cluster sync small`
- **Then** it shows one plan, made with v1.36.8, and above its one question:

  ```text
  would bring back small-worker-1 on Kubernetes v1.36.8, which small runs, with all of this plan's changes
  would then upgrade small from Kubernetes v1.36.8 to v1.37.4, one component and one node at a time, and write v1.37.4 to the nodes' config ISOs
  the upgrade's dry run needs small-worker-1: it runs once the node is back, and if it fails, no version changes
  make these changes to small and then upgrade it to Kubernetes v1.37.4? [y/N]
  ```

- **And** it names what else is not healthy above the question. `talosctl`'s dry run can't run there: it fails while Kubernetes lists a node that does not answer
- **And** on `y`, or with `--apply`, it applies the plan, waits until the node is `Ready`, and for a control plane until its etcd is healthy. Then it runs the dry run, the check and the upgrade, and writes the config ISOs, with no other question
- **And** the next sync says `small matches its topology: nothing changed`

**2. A config change beside the lost node**

- **Given** scenario 1, and a patch that changes every node's machine config
- **Then** the first step also changes those configs, with v1.36.8, and above the question sync says:

  ```text
  the changed machine configs run on Kubernetes v1.36.8 until the upgrade: a setting only v1.37 knows can stop a component
  ```

- **And** where a changed control plane already runs components of v1.37.4, sync refuses as iteration 12 does: the older version would take it back

**3. A control plane lost between two API servers' upgrades**

- **Given** the API server of `small-cp-1` is on v1.37.4, that of `small-cp-2` and every kubelet are on v1.36.8, and `small-cp-3` is lost
- **Then** `small-cp-3` comes back on v1.36.8, `small-cp-1` keeps what it runs, and the upgrade carries on

**4. The node does not come back, or the upgrade stops**

- **Given** scenario 1, and I said yes
- **When** the node is not `Ready` 10 minutes after the apply, or the dry run or the upgrade then fails
- **Then** sync exits 1, and says that the plan's changes are made and the config ISOs still hold v1.36.8
- **And** the next sync finds a bump alone, and carries on as in iteration 12

**5. Etcd has lost its quorum**

- **Given** `small-cp-2` and `small-cp-3` are lost
- **Then** sync brings both back on v1.36.8, neither waits nor upgrades, and names `autark8s cluster upgrade small` for once etcd is recovered

## Open

- **The last step applies a plan nobody saw.** In iteration 12 sync applies only the plan the adopter said yes to. Here the version for the config ISOs needs a second one, which can't be made before the first is applied. Either it is applied when it carries the version and nothing else, as above, or sync ends there and the next sync writes the ISOs.
- **A setting that only the new version knows,** in a config change beside the lost node (scenario 2), can stop a component on every control plane at once, and no `talosctl` check comes before it. Refusing such a change would be safer and costs a second sync.
- **A node whose VM alone is gone.** Iteration 12 starts it on its old disk and names `cluster upgrade`. This order would do it in one sync. It would also keep a disk left empty by an apply that stopped from being installed on the newer version.
