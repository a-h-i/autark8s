# Findings

## The live spikes

Run on the dev platform: three control planes and one worker on Talos v1.15.0, built at Kubernetes v1.37.2, with `talosctl` 1.15.0 and `ignore_changes` on `talos_cluster`. A sync with the file at v1.37.3 took the cluster there, and the upgrade to v1.37.4 started from that. Raw output is in `work/reports/` of the main checkout; the numbers in brackets are its files.

## `talosctl upgrade-k8s` (1.15.0)

- **It takes one control-plane node:** `-n <node>`, or a talosconfig that names one. Two nodes are refused (`requires exactly one node`), a worker too (`kubeconfig is only available on control plane nodes`). `--endpoint` was not needed. `--to` took `1.37.4` and `v1.37.4` [20, 41].
- **Always pass `--to`:** its default is 1.38.0 ([`upgrade-k8s.go#L66`](https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/talos/upgrade-k8s.go#L66)).
- **The dry run is not read-only** [15-19]:
  - It pulled every target image on every node, in 59.5 s. With `--pre-pull-images=false` it took 0.5 s and printed no pre-pull lines.
  - It applied the machine config to each control plane again, without a reboot: its version went from 2 to 3 [16, 19], and to 4 on the next dry run that reached that step [20, 23]. In a dry run the kube-proxy step still applies the config, with an empty patch ([`talos_managed.go#L233-L259`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/talos_managed.go#L233-L259)). What the write changed was not diffed.
- **What it prints:** the detected version, the nodes, each node's compatibility with Talos, the pre-pulls, then for each component and node `update <component>: 1.37.3 -> 1.37.4` and `skipped in dry-run`, then each manifest and whether it changes [17].
- **A whole upgrade of 3 control planes and 1 worker, images cached, took 7 min 20 s** [34]. It was timed going back from 1.37.4 to 1.37.3, which it accepts within a minor. It prints, per node, `starting update`, `machine configuration patched`, `waiting for ...` and `successfully updated`, then the manifests and `done`.
- **Order:** as the source read had it, on 1.15.0 too. It patches the kube-proxy image although the cluster has no kube-proxy (Cilium replaces it). It does not cordon or drain, and checks neither etcd nor the cluster's health (source read).
- **After it:** every control plane's machine config names the target for the API server, controller manager, scheduler, kube-proxy and kubelet, the worker's for the kubelet. [29] lists these images. The kubelet image is in a separate `KubeletConfig` document: seen in a node's config during the run, not recorded in the raw output.
- **The API stayed up,** apart from single failed requests: a sample every 2 s saw 2 of 248 fail [33].
- **An interrupt (SIGINT) stops the client, not the node** [22-26]:
  - `Signal received, aborting`, then `failed updating service ... context canceled`, exit 1.
  - The node whose config was already patched finishes by itself: its API server changed between 42 s and 2 min after the interrupt [21, 24]. The other nodes stay as they were.
  - A second run starts from the lowest version it finds, skips what is done and finishes. Two interrupts, then a run of 25 s, reached v1.37.4 everywhere [28].
- **The detected version ignores kubelets** ([`detect.go#L28`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/detect.go#L28)): with the control planes done and two kubelets still on 1.37.3, it said `lowest Kubernetes version 1.37.4`, and upgraded them all the same [28].
- **The kubelet restart wait has no limit** ([`kubelet.go#L121-L157`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go#L121-L157)): given a kubelet image that does not exist, it waited until stopped after 9 minutes [40]. The pod waits (5 minutes, [`talos_managed.go#L631`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/talos_managed.go#L631)) and the node wait (3 minutes, started once the kubelet is healthy again) do end.
- **A node left with a dead kubelet blocks the next run** at that node's API server, with no message about the kubelet:
  - The first re-run was stopped at that step by a 200 s timeout [41].
  - A patch of `.machine.kubelet.image` was then rejected (`kubelet config is already set in v1alpha1 config`). Its output was not recorded.
  - The second re-run, with the kubelet still broken, failed after 5 minutes with `context deadline exceeded` [42, whose file name wrongly says "after fix"].
  - Patching the right image into a `KubeletConfig` document brought the node back, and the run after that took 34 s [43]. Neither patch is in the raw output.
- **A skipped minor** is refused before anything else runs: `unsupported upgrade path 1.37->1.39 (from "1.37.3" to "1.39.0")`, exit 1 [20].
- **Against v1.14.0,** the static pod wait watches a different resource and accepts a later config version than the one it expects, where 1.14.0 wanted it exact ([`talos_managed.go#L684`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/talos_managed.go#L684)). The state client differs too (`git diff v1.14.0 v1.15.0 -- pkg/cluster/kubernetes`).

## `ignore_changes` on `talos_cluster`

- **A new cluster bootstraps with it:** every judgement of `tests/e2e/run cluster`, on three control planes, passed [build.log].
- **A sync after a bump does not plan "no change"** [03, 30]. Bumped before or after the upgrade, it plans an update of every `talos_machine` and a replacement of every config ISO (`4 to add, 4 to change, 4 to destroy`). Applying it changed no machine config, pod or kubelet on a running node, and rewrote the ISOs with the new version. The sync after that says `No changes` [05-07, 31].
- **The state keeps the version the cluster was bootstrapped with** (`kubernetes_version = "v1.37.2"` after all of the above) [08]. Nothing uses it: `Create` does not read the version, and `Update` upgrades only when plan and state differ, which `ignore_changes` prevents ([`talos_cluster_resource.go#L243-L377`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go#L243-L377)).
- **A node is made from the file,** not from the state: a worker added while the file said 1.37.4 and the control planes ran 1.37.3 joined as v1.37.4, a kubelet newer than the API server. The running nodes were not touched [35-39].
- **So the ISOs matter:** until a sync follows the bump, a node installed from its ISO starts on the old version. This follows from the ISO holding the config; no node was reinstalled.

## What a guard can read

Each read took under 0.15 s on this cluster [14]. The machine config read covered one node.

- **Each node's machine config** (`talosctl get mc v1alpha1`): the images a sync would replace, for every component. After an interrupted upgrade it shows the mix [23]. It is read through the Talos API, so it should work with the Kubernetes API down: not run.
- **The API's `/version`:** one API server, whichever answers.
- **The nodes' `kubeletVersion`:** kubelets only.
- **The control-plane pods' images:** what runs, so they differ from the machine config while a node is still restarting a pod, as after the interrupt [21, 23].

## A `kubernetes_version` change through OpenTofu (source read)

Read before the spikes, in the source of siderolabs/terraform-provider-talos v0.12.0 and the Talos v1.14.0 it pins. Where a spike showed something else, the sections above hold.

- **`talos_cluster` runs a real `upgrade-k8s`** when `kubernetes_version` changes ([`talos_cluster_resource.go#L369-L374`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go#L369-L374)).
- **Its order** ([`talos_managed.go#L84-L169`](https://github.com/siderolabs/talos/blob/v1.14.0/pkg/cluster/kubernetes/talos_managed.go#L84-L169)): compatibility with Talos, removed flags and APIs, image pre-pull, kube-apiserver on each control plane in turn, then kube-controller-manager, then kube-scheduler, kube-proxy, kubelets one node at a time with control planes first, then the manifests.
- **It refuses to skip a minor** ([`path.go#L58-L101`](https://github.com/siderolabs/go-kubernetes/blob/v0.2.41/kubernetes/upgrade/path.go#L58-L101)). The removed-item checks are keyed by a pair of minors, so a patch bump runs none.
- **`ignore_kubernetes_upgrade_drift` keeps `talos_machine` out of it:** it strips the component images' tags before hashing the config, so a bump of the version alone applies nothing to a running machine, though the plan lists an update (shown live above) ([`config_hash.go#L18-L50`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/config_hash.go#L18-L50)).
- **A failed upgrade resumes on the next apply.** Update returns before it sets the state, the upgrade starts from the lowest control-plane pod version, and what is already at the target is skipped. A kubelet that is not healthy blocks the run at its turn ([`kubelet.go#L89`](https://github.com/siderolabs/talos/blob/v1.14.0/pkg/cluster/kubernetes/kubelet.go#L89)); live, a dead control-plane kubelet stopped a run earlier, above. That the state keeps the old version is the plugin framework's behaviour, from memory.
- **Nothing reads the running version.** `talos_cluster`'s Read returns the state ([`talos_cluster_resource.go#L315-L325`](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_cluster_resource.go#L315-L325)), so a cluster upgraded by hand shows no drift.
- **One timeout covers the whole upgrade:** `timeouts.update`, 30 minutes by default. The module sets none.
- **Not checked:** the provider's own upgrade live, and whether 30 minutes is enough for a large cluster.

## `talosctl upgrade-k8s` on a `talosctl cluster create docker` cluster, in CI

A spike on GitHub-hosted `ubuntu-24.04` runners (4 CPUs, 16 GB): Talos v1.15.0, `talosctl` 1.15.0 from `mise.lock`, one control plane and one worker, Kubernetes v1.37.3 to v1.37.4. Its workflow and scripts are in commit `0adfa9bb` of draft pull request [#1423](https://github.com/a-h-i/autark8s/pull/1423), closed unmerged. The runs: [R1](https://github.com/a-h-i/autark8s/actions/runs/51870756064), [R2](https://github.com/a-h-i/autark8s/actions/runs/51873194679), [R3](https://github.com/a-h-i/autark8s/actions/runs/51875880178). Each job keeps its raw output as an artifact for 30 days.

### It runs on a hosted runner

- **10 of 10 jobs passed,** five in R1 and five in R2. In R1 the script's interrupt never reached `talosctl`, so the interrupt and the resume count from R2 only.
- **Times, over the 10 jobs** (`times.txt` in each artifact): create 58 to 120 s, dry run 6 to 13 s, a whole upgrade 126 to 180 s, destroy about 31 s. R2: interrupt after 53 to 78 s, the second run 51 to 63 s. A job took about 9 minutes, with a 120 s pause and runs a guard would not need.
- **Memory** (`memory.txt`): the host's used memory rose from 1.0-1.4 GiB to 1.8-1.9 GiB. The control plane's container peaked near 660 MiB, the worker's near 240 MiB.
- **Three control planes can't be made this way:** `cluster create docker` has no `--controlplanes`; only the `dev` (QEMU) and `qemu` commands add it ([`cmd_qemu.go`](https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/mgmt/cluster/create/cmd_qemu.go), [`cmd_dev.go`](https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/mgmt/cluster/create/cmd_dev.go)). Adding control-plane containers by hand was not tried.
- **Not run on the workstation:** the node containers are privileged, and Talos in a container still sets host sysctls such as `kernel.panic` and `vm.overcommit_memory` ([`kernel_param_defaults.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/runtime/kernel_param_defaults.go), source read).

### What it shows like the VMs, and what it doesn't

Compared with the VM spike's `17-dryrun.log` and `34-clean-run.log`.

- **The step lines are the same.** With addresses and versions blanked, the lines for the detected version, the nodes, the pre-pulls, each component's steps, `machine configuration patched`, `waiting for`, `successfully updated` and `done` are the same set as on the VMs. They were identical in all 10 jobs.
- **Some lines vary with timing:** how many `waiting, ...` lines there are, and whether `pod is not ready, waiting` shows at all.
- **The manifests differ:** the docker cluster has flannel and kube-proxy, so their manifests are listed, and a version change prints a YAML diff of the kube-proxy `DaemonSet`.
- **An interrupted run resumes** (R2, 5 of 5): SIGINT during the controller manager's step gave `Signal received, aborting` and `failed updating service "kube-controller-manager": ... context canceled`, exit 1. The node finished that step by itself within 120 s. The second run finished the upgrade and printed no `update ...:` line for what was done.
- **The refusals:** `unsupported upgrade path 1.37->1.39 (from "1.37.3" to "1.39.0")`, as on the VMs, and `1.37->1.36` for the lower minor, which had not been run before. Exit 1; the skipped minor was run with and without `--dry-run`, the lower one without.
- **The dry run writes to stdout only** (`dry-run.stderr` is empty in every job).
- **Not shown:** several control planes (order, etcd), Cilium in place of kube-proxy, VMs and their config ISOs, `cluster sync`, and a kubelet that does not come back (not tried).

### Our command can reach such a cluster

Tried with `autark8s cluster talosconfig` in R3, which then drove `talosctl version` and an upgrade dry run with the talosconfig it wrote. `cluster upgrade` was not built yet. What the throwaway project needs, all in the test's script, with no code in the command:

- `--subnet 10.32.<id>.0/24`, so the nodes are at `ip_last_octet` 2 and 3.
- The control plane's address as `api_hostname`.
- The cluster's OS CA read back from the control plane (`get mc`) into a sops-encrypted `talos/<cluster>/secrets.sops.yaml`, with an age key made for the run. `cluster create docker` takes no secrets in.

## `cluster upgrade` on Talos nodes in rootless containers

A spike of 2026-12-26: `autark8s cluster upgrade small` on `images/talos-test-node`, from Kubernetes v1.37.3 to v1.37.4, on Talos v1.15.0, on three control planes and a worker. Its code is on branch `upgrade-container-spike` at `b05f7484`, `spike/upgrade-containers/`; its draft pull request [#1483](https://github.com/a-h-i/autark8s/pull/1483) was closed unmerged. The runner run is [51924101271](https://github.com/a-h-i/autark8s/actions/runs/51924101271), three jobs. The local runs' logs are not tracked.

### What runs

- **A real cluster,** about 70 s after the containers start: etcd bootstrapped, four nodes Ready, every pod ready. The node image is used as it is, with the podman flags of the `kubeconfig-containers` test and a plain `talosctl gen config`. The CNI is Talos's default, flannel, with kube-proxy.
- **Our command, whole:** on a pseudo-terminal, the dry run, the question, `y`, the upgrade, exit 0. Afterwards the four kubelets, the three API servers, controller managers and schedulers, and the control planes' machine configs named v1.37.4. The worker's machine config was not read.
- **The step lines are those of the Go tests' recording,** with addresses and versions blanked, in the four runs compared. The only extra lines are the manifests of flannel and kube-proxy, which the recording's cluster doesn't have.
- **On a hosted runner too:** `ubuntu-24.04`, podman 4.9.3, no root.

### What it costs

|                              | Workstation, 3 GiB a node (3 runs) | Workstation, 1 GiB a node (1 run) | `ubuntu-24.04`, 3 GiB a node (3 runs) |
| ---------------------------- | ---------------------------------- | --------------------------------- | ------------------------------------- |
| Whole run                    | 451 to 454 s                       | 483 s                             | 476 to 572 s                          |
| Containers to all pods ready | 67 s                               | 67 s                              | 67 to 74 s                            |
| The upgrade command          | 380 to 382 s                       | 412 s                             | 378 to 466 s                          |
| Of which the dry run         | 32 to 33 s                         | 33 s                              | 19 to 23 s                            |
| Memory, summed peaks         | about 6 GiB                        | about 3.8 GiB                     | about 6 GiB                           |

- **A runner job** takes 9 to 10.5 minutes with the tools' install.
- **Disk:** about 4.2 GiB of volumes a run, plus the node image's 249 MB.
- **Pulls:** about 46 images a run from `registry.k8s.io` and `ghcr.io`, so the nodes need the network. Nothing is cached between runs.
- **Steadiness:** every run that started a cluster correctly passed, 5 of 5 on the workstation and 3 of 3 on the runner. Eight runs say little about a rare flake.

### What it can't show

- **A Service whose backend is on the pod's own node doesn't answer:** the host has no `br_netfilter`, and a rootless container can't load it. Pod to pod across nodes works, and so does a Service from another node. The upgrade doesn't notice; a test of an app would. Measured on the workstation, not on the runner.
- **Cilium can't run on these nodes,** because the kernel refuses eBPF in a rootless container. Told by another session and not run by us: branch `cilium-container-spike`, `spike/cilium-containers/REPORT.md`.
- **VMs, config ISOs, OpenTofu and `cluster sync`** are not there.

**Not checked:** an interrupted upgrade and its resume, the refusals (the docker spike ran both, above), one control plane, less than 1 GiB a node, whether workloads keep serving, a loaded machine, macOS, and that the comparison goes red on a `talosctl` that prints other lines. No other version was run.

## What the upgrade's dry run catches on an unhealthy cluster

A spike of 2026-12-27: `autark8s cluster upgrade small`, built from `main` at `116f1669`, on Talos v1.15.0 nodes in rootless podman ([the setup above](#cluster-upgrade-on-talos-nodes-in-rootless-containers)), three control planes and a worker, Kubernetes v1.37.3 to v1.37.4. Each case was run once, so the times are single samples.

**How each fault was made.** Talos refuses to stop `kubelet` or `etcd` through its API (`doesn't support stop operation via API`), so their processes were frozen with `SIGSTOP`; `talosctl service` then showed `HEALTH Fail`. A crashed or crash-looping process was not tried. A node that doesn't answer was a paused container, or a stopped one, which removes it. `NotReady` with a healthy kubelet was made by deleting the worker's `/etc/cni/net.d/10-flannel.conflist`.

### The dry run

| Case                                             | Caught by the dry run | Names the node   | Names the cause      | Exit, time |
| ------------------------------------------------ | --------------------- | ---------------- | -------------------- | ---------- |
| Kubelet dead on a control plane                  | yes                   | yes, its address | yes                  | 1, 0.5 s   |
| Kubelet dead on the worker                       | yes                   | yes, its address | yes                  | 1, 0.5 s   |
| etcd member frozen, quorum holds (second member) | **no**                | no               | no                   | 0, 1.2 s   |
| etcd member frozen on the first control plane    | **no**                | no               | no                   | 0, 33 s    |
| Control plane paused (second)                    | yes                   | yes, its address | yes, in gRPC's words | 1, 20 s    |
| Control plane paused (first, the one asked)      | yes                   | yes, its address | yes, in gRPC's words | 1, 20 s    |
| Control plane stopped (second)                   | yes                   | yes, its address | yes, in gRPC's words | 1, 1 s     |
| Worker paused                                    | yes                   | yes, its address | yes, in gRPC's words | 1, 20 s    |
| Worker stopped                                   | yes                   | yes, its address | yes, in gRPC's words | 1, 14 s    |
| Worker `NotReady`, kubelet healthy (no CNI)      | **no**                | no               | no                   | 0, 1.3 s   |

- **Times** of about 1 s are with the images already on the nodes. A first dry run pulls them and took 33 s on a healthy cluster. A dead kubelet is found after that pull; a node that doesn't answer is found before it.
- **The messages,** each ending `; no version changed`:

  ```text
  autark8s: talosctl upgrade-k8s failed: failed upgrading kubelet: error updating node "10.32.1.12": kubelet is not healthy
  autark8s: talosctl upgrade-k8s failed: node "10.32.2.12": rpc error: code = Unavailable desc = connection error: desc = "transport: authentication handshake failed: context deadline exceeded"
  autark8s: talosctl upgrade-k8s failed: node "10.32.2.12": rpc error: code = Unavailable desc = connection error: desc = "transport: Error while dialing: dial tcp 10.32.2.12:50000: connect: no route to host"
  ```

  With the first control plane paused, the node's message starts `10.32.2.10: error getting server version:`. No message gives a node's name from the cluster's file.

- **The dry run is ahead of Kubernetes:** it refused a dead worker kubelet while `kubectl get nodes` still said `Ready`.

### The upgrade, where the dry run passed

- **etcd member frozen on the second control plane: it stops halfway** after 6 min, exit 1. The first control plane's API server went to v1.37.4. The second's config was patched and its pod never came: none of its static pods was listed. The rest stayed on v1.37.3.

  ```text
  autark8s: talosctl upgrade-k8s failed: failed updating service "kube-apiserver": error updating node "10.32.1.12": context deadline exceeded
  ```

  Nothing names etcd. The command says it carries on `once small-cp-2 (10.32.1.12) is healthy`. With the process resumed, a second run took every component to v1.37.4 in 4 min 43 s.

- **Worker without a CNI: it stops at the last node** after 9 min, exit 1. The control planes and the worker's kubelet went to v1.37.4, the worker stayed `NotReady`, and kube-proxy stayed on v1.37.3, because the manifests come after the kubelets. The command's own line says only `talosctl upgrade-k8s failed: timeout`; the reason is some lines above it:

  ```text
  failed upgrading kubelet: error updating node "10.32.1.11": 3 error(s) occurred:
    node version mismatch: got "v1.37.3", expected "v1.37.4"
    node is not ready
    timeout
  ```

  A second run with the node still `NotReady` passed its dry run and failed the same way after 3 min 10 s. With the CNI back, a third took 13 s and finished.

### A node that fails between the dry run and the yes

- **The worker stops answering:** the upgrade's own start fails 20 s or so after the yes, exit 1, and no component changes.
- **The worker's kubelet dies:** the upgrade runs for about 6 min and fails at the worker's turn with `kubelet is not healthy`, exit 1. The control planes are on v1.37.4; the worker and kube-proxy are not. A second run with the kubelet still dead fails its dry run in 1 s. With it back, the run after takes 24 s and finishes.

**Not checked:** more than one fault at once (the dry run stops at the first kubelet it finds dead, source read), a crashed rather than frozen `etcd` or kubelet, a kubelet dead for only a few seconds, `etcd` without quorum, a full disk or memory pressure, whether the API kept answering during the stopped upgrades, and VMs.

### What a check would add (a view, not decided)

- **Nothing for a dead kubelet or a node that doesn't answer.** The dry run refuses both, fast.
- **Two gaps:** an unhealthy `etcd` member, and a node `NotReady` for another reason. Both cost a half-upgraded cluster after 6 to 9 min, and a second run finished each once the fault was gone.
- **The smallest form:** `etcd`'s service is `Running` and healthy on every control plane (`talosctl service etcd`), and every node is `Ready`. Run it before the question and again after the yes, which would also catch the dead kubelet above. It narrows that window and does not close it.
- **Its cost, estimated:** one iteration, two reads with a time limit each and their messages, and tests on recorded output. Reading output that `talosctl` may change is the lasting part.
- **Cheaper:** no check, and a line in [the procedure](../../../docs/procedures/upgrade-kubernetes.md) to look at both before upgrading.
