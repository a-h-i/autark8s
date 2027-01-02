# Upgrading Kubernetes

How a running cluster moves to a newer Kubernetes version, and why. The steps are in [the procedure](../docs/procedures/upgrade-kubernetes.md).

## Two commands upgrade

- **`autark8s cluster upgrade <cluster>`** runs `talosctl upgrade-k8s`, a dry run first. `talosctl` takes its kubeconfig from whichever control plane answers at the API's name, so no particular one has to be up for it to start.
- **`autark8s cluster sync <cluster>`** runs the same upgrade, [the same code](cluster-plans.md), where only the upgrade keeps the cluster from its file ([what sync does](#what-sync-does-with-a-version)). The file is declarative: a sync makes the cluster what the file says. `--apply` upgrades unattended.
- **Nothing else upgrades:** `talos_cluster` ignores changes of `kubernetes_version`, and `talos_machine` ignores the component images' tags.
  - **Why not the provider's upgrade,** which an OpenTofu apply runs: it has no dry run, and it would be a way to upgrade with none of the checks. Reopen if `ignore_changes` is found to break a control plane's recovery.
- **The file states the version.** Both take it from `kubernetes_version` and pass it as `--to`, whose default is a newer minor. There is no flag: it would let the file and the cluster disagree.
- **`talosctl` checks the target version.** A lower patch and the next minor go through `cluster upgrade`. The version is the operator's choice, and the dry run shows it before anything changes. Sync never runs an upgrade to an older version.
- **A sync follows `cluster upgrade`.** The upgrade changes the nodes' machine configs, and the sync writes the version into each node's config ISO, which a node installed from its ISO starts on. It restarts nothing.

## The policy it follows

Kubernetes's own rules for versions are [upstream's version skew policy](https://kubernetes.io/releases/version-skew-policy/). The platform follows it and adds no rule by case: adding, making again or destroying a node has none of its own.

- **The skew,** which the policy states in minors only:
  - the API servers of a cluster are within one minor of each other;
  - a kubelet is never newer than an API server, and at most three minors older;
  - the controller manager and the scheduler are never newer than the API server, and at most one minor older;
  - no minor is skipped.
- **The order:** the API server, then the controller manager and the scheduler, then the kubelet of every node, control planes included, then kube-proxy. `talosctl upgrade-k8s` goes in that order, one node at a time within each step, so the command does too.
- **Within a minor the policy has no rule:** a patch upgrade can break none of it.
- **Beyond the policy, and ours:** the cluster's Talos has to support the version, which `talosctl` checks first, and so do the CNI and the platform's other components, which nothing checks.
- **Where it is not followed:** the policy says to drain a node before a minor upgrade of its kubelet. `talosctl upgrade-k8s` neither cordons nor drains, so the command doesn't either.
- **What holds it:** the upgrade holds the order and the skipped minor, through `talosctl`. `cluster sync` holds the skew [for the nodes its plan gives the file's version](#what-sync-does-with-a-version).

What the two commands do with a version, start to end:

```mermaid
flowchart TD
  bump["kubernetes_version changes in the cluster's file"] --> up["autark8s cluster upgrade"]
  up --> majority{"Healthy majority of etcd voters verified?"}
  majority -- no --> refuse
  majority -- yes --> folder{"Admin age key and writable folder?"}
  folder -- no --> refuse
  folder -- yes --> list["Show the snapshot and upgrade"]
  list --> dry["Dry run of talosctl upgrade-k8s: Talos supports it, no minor skipped, nothing removed, images pulled"]
  dry -- fails --> stop1["Nothing changed. Check of etcd and the nodes, exit 1"]
  dry -- passes --> check["Check of etcd and the nodes: reports, never refuses"]
  check --> ask{"Go on? A question, or --apply"}
  ask -- no --> stop2["Nothing changed, exit 0"]
  ask -- yes --> snapshot["Save an encrypted etcd snapshot"]
  snapshot -- fails --> retry["Exit 1. Repeat the same command. Sync still makes DNS and files and holds VMs"]
  snapshot -- saved --> api["API server, on each control plane in turn"]
  api --> cm["Controller manager, then scheduler"]
  cm --> kubelet["Kubelet, on each node in turn"]
  kubelet --> read["Read once more: every node Ready on the file's version?"]
  api -- "a step fails or passes 10 minutes" --> stop3["What is done per node, the check, exit 1. Upgrade: run it again. Sync: DNS and files made, VMs held; run cluster upgrade, then cluster sync"]
  cm -- "fails" --> stop3
  kubelet -- "fails" --> stop3
  read -- "a kubelet on another version" --> stop4["Exit 1. Upgrade: run it again. Sync: DNS and files made, VMs held; run cluster upgrade, then cluster sync"]
  read -- yes --> sync["autark8s cluster sync: writes the version to each node's config ISO, restarts nothing"]
  bump --> sync2["autark8s cluster sync: OpenTofu's plan, read"]
  sync2 --> read2["Reads the version each node's machine config names, unless the plan creates the cluster"]
  read2 -- "no node answers" --> unchecked["Says it could not check, and applies the plan"]
  read2 --> due{"Does only the upgrade keep the cluster from the file's version?"}
  due -- no --> back{"A node newer than the file, and no node made or changed?"}
  back -- yes --> refuse
  back -- no --> policy{"Does the policy allow the plan?"}
  policy -- yes --> plain["Applies it, names the nodes it moves and those it leaves"]
  policy -- no --> refuse["Refuses the whole plan, exit 1"]
  due -- yes --> can{"No node lost, and etcd quorum verified?"}
  can -- no --> policy
  can -- yes --> folder
  read -- "yes, from a sync" --> apply["Applies the plan it showed"]
```

## The dry run

It is `talosctl`'s own, image pre-pull included. `cluster upgrade` shows it, and `cluster sync` only with `--verbose` or when it fails ([the list](cluster-plans.md#the-list)). It prints each component's change on each node and shows that every image can be pulled. It is not read-only: it pulls the images onto every node and applies each control plane's machine config again. Without the pre-pull, an image that can't be pulled would be found only when the upgrade starts.

It fails on a feature gate, flag, admission plugin or API version that the new minor removes. A second run can miss one: `talosctl` reads the version it starts from off the control planes, never the kubelets ([`detect.go`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/detect.go)), so once the control planes are on the new minor it checks nothing, though kubelets are still on the old one. A setting added after the first dry run is then found only when a kubelet does not come back.

It refuses a node that doesn't answer, within about 20 seconds, and one whose kubelet is not healthy, about a second after the images are there. It passes with an etcd member that is not healthy, and with a node that is not `Ready` while its kubelet is healthy; the upgrade then stops at that node after 6 to 9 minutes, and a later run finishes it once the fault is gone. [The check](#the-check-of-etcd-and-the-nodes) names those two.

The command passes on all `talosctl` output a whole line at a time, with terminal controls replaced by `?` (keeping tabs and line breaks), while what a node reports of itself (its name, addresses and kubelet version) loses tabs and line breaks too. When `talosctl` fails, the command's own last line repeats none of it: only that `talosctl` failed, and that its words are above. `talosctl`'s wording can change with any release, and its last line may be one reason of several. The command reads `talosctl`'s output for the steps alone, which a test on a real cluster guards, and never for the wording of an error.

## The check of etcd and the nodes

The command says in its own words, with the node's name from the cluster's file, that etcd is not healthy on a control plane or that a node is not `Ready`.

- **When:** in either command, after the dry run, whether that passed or failed, after an upgrade that failed or was stopped at the limit, and [after one that succeeded](#after-a-successful-upgrade). Not after an interrupt.
- **After a run that failed or was stopped at the limit,** a node that is not `Ready` also gets a link to the runbook for a host that is gone for good, on the website's line of the CLI's release, or `latest` from a build that is not a release. It is one line for all of them, and a node the cluster's file does not have does not count.
- **This check only warns.** Both commands have already checked quorum before the dry run. One unhealthy member beside a majority still gets a warning.
- **One check returns what it read, and one place words it.** Every point runs the same check, so a question such as "is a kubelet behind?" is asked of what was read, and the wording can't drift between the points. There is no interface for the wording while text is its only format.
- **It reads structured output, never text made for people,** and no message of it holds a line of `talosctl`'s or `kubectl`'s. A read that fails is a `could not read` line with a reason of the command's own, and counts as no finding.
- **etcd** is the `Service` resources of each control plane (`talosctl get services`). A service that does not run has none, so the list is read whole: asking for `etcd` by name would turn its absence into an error to interpret. Talos asks etcd every 20 seconds and gives it 15 to answer, so a fault younger than about half a minute is missed, and without quorum every member fails.
- **The nodes** are those `kubectl get nodes` lists, matched to the file by `InternalIP` as Talos's upgrade matches them. A node of the file that Kubernetes doesn't list is not a finding. An empty list is no healthy cluster, and the exit status is read before the list: `kubectl` prints an empty one when it fails.
- **20 seconds for each read,** all at once, asked once: each control plane's services, and the kubeconfig with the list of nodes.
- **The frozen member's own node may be named too:** it can stop being `Ready`.
- **Not checked:** a cordoned node, a full disk, memory pressure and pods that are not ready.
- **Rejected:** no check, with a line in the procedure, which leaves the operator to find the fault after a half-done upgrade. Joining the reasons `talosctl` indents under its message into the last line, which reads another tool's layout as structure.

## After a successful upgrade

The command reads once more, with the version each node's kubelet reports, and says whether every node is `Ready` on the file's version. It does not wait and asks nothing twice.

- **What it adds is small on purpose.** `talosctl` already waits on each node for its kubelet's version and its `Ready` before it goes on. The read finds a node that broke later in the run, and states the outcome in the command's own words.
- **A kubelet on another version is exit 1,** and the command does not say `upgraded`: the outcome did not happen, and a script that chains the upgrade and `cluster sync` must stop.
- **Anything else is exit 0:** a node that is not `Ready`, an etcd member that is not healthy, a read that failed. The upgrade happened, and the cluster's health is reported and not judged, as before it.
  - **Rejected:** always exit 0. It reports an outcome that did not happen as a success.
- **The line that confirms is about the nodes alone,** so an etcd line can stand above it. It is left out when a node is not `Ready`, reports another version or none, or the nodes could not be read.
- **The number it gives is the nodes Kubernetes lists.** A node of the file that is not listed is no finding.
- **Versions are compared without the `v`.** The file's schema asks for it, and the command takes either.
- **Running again** is what the last line of a failed run says. `talosctl` visits every node again: a kubelet whose machine config names another version is patched and restarted. One whose config already names the file's version and that still reports another is not restarted; `talosctl` waits 3 minutes and fails, naming the node's version ([`kubelet.go`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go)).
- **Ctrl-C during this read** drops its lines: the upgrade is done, so the command still says so and exits 0.

## The limit

- **Each step has 10 minutes:** the start, each image pull, each component on each node, and the manifests. The clock starts again at each line `talosctl` prints for a new one, so the size of the cluster doesn't matter and a stop names the node and what it waited for.
  - `talosctl` waits without a limit for a kubelet that doesn't come back ([`kubelet.go`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go#L121-L157)). Its own pod wait ends after 5 minutes and gives the reason, so the limit is longer.
  - **Not one deadline for the whole run,** which waits hours for a dead kubelet on a large cluster.
  - **Not a stop after 10 minutes without output,** which depends on how often `talosctl` prints and doesn't say which node is done.
- **It reads `talosctl`'s output,** so a dry run that shows no step the command knows stops it before it asks: without the steps, the limit would cut a healthy upgrade. An adopter who pinned a `talosctl` with other lines can't use the command. The tests replay the recorded output of the pinned one, [`talosctl-upgrade-k8s.yaml`](../cli/internal/upgrade/testdata/talosctl-upgrade-k8s.yaml).
- **A stop kills `talosctl`,** with `SIGTERM` and after 5 seconds `SIGKILL`: one that lived on would go on to the next node. A node in the middle of a step may still finish it. Running the command again carries on: `talosctl` skips what is done.
- **kube-proxy** is patched though the clusters run none, and `talosctl` never says it is done.

## What sync does with a version

A sync judges its whole plan before it lists it and asks. It never splits it.

| The plan, by what the nodes that answer run                                                                                   | Sync                                                                                    |
| ----------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| gives no node a version, and the file is ahead of a running node, within a minor or across one                                | upgrades first, then applies the plan                                                   |
| changes a machine config or makes a node (added or made again), while a running node is on an older minor (and none is newer) | upgrades first, then applies the plan                                                   |
| makes a node or changes a machine config, and the policy allows it                                                            | applies the plan                                                                        |
| either of the first two, with a node lost or no verified etcd quorum                                                          | refuses a plan the policy does not allow; applies any other as it is                    |
| makes and changes no node, while a running node is newer than the file                                                        | refuses                                                                                 |
| the file is behind a node, or two minors or more ahead                                                                        | never upgrades; refuses a plan the policy does not allow, and any plan two minors ahead |
| creates the cluster                                                                                                           | reads no node                                                                           |

- **It reads the nodes on every run of a cluster that exists,** a dry run and one with an empty plan included: an earlier sync may have carried the bump into the config ISOs, so that the plan is empty and the nodes are behind. It costs one call per node, at once, and up to 20 seconds for a node that does not answer. When an upgrade is due and no node is lost, it asks every existing control plane, even a sole one, for etcd's health, status and membership in parallel. This takes up to 20 seconds more.
- **It keeps no state of an upgrade.** Each run compares what the nodes run with the file, and `talosctl` skips what is done. After a stop, or a kubelet left behind, sync says to run `cluster upgrade`, then `cluster sync`. The next sync would carry many a stop on by itself, but `talosctl` writes a node's config before it waits for the kubelet, so a stop at the last kubelet or at the manifests, or a kubelet left behind, can leave every config on the file's version, with nothing due. `cluster upgrade` visits every node and the manifests whatever the configs name.
- **The upgrade goes before everything else sync changes:** DNS, the rendered files and the VMs. Its question is sync's one question. Where it fails, the DNS and the files are made all the same, and [the VMs are held](cluster-plans.md#the-plan-of-cluster-sync).
  - With a change to apply: `would upgrade <cluster> from Kubernetes <from> to <version> first, one component and one node at a time, and then make this plan's changes`, then `upgrade <cluster> to Kubernetes <version> and then make these changes?`.
  - With nothing else to apply: the same line without `first` and without its last part, then `upgrade <cluster> to Kubernetes <version>?`.
- **Only the plan the operator saw is applied.** Sync makes no other one after the upgrade. If OpenTofu can't apply it then, sync says to sync again, which plans anew.
- **A kubelet on another version after the upgrade holds the VMs,** as a failed upgrade does. A node that is not `Ready`, an etcd that is not healthy and a read that failed are named, and hold nothing.
- **An interrupt stops the sync:** nothing of its plan starts after it.
- **A lost node** is an existing node whose VM the plan starts (`running` goes from false to true), or whose missing VM or system disk it creates. A new `talos_machine` marks an added node. A restart of a running VM alone counts as no loss.
  - The upgrade's dry run needs to reach every node Kubernetes lists. Sync leaves the snapshot and upgrade out so the plan can bring back the lost node first. Run sync again once the nodes are ready.
  - With its disk kept, the node starts on what the disk holds. If the plan also changes its machine config beyond the version, the node gets the file's version for every component.
- **Both commands need a healthy majority of etcd voters before the dry run.** `talosctl etcd members` lists the voters, including those whose machines have gone. The readable lists must agree. `talosctl etcd status` identifies the local member. A healthy service counts only when the status names a leader. The check counts each voting ID once and excludes learners. If even the voters of unknown health could not give a majority, the check reports lost quorum. If their health would decide it, the check says it could not verify quorum.
- **Without a voter list, both commands still check for loss.** [Talos 1.15.0 asks for a leader](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/internal/server/v1alpha1/v1alpha1_server.go#L2073-L2075) and [etcd needs quorum to answer](https://github.com/etcd-io/etcd/blob/v3.7.5/server/etcdserver/server.go#L1675-L1679). A [learner refuses the list](https://github.com/etcd-io/etcd/blob/v3.7.5/server/etcdserver/api/v3rpc/util.go#L143-L152). The check reports lost quorum only when no control plane names a leader and either at least one status answers or every control plane shows its etcd is down. Otherwise quorum is unverified. In both cases sync names what it found and leaves out both the snapshot and the upgrade. `cluster upgrade` stops with the same reason.
- **A dry run that fails can have its fix in the plan.** A setting the new minor removed, taken out of a patch, changes a machine config, so sync upgrades first, the nodes still run the setting, and the dry run fails again. Where the plan changes a machine config beyond the version and the nodes that answer run one version, sync says to set `kubernetes_version` back to it, sync, then set it forward and sync again. It says "if one of them fixes what talosctl said": the line rests on the plan and the versions, never on `talosctl`'s words, so it shows for a dry run that failed for any reason. It is left out on a Ctrl-C. `cluster upgrade` has no plan that waits, so it has no such line.
- **A node taken out of the file that Kubernetes still lists** makes the dry run fail. Sync then names it and says to delete the node object, which it never does itself.
- **A node is made** when the plan makes its system disk or a new `talos_machine`. A VM that is only defined again starts on the disk it has, so it is not made ([one exception](#what-it-does-not-hold)).
- **A node is on the file's minor** when every component its machine config names is: the API server, controller manager, scheduler and kubelet, or a worker's kubelet.
- **The same skew rules cover every node that gets the file's version without reporting its own.** These are the nodes the plan makes and those that did not answer and whose machine config changes beyond the version.
  - **Sync checks each new kubelet version against the API servers.** It refuses a kubelet on a newer minor than any API server (`refuseNewerKubelet`) or more than three minors older (`refuseOlderKubelet`). Once all API servers are on the file's minor, a worker can join even while other kubelets are still behind.
  - **Control planes among them are also held against the running kubelets and API servers.** A control plane is refused while a running kubelet is on a newer minor than the file (`refuseOlderServer`), or while another API server is more than one minor newer (`refuseAPIServerSkew`).
- **Within a minor the policy refuses nothing,** as it has no rule there. Where a control plane is among the nodes a config change moves, the line says that they move together: the API may not answer for a few seconds. Seen live with one sysctl beside a patch bump: all kubelets and control-plane components changed within about 15 seconds, and the API failed for about 9 seconds.
- **A plan that makes and changes no node is refused while a node is newer than the file,** a patch included, in a dry run too. Applied, it would leave the nodes as they are and write the older version into the config ISOs, and the next sync would find nothing to change. **Rejected:** refusing every plan while a node is newer, which would stand in the way of a recovery; a line with no refusal, which `--apply` goes past; and refusing only while every answering node is newer, which reopens the silent case on a cluster with two versions, to serve a change that can wait.
- **Nodes a plan leaves behind the file are named.** Where a lost node holds up the upgrade, sync names the node to bring back and asks for another sync. Otherwise it points to `cluster upgrade` where that can reach the file's version.
- **The way on a refusal names** is never a run of the upgrade that `talosctl` refuses:
  - where a node is a minor ahead of the file, it says to set `kubernetes_version` to the newest the nodes run, since no upgrade goes back a minor. A plan that makes and changes no node, a patch behind, is told the same, and with no node lost that `cluster upgrade` goes back to the file's version;
  - where the file is two minors or more ahead of the oldest API server, controller manager or scheduler, it says to set a version of the next minor and sync. That sync can bring a lost node back before the next sync upgrades it;
  - where no upgrade can run, for a lost node or for want of quorum, it names two syncs: a made node goes on the oldest API server's version first, and a config change waits for the node.
- **Rejected:** rules by case, such as refusing every added node while the versions differ. They are stricter than the policy within a minor, blind to it across one, and stand in the way of a recovery.
- **Rejected:** splitting a plan into parts before and after an upgrade, which is too complex for what it gives.

### How it reads the nodes

- **Each node's machine config,** with `talosctl get machineconfig`, every node at once, asked once, 20 seconds each. It answers with the Kubernetes API down. A node the plan makes is not asked.
- **A node that does not answer is named.** Its running version is unknown. If its machine config changes, sync checks the version it will receive against the nodes that answered.
- **With no node answering, sync never refuses and never upgrades.** It says that it could not check the plan. A refusal would leave no way to make the control planes of a cluster that is down again. [Recovering them](../docs/runbooks/control-plane-failure/recover-every-control-plane-with-a-snapshot.md) runs through `cluster sync`.
- **No message holds what `talosctl` said,** and a machine config holds the cluster's secrets.

### What it does not hold

- **A running node whose `host` changes counts as lost:** the plan deletes its VM on one host and creates it on another. Sync starts no upgrade beside it.
- **A node made again is missed** when an earlier apply stopped between making its system disk and its VM. The next plan makes only the VM, so the node counts as lost with its disk kept, though the disk is empty and it installs on the file's version.

## Not offered

- **A repair of a kubelet that doesn't come back.** The only fault seen was an image that doesn't exist, set through a flag the command doesn't pass, and the pre-pull fails on such an image first. The procedure says how to look at the kubelet. Reopen when a kubelet fails to come back for another reason.
