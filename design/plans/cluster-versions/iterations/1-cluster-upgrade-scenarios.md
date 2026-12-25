Status: draft

# `autark8s cluster upgrade`: scenarios

Iteration 1 of [the plan](../design.md#iterations): the dry run, then the upgrade.

## What the adopter types

`autark8s cluster upgrade <cluster>`, with the same rules as `cluster sync`:

- **In a terminal** it shows the dry run, asks, and upgrades on a yes.
- **Elsewhere** it shows the dry run and ends. With `--apply` it shows the dry run and upgrades without asking.
- **The version is `kubernetes_version` in the cluster's file.** No flag takes one.

## Scenarios

### The upgrade

**The dry run shows the upgrade and leaves the versions alone**

- **Given** a cluster on v1.37.3 whose file says v1.37.4
- **When** I run `autark8s cluster upgrade <cluster>` and answer no, or run it outside a terminal
- **Then** I see each component's change on each node, such as `update kubelet: 1.37.3 -> 1.37.4`, and that the cluster's version is unchanged. Outside a terminal it also names `--apply`. Every node still runs v1.37.3
- **Level:** live for what is shown and what stays; a Go test for the question, the no and the missing terminal

**The upgrade brings every node to the file's version**

- **Given** the same cluster
- **When** I answer yes, or pass `--apply`
- **Then** I see the dry run, then the upgrade's progress as it happens. The command succeeds, and tells me to run `autark8s cluster sync <cluster>` next. The API server, controller manager, scheduler and kubelet of every node run v1.37.4
- **Level:** live for the versions; a Go test for the order of the two runs, the file's version reaching both, and the last line

**A cluster already on the file's version**

- **Given** a cluster on v1.37.4 whose file says v1.37.4
- **When** I run the upgrade with `--apply`
- **Then** the dry run lists no version change, the command succeeds, and no Kubernetes component restarts on any node
- **Level:** live. It still asks in a terminal: knowing that nothing is left means reading every node's version, which comes with iteration 2

### What it refuses

**A version Kubernetes can't be upgraded to**

- **Given** a cluster on v1.37.3 whose file skips a minor (v1.39.0) or names a lower one (v1.36.0)
- **When** I run the upgrade, with or without `--apply`
- **Then** it fails with the reason, `unsupported upgrade path 1.37->1.39`, asks nothing and changes nothing
- **Level:** a Go test in which the dry run fails: the reason is shown and no upgrade starts. The refusal itself is `talosctl`'s, seen live for the skipped minor and read in its source for the lower one

**A cluster the project doesn't have**

- **Given** a project without a cluster of that name
- **When** I run the upgrade for it
- **Then** it fails, says the project has no such cluster and names the file it looked for. No cluster is contacted
- **Level:** a Go test

### When it stops halfway

**An upgrade that doesn't end is stopped**

- **Given** a node whose kubelet never comes back during the upgrade
- **When** the deadline passes: 10 minutes, and 5 more for each node in the cluster's file
- **Then** the command stops and fails. It says how long it waited, that some nodes may already run the new version, and that running it again carries on. The last progress line names the node and what it waited for
- **And** the deadline was named when the upgrade started. The dry run has the same one
- **Level:** a Go test, with a `talosctl` that never ends and a short deadline

**An interrupted upgrade carries on when run again**

- **Given** an upgrade I interrupt once the first control plane's API server is on the new version
- **When** I run the same command again
- **Then** it finishes, and every node runs the file's version
- **And** the interrupted run failed, with the same words on what may have changed and on running it again
- **Level:** live for the second run; a Go test for the words, also when `talosctl` fails by itself

### OpenTofu

**Sync no longer upgrades Kubernetes**

- **Given** a cluster on v1.37.3 whose file now says v1.37.4, and no other change
- **When** I run `autark8s cluster sync <cluster> --apply`
- **Then** it succeeds, every node still runs v1.37.3 and no Kubernetes component restarts
- **Level:** live

**A sync after the upgrade settles the cluster**

- **Given** a cluster just upgraded, in the page's order: bump, upgrade, sync
- **When** I run `autark8s cluster sync <cluster> --apply`
- **Then** its plan updates each node's `talos_machine` and replaces each config ISO, and nothing else. No Kubernetes component restarts, and the next sync changes nothing
- **Level:** live

## What the pages say

Read in review, against the live run.

**The procedure page,** `docs/procedures/upgrade-kubernetes.md`, listed where [Upgrading Talos](../../../../docs/procedures/upgrade-talos.md) is, which links to it:

- **The order:** change `kubernetes_version`, upgrade, sync, then check with `kubectl get nodes`.
- **The warning:** run the upgrade right after the bump. A sync in between that carries another machine config change gives every node the new images at once, and a node added then runs a kubelet newer than the API server.
- **The dry run is not free of effects:** it pulls the new images onto every node and applies each control plane's machine config again.
- **What was run:** patch upgrades within 1.37. Stay on 1.37 for now.
- **With one control plane** the API doesn't answer while its API server restarts.
- **When it stops:** run it again. When the dry run then says `kubelet is not healthy` for a node, how to look at that kubelet, and to ask for help.

**The release note** says that `autark8s cluster upgrade` exists and links to the page, that `cluster sync` no longer upgrades Kubernetes when `kubernetes_version` changes, and that a cluster on v1.37.3 can now move to v1.37.4.

## The live proof

On `barn`, on the installed dev platform:

1. **A new stage, `tests/e2e/run upgrade`,** starts from what `tests/e2e/run cluster-3-cp` builds, three control planes and a worker, here at v1.37.3. That stage comes in a pull request of its own, ahead of this one. `upgrade` bumps the file to v1.37.4, then judges in turn: sync doesn't upgrade; the dry run; the upgrade, interrupted once and run again; a run with nothing left to do; a last sync that changes nothing. It is in this iteration's pull request, as [live proofs](../../../../docs/contributing/live-proofs.md#2-which-run-proves-what) asks when no run proves a change. No stage changes a version today, and later iterations add to this one. It needs about 34 GiB of memory, as `lost3` does.
2. **One run by hand on one control plane and a worker,** from the page: `tests/e2e/run cluster --keep`, the file set to v1.37.3 and upgraded to it, then bumped to v1.37.4, upgraded and synced in the page's order. The spikes ran three control planes only, and one is what a first cluster has. It also shows a lower patch.

## How they are shown

Each outcome fits in a line, so no separate acceptance test is written. The builder's tests and the live run state it, and review reads them against the scenarios.

## Open questions

1. **How long is the deadline?**
   - **Pick:** 10 minutes and 5 per node: 30 minutes for three control planes and a worker, which took 7 min 20 s with the images cached. It is easy to explain, and slow image pulls or restarts don't trip it.
   - **Alternative:** stop after 10 minutes without a line of progress. It finds a dead kubelet as fast on a large cluster, where the pick waits over two hours for 25 nodes. It depends on how often `talosctl` prints, which nobody promises.
2. **Does the page have the repair of a dead kubelet, as [the design](../design.md#iterations) says?**
   - **Pick:** no, only how to look at the kubelet. The spike broke it with an image that doesn't exist, through a `talosctl` flag this command doesn't pass, and the image pre-pull fails on such an image before any node changes. The repair cures only that fault, and its commands were not recorded.
   - **Alternative:** break a kubelet the same way in the run by hand, and write the repair from that. It costs a longer proof and page.
3. **Does the command refuse more than `talosctl` does?**
   - **Pick:** no. A lower patch goes through, which is the way back from a bad one, and so does the next minor, 1.38 included. The dry run shows both before anything changes, and the page says to stay on 1.37.
   - **Alternative:** refuse any other minor until iteration 7 proves one. It needs the running version, which this iteration otherwise doesn't read.

## Against the design

The design says that a control plane whose kubelet is dead fails the next run after 5 minutes without naming the kubelet. That was `talosctl`'s upgrade alone. This command's dry run comes first, waits for no pod, and should fail at once with that node and `kubelet is not healthy` ([`kubelet.go#L90`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go#L90), source read, not run). Iteration 3 then has less left to do.

## Not covered

- **etcd's and the nodes' health, a snapshot, the check after, and a sync that refuses:** iterations 2 to 6.
- **Minor upgrades:** iteration 7.
- **A real kubelet that doesn't come back, up to the deadline:** the spike saw the wait, and the test has the deadline.
- **A large cluster, and a control plane recovered or replaced between the bump and the upgrade:** not run.
