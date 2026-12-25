# Findings

## A `kubernetes_version` change through OpenTofu (source read)

Read in the source of siderolabs/talos v0.12.0 and the Talos v1.14.0 it pins. Nothing was run. A project's `talosctl` is 1.15.0, whose source was not read.

- **`talos_cluster` runs a real `upgrade-k8s`** when `kubernetes_version` changes ([`talos_cluster_resource.go#L369-L374`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go#L369-L374)).
- **Its order** ([`talos_managed.go#L84-L169`](https://github.com/siderolabs/talos/blob/v1.14.0/pkg/cluster/kubernetes/talos_managed.go#L84-L169)): compatibility with Talos, removed flags and APIs, image pre-pull, kube-apiserver on each control plane in turn, then kube-controller-manager, then kube-scheduler, kube-proxy, kubelets one node at a time with control planes first, then the manifests.
- **What it waits for:** each static pod Ready (5 minutes) and each node Ready at the new version (3 minutes). It does not cordon or drain, and checks neither etcd nor the cluster's health.
- **It refuses to skip a minor** ([`path.go#L58-L101`](https://github.com/siderolabs/go-kubernetes/blob/v0.2.41/kubernetes/upgrade/path.go#L58-L101)). The removed-item checks are keyed by a pair of minors, so a patch bump runs none.
- **`ignore_kubernetes_upgrade_drift` keeps `talos_machine` out of it:** it strips the component images' tags before hashing the config, so a bump of the version alone applies nothing to a machine ([`config_hash.go#L18-L50`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/config_hash.go#L18-L50)).
- **A version bump with any other machine config change in the same apply is unsafe.** `talos_machine` then applies the whole config, new images included, to every node with no lock between them, before `upgrade-k8s` runs ([`talos_machine_resource.go#L747-L759`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_machine_resource.go#L747-L759)). That the restarts then run in parallel, and that a minor bump then skips the removed-item checks, is inferred.
- **A failed upgrade resumes on the next apply.** Update returns before it sets the state, the upgrade starts from the lowest control-plane pod version, and what is already at the target is skipped. A kubelet that is not healthy blocks the run at its turn ([`kubelet.go#L89`](https://github.com/siderolabs/talos/blob/v1.14.0/pkg/cluster/kubernetes/kubelet.go#L89)). That the state keeps the old version is the plugin framework's behaviour, from memory.
- **The images are pulled before the dry run is tested for:** `talos_managed.go#L144` pre-pulls on the nodes whenever `PrePullImages` is set, which is `talosctl`'s default, so a dry run may pull images.
- **The wait for a kubelet to restart has no limit of its own:** it waits for the kubelet to stop and come back healthy, bounded only by the caller's context, and the 3 minutes start after it ([`kubelet.go#L122-L154`](https://github.com/siderolabs/talos/blob/v1.14.0/pkg/cluster/kubernetes/kubelet.go#L122-L154)).
- **Nothing reads the running version.** `talos_cluster`'s Read returns the state ([`talos_cluster_resource.go#L315-L325`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go#L315-L325)), so a cluster upgraded by hand shows no drift.
- **One timeout covers the whole upgrade:** `timeouts.update`, 30 minutes by default. The module sets none.
- **Not checked:** a live run, and whether 30 minutes is enough for a large cluster.
