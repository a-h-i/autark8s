# Upgrading Kubernetes

How a running cluster moves to a newer Kubernetes version, and why. The steps are in [the procedure](../docs/procedures/upgrade-kubernetes.md).

## One command upgrades

- **`autark8s cluster upgrade <cluster>`** runs `talosctl upgrade-k8s`, a dry run first. It is the only thing that upgrades: `talos_cluster` ignores changes of `kubernetes_version`, and `talos_machine` ignores the component images' tags.
  - **Why not the provider's upgrade,** which an OpenTofu apply runs: it has no dry run, and two ways to upgrade would leave the unguarded one the easier to reach by accident. Reopen if `ignore_changes` is found to break a control plane's recovery.
- **The file states the version.** The command takes it from `kubernetes_version`, always passes it as `--to`, whose default is a newer minor, and has no flag: a flag would let the file and the cluster disagree.
- **It refuses only what `talosctl` refuses:** a lower patch and the next minor go through. The version is the operator's choice, and the dry run shows it before anything changes.
- **A sync follows.** The upgrade changes the nodes' machine configs, and the sync writes the version into each node's config ISO, which a node installed from its ISO starts on. It restarts nothing.

## The dry run

It is `talosctl`'s own, image pre-pull included: it prints each component's change on each node and shows that every image can be pulled. It is not read-only: it pulls the images onto every node and applies each control plane's machine config again. Without the pre-pull, an image that can't be pulled would be found only when the upgrade starts.

It refuses a node that doesn't answer, within about 20 seconds, and one whose kubelet is not healthy, about a second after the images are there. It passes with an etcd member that is not healthy, and with a node that is not `Ready` while its kubelet is healthy; the upgrade then stops at that node after 6 to 9 minutes, and a later run finishes it once the fault is gone. [The check](#the-check-of-etcd-and-the-nodes) names those two.

When `talosctl` fails, the command passes on what it said and its own last line repeats none of it: only that `talosctl` failed, and that its words are above. `talosctl`'s wording can change with any release, and its last line may be one reason of several. The command reads `talosctl`'s output for the steps alone, which a test on a real cluster guards, and never for the wording of an error.

## The check of etcd and the nodes

The command says in its own words, with the node's name from the cluster's file, that etcd is not healthy on a control plane or that a node is not `Ready`.

- **When:** after the dry run, whether that passed or failed, after an upgrade that failed or was stopped at the limit, and [after one that succeeded](#after-a-successful-upgrade). Not after an interrupt.
- **It reports and never refuses.** Before an upgrade and after a failed one it changes neither the exit code nor what is upgraded: the question follows, and `--apply` goes on. A refusal would refuse what `talosctl` does not.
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

## Sync guards the gap

The gap is the time between a change of `kubernetes_version` and the end of the upgrade. A sync then that changes a machine config would give every node it changes the new images at once, with no order, wait or check, and a node added then would join on a kubelet newer than the API server. Seen live with one sysctl beside a patch bump: all kubelets and control-plane components changed within about 15 seconds, and the API failed for about 9 seconds. A skipped minor would get through the same way (not run), since its refusal is `upgrade-k8s`'s.

- **When the plan creates or updates a `talos_machine`,** sync reads the Kubernetes images that each node's machine config names, with `talosctl`. The gap is open while the API server, controller manager, scheduler or kubelet of a node names another version than the file.
  - It then refuses a plan that changes a machine config beyond the version or adds a node, after the plan and before the question. A plan that carries only the version goes through, and sync says that the upgrade is still to be run.
  - A plan that only changes a config shows it: `machine_configuration_hash` is not known yet. A change of the version alone keeps the hash ([the provider's source](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_machine_resource.go#L382-L407)).
  - A plan that creates `talos_cluster.this` and replaces none is a new cluster: no node is read.
- **The nodes are read,** because the plan can't show the gap: once a sync has carried the version, the state holds the new one while the nodes run the old one. Nor does `talos_machine` read the node here: the client certificate is write-only, and its Read then [returns at once](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_machine_resource.go#L501).
  - The machine config is what a sync would overwrite, and it shows a half-done upgrade.
  - **Not `kubectl get nodes`,** which shows kubelets only and needs the Kubernetes API.
- **Only when the plan touches a machine config or a node,** so a plain sync is as fast as before and doesn't depend on the nodes answering. A forgotten upgrade is caught at the next machine config change.
  - A plan that changes only a node's VM, such as a lost node made again, reads nothing. Such a node joins on the file's version. Reopen with minor upgrades.
- **Each node has 20 seconds,** all at once, asked once. An answer that can't be understood counts as none, and its content is never repeated, since a machine config holds the cluster's secrets.
  - While any node answers, the nodes that answered decide, and the others are named and not checked. A dead worker doesn't hold up a change of the rest. One that comes back before the apply can still get the change. Reopen with minor upgrades.
  - With no node answering, sync never refuses: it says before its question that it could not read the version, and goes on. The cluster is down and there is nothing to protect, or its nodes can't be reached and OpenTofu can't apply a machine config to them either. And the [recovery of every control plane on another host](../docs/runbooks/recover-every-control-plane-with-a-snapshot.md#2-where-it-comes-back) changes machine configs while nothing answers. A worker that answers counts, since it is reached through a control plane. The cost: a cluster that is up, whose nodes all miss the 20 seconds, is not checked, and OpenTofu retries each machine config for 10 minutes.
    - The line comes before the question because it stands in for a refusal, and so it shows when the apply fails too.
    - **Not a refusal** of a plan that changes a machine config or adds a node: it would leave that recovery no way through, since its apply does not fail by itself.
    - **Not going on only when the plan makes every control plane's VM:** it reads more of the plan for a case this covers.
- **One text each** for the refusal and the line, true whichever side is newer: it names the versions the nodes run and the file's, and both ways out.
- **No override flag:** setting `kubernetes_version` back lets a change through, and `cluster tofu <cluster> -- apply` is there for the rest, as for DNS. `cluster tofu` has no guard.

## Not offered

- **A repair of a kubelet that doesn't come back.** The only fault seen was an image that doesn't exist, set through a flag the command doesn't pass, and the pre-pull fails on such an image first. The procedure says how to look at the kubelet. Reopen when a kubelet fails to come back for another reason.
