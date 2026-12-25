# Findings

## The live spikes

Run on the dev platform: three control planes and one worker on Talos v1.15.0, built at Kubernetes v1.37.2, with `talosctl` 1.15.0 and `ignore_changes` on `talos_cluster`. A sync with the file at v1.37.3 took the cluster there, and the upgrade to v1.37.4 started from that. Raw output is in `work/reports/` of the main checkout; the numbers in brackets are its files.

## `talosctl upgrade-k8s` (1.15.0)

- **It takes one control-plane node:** `-n <node>`, or a talosconfig that names one. Two nodes are refused (`requires exactly one node`), a worker too (`kubeconfig is only available on control plane nodes`). `--endpoint` was not needed. `--to` took `1.37.4` and `v1.37.4` [20].
- **Always pass `--to`:** its default is 1.38.0 ([`upgrade-k8s.go#L66`](https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/talos/upgrade-k8s.go#L66)).
- **The dry run is not read-only** [15-19]:
  - It pulled every target image on every node, in 59.5 s. With `--pre-pull-images=false` it took 0.5 s and printed no pre-pull lines.
  - It applied the machine config to each control plane again (its version went from 2 to 3, and again on every later dry run), without a reboot. The upgrade's configs carry the documentation comments, the worker's did not.
- **What it prints:** the detected version, the nodes, each node's compatibility with Talos, the pre-pulls, then for each component and node `update <component>: 1.37.3 -> 1.37.4` and `skipped in dry-run`, then each manifest and whether it changes [17].
- **A whole upgrade of 3 control planes and 1 worker, images cached, took 7 min 20 s** [34]. It was timed going back from 1.37.4 to 1.37.3, which it accepts within a minor. It prints, per node, `starting update`, `machine configuration patched`, `waiting for ...` and `successfully updated`, then the manifests and `done`.
- **Order:** as the source read had it, on 1.15.0 too. It patches the kube-proxy image although the cluster has no kube-proxy (Cilium replaces it).
- **After it:** every control plane's machine config names the target for the API server, controller manager, scheduler, kube-proxy and kubelet, the worker's for the kubelet. The kubelet image is in a separate `KubeletConfig` document [29].
- **The API stayed up,** apart from single failed requests: a sample every 2 s saw 2 of 248 fail [33].
- **An interrupt (SIGINT) stops the client, not the node** [22-26]:
  - `Signal received, aborting`, then `failed updating service ... context canceled`, exit 1.
  - The node whose config was already patched finishes by itself: its API server changed about a minute later. The other nodes stay as they were.
  - A second run starts from the lowest version it finds, skips what is done and finishes. Two interrupts, then a run of 25 s, reached v1.37.4 everywhere [28].
- **The detected version ignores kubelets** ([`detect.go#L28`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/detect.go#L28)): with the control planes done and two kubelets still on 1.37.3, it said `lowest Kubernetes version 1.37.4`, and upgraded them all the same [28].
- **The kubelet restart wait has no limit** ([`kubelet.go#L121-L157`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go#L121-L157)): given a kubelet image that does not exist, it waited until stopped after 9 minutes [40]. The pod waits (5 minutes, [`talos_managed.go#L631`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/talos_managed.go#L631)) and the node wait (3 minutes) do end.
- **A node left with a dead kubelet blocks the next run** at that node's API server, which fails after 5 minutes with `context deadline exceeded`, not with a message about the kubelet [41-42]. Patching the right image into the `KubeletConfig` document brought the node back, and the run after that took 34 s [43].
- **A skipped minor** is refused before anything else runs: `unsupported upgrade path 1.37->1.39 (from "1.37.3" to "1.39.0")`, exit 1 [20].
- **Against v1.14.0,** the upgrade code differs in which resource the static pod wait watches, and in the state client it uses (`git diff v1.14.0 v1.15.0 -- pkg/cluster/kubernetes`).

## `ignore_changes` on `talos_cluster`

- **A new cluster bootstraps with it:** every judgement of `tests/e2e/run cluster`, on three control planes, passed [build.log].
- **A sync after a bump does not plan "no change"** [03, 30]. Bumped before or after the upgrade, it plans an update of every `talos_machine` and a replacement of every config ISO (`4 to add, 4 to change, 4 to destroy`). Applying it changed no machine config, pod or kubelet on a running node, and rewrote the ISOs with the new version. The sync after that says `No changes` [05-07, 31].
- **The state keeps the version the cluster was bootstrapped with** (`kubernetes_version = "v1.37.2"` after all of the above) [08]. Nothing uses it: `Create` does not read the version, and `Update` upgrades only when plan and state differ, which `ignore_changes` prevents ([`talos_cluster_resource.go#L243-L377`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go#L243-L377)).
- **A node is made from the file,** not from the state: a worker added while the file said 1.37.4 and the control planes ran 1.37.3 joined as v1.37.4, a kubelet newer than the API server. The running nodes were not touched [35-39].
- **So the ISOs matter:** until a sync follows the bump, a node installed from its ISO starts on the old version. This follows from the ISO holding the config; no node was reinstalled.

## A bump with another machine config change

- **Every node takes the new images at once** [09-13]. The file said 1.37.3, the cluster ran 1.37.2 and the change was one sysctl. The apply took 10 s. All four kubelets restarted together, all three API servers, controller managers and schedulers changed within about 15 s, and the API failed for about 9 s. No upgrade ran, so nothing was ordered, waited for or checked.
- **The plan does not show it:** with and without the sysctl it lists the same resources, and the machine config is a sensitive value [03, 09]. A guard cannot tell the two apart from the plan's actions.
- **A skipped minor would pass this way:** the refusal is `upgrade-k8s`'s, which does not run. Not run.

## What a guard can read

Each read took under 0.15 s on this cluster [14].

- **Each node's machine config** (`talosctl get mc v1alpha1`): the images a sync would replace, for every component, with the API down too. After an interrupted upgrade it shows the mix.
- **The API's `/version`:** one API server, whichever answers.
- **The nodes' `kubeletVersion`:** kubelets only.
- **The control-plane pods' images:** these are mirror pods, which lagged the machine config by about a minute after the interrupt.

## A `kubernetes_version` change through OpenTofu (source read)

Read in the source of siderolabs/talos v0.12.0 and the Talos v1.14.0 it pins. Nothing was run. A project's `talosctl` is 1.15.0, whose source was not read.

- **`talos_cluster` runs a real `upgrade-k8s`** when `kubernetes_version` changes ([`talos_cluster_resource.go#L369-L374`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go#L369-L374)).
- **Its order** ([`talos_managed.go#L84-L169`](https://github.com/siderolabs/talos/blob/v1.14.0/pkg/cluster/kubernetes/talos_managed.go#L84-L169)): compatibility with Talos, removed flags and APIs, image pre-pull, kube-apiserver on each control plane in turn, then kube-controller-manager, then kube-scheduler, kube-proxy, kubelets one node at a time with control planes first, then the manifests.
- **What it waits for:** each static pod Ready (5 minutes) and each node Ready at the new version (3 minutes). It does not cordon or drain, and checks neither etcd nor the cluster's health.
- **It refuses to skip a minor** ([`path.go#L58-L101`](https://github.com/siderolabs/go-kubernetes/blob/v0.2.41/kubernetes/upgrade/path.go#L58-L101)). The removed-item checks are keyed by a pair of minors, so a patch bump runs none.
- **`ignore_kubernetes_upgrade_drift` keeps `talos_machine` out of it:** it strips the component images' tags before hashing the config, so a bump of the version alone applies nothing to a running machine, though the plan lists an update (shown live above) ([`config_hash.go#L18-L50`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/config_hash.go#L18-L50)).
- **A version bump with any other machine config change in the same apply is unsafe.** `talos_machine` then applies the whole config, new images included, to every node with no lock between them, before `upgrade-k8s` runs ([`talos_machine_resource.go#L747-L759`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_machine_resource.go#L747-L759)). The restarts run in parallel (shown live above). That a minor bump then skips the removed-item checks follows from no upgrade running; it was not run.
- **A failed upgrade resumes on the next apply.** Update returns before it sets the state, the upgrade starts from the lowest control-plane pod version, and what is already at the target is skipped. A kubelet that is not healthy blocks the run at its turn ([`kubelet.go#L89`](https://github.com/siderolabs/talos/blob/v1.14.0/pkg/cluster/kubernetes/kubelet.go#L89)); live, a dead control-plane kubelet stopped a run earlier, above. That the state keeps the old version is the plugin framework's behaviour, from memory.
- **The wait for a kubelet to restart has no limit of its own:** it waits for the kubelet to stop and come back healthy, bounded only by the caller's context, and the 3 minutes start after it ([`kubelet.go#L122-L154`](https://github.com/siderolabs/talos/blob/v1.14.0/pkg/cluster/kubernetes/kubelet.go#L122-L154)). Live, it was still waiting after 9 minutes (above).
- **Nothing reads the running version.** `talos_cluster`'s Read returns the state ([`talos_cluster_resource.go#L315-L325`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go#L315-L325)), so a cluster upgraded by hand shows no drift.
- **One timeout covers the whole upgrade:** `timeouts.update`, 30 minutes by default. The module sets none.
- **Not checked:** the provider's own upgrade live, and whether 30 minutes is enough for a large cluster.
