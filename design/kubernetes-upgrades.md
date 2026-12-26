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

## The limit

- **Each step has 10 minutes:** the start, each image pull, each component on each node, and the manifests. The clock starts again at each line `talosctl` prints for a new one, so the size of the cluster doesn't matter and a stop names the node and what it waited for.
  - `talosctl` waits without a limit for a kubelet that doesn't come back ([`kubelet.go`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go#L121-L157)). Its own pod wait ends after 5 minutes and gives the reason, so the limit is longer.
  - **Not one deadline for the whole run,** which waits hours for a dead kubelet on a large cluster.
  - **Not a stop after 10 minutes without output,** which depends on how often `talosctl` prints and doesn't say which node is done.
- **It reads `talosctl`'s output,** so a dry run that shows no step the command knows stops it before it asks: without the steps, the limit would cut a healthy upgrade. An adopter who pinned a `talosctl` with other lines can't use the command. The tests replay the recorded output of the pinned one, [`talosctl-upgrade-k8s.yaml`](../cli/internal/upgrade/testdata/talosctl-upgrade-k8s.yaml).
- **A stop kills `talosctl`,** with `SIGTERM` and after 5 seconds `SIGKILL`: one that lived on would go on to the next node. A node in the middle of a step may still finish it. Running the command again carries on: `talosctl` skips what is done.
- **kube-proxy** is patched though the clusters run none, and `talosctl` never says it is done.

## Not offered

- **A repair of a kubelet that doesn't come back.** The only fault seen was an image that doesn't exist, set through a flag the command doesn't pass, and the pre-pull fails on such an image first. The procedure says how to look at the kubelet. Reopen when a kubelet fails to come back for another reason.
