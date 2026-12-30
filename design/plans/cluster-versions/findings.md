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

## A minor upgrade from v1.36 to v1.37

A spike on 2026-12-28, with the CLI of `main` at `3461fc33` unchanged, Talos v1.15.0, from v1.36.8 to v1.37.4: on three control planes and a worker in rootless podman, and on the dev platform's VMs with Cilium and no kube-proxy. Raw output is in `work/reports/minor-upgrade-spike/` of the main checkout.

- **It works end to end** on both: exit 0, every node `Ready` on v1.37.4. The run on VMs was interrupted and carried on, not one run.
- **`talosctl` prints two lines a patch upgrade does not:** `checking for removed Kubernetes component flags` and `checking for removed Kubernetes API resource versions`. Every step is still found, and the list of what is done after an interrupt was right.
- **A removed feature gate makes the dry run exit 1,** with a table that names nodes by address. Removed flags and API versions were not run.
- **Time:** the longest step took 83 s and the slowest image pull 7.8 s, on a fast network.
- **A worker made again while the file was ahead** joined with a kubelet on v1.37.4 while the API servers ran v1.36.8. In containers it went `Ready` and ran a pod, and kept logging `podcertificaterequests ... is forbidden`. Not tried with Cilium.
- **A second run can skip the checks for removed items** where there is no kube-proxy: `talosctl` takes the version it upgrades from from the control plane's pods and kube-proxy, never from the kubelets ([`detect.go`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/detect.go)). Once the control planes are done, it sees v1.37 to v1.37 while kubelets are on v1.36. Seen in containers with kube-proxy deleted and a removed gate set by hand after the first run: the kubelet failed on `unrecognized feature gate`, and the command stopped at its limit naming the node.
- **A v1.36 kubelet in a rootless container needs the `KubeletInUserNamespace` gate,** which is on by default from v1.37.
- **Not checked:** one control plane, a released CLI, a slow registry, workloads serving during the upgrade.

## A Talos upgrade with `talosctl`, outside OpenTofu

Two spikes on 2026-12-29, on the dev platform's VMs: three control planes and a worker, Kubernetes v1.37.4, `talosctl` 1.15.0, the Talos provider 0.12.0, from Talos v1.14.7 to v1.14.9 and then to v1.15.0. The host was loaded by other runs, so one failed sample of the API is noise. Raw output is in `work/reports/talos-upgrade-spikes/` of the main checkout.

- **`talosctl upgrade` on one node:** it pulls the installer, installs to the other boot slot, cordons, drains, reboots, waits for the machine and the node to be ready, and removes its cordon. It prints every step. 227 s with the pull, 67 to 110 s with the image there. When it exits 0 the evicted pods are not running yet; they were about 30 s later.
- **OpenTofu does not see it.** `talos_machine` never reads the node, since the client configuration is write-only.
  - With the file on the old version, a sync plans no change.
  - With the file on the new version, the plan updates every node's `talos_machine`, the upgraded ones too, and applying it installs, drains and reboots a node that already runs that version.
  - A sync like that after all control planes were upgraded drained and rebooted the three at once: the API failed for about 70 s, and the apply ended with an error. The cluster came back by itself.
- **`ignore_changes = [image]` on `talos_machine` makes OpenTofu agree.** The sync then applied the config in 9 s with no reboot, the next one planned no change, and the hosts' ISOs and config ISOs carried the new version. A worker destroyed and made again came up on the file's Talos.
  - **Not run:** the image also carries the schematic, so a changed list of extensions would no longer reach a running node through a sync.
- **`talosctl` checks neither etcd nor the other nodes** before it starts, and does not skip a node already on the version: run again, it installs, drains and reboots again.
  - Control planes one at a time: 97 to 110 s each, three healthy members each time it exited, at most two short elections, a few failed samples of the API.
  - Two control planes named in one call: both rebooted together, quorum was lost, the API failed for about 19 s, exit 0, no warning.
  - Starting the next as soon as the last one's etcd stopped answering broke nothing: etcd runs about 43 s into a reboot.
- **Interrupted:** during the drain, the node stays cordoned on the old version with the new one installed, and any later reboot starts the new one. During the wait for the reboot, the node upgrades all the same and stays cordoned.
- **The provider's own way** has the same order, prints only that it is still modifying, upgrades the nodes of one apply together, and checks etcd no more than `talosctl`. Compared on a reinstall of the same version, not on a change of version.
- **Rootless container nodes can't run it:** Talos refuses an upgrade in container mode (source read, not run).
- **Today's procedure** rests on `-target`: a plain sync with a new `talos_version` upgrades every node in one apply.
- **Not checked:** a drain that a webhook blocks, TopoLVM volumes, a cluster that can't fit its pods.

### When a Talos upgrade fails, and the way back

A third spike on 2026-12-29, on the same kind of cluster. Raw output is under `spike3/` of the same folder.

- **A drain that a PodDisruptionBudget blocks:** `talosctl upgrade` installs first, then cordons and drains. It repeats that it is evicting the pod, never names the budget, and after its 5 minutes exits 1. The node keeps running the old Talos, cordoned, with the new one installed as the boot default: any reboot starts it. With the budget removed during the drain, the same run finished and exited 0.
- **`talosctl rollback`** exits 0 within a second and waits for, cordons and drains nothing. The node reboots into the previous Talos at once. A worker was not `Ready` for about 27 s; a control plane for 68 s, with no change of etcd's leader and three healthy members afterwards. A node rolled back after a failed drain stays cordoned.
- **A new Talos whose kernel panics does not come back by itself.** The node looped through 33 panics in about 12 minutes on the new slot, with no fallback. `talosctl upgrade` exited 1 after 867 s with no line that says why; only the console shows it. It came back when the other slot was chosen in the boot menu at the console, and stayed back only after `talosctl rollback` set the default. From the source, not run: Talos reverts the default by itself when it fails after `machined` starts.
- **A sync notices neither a rollback nor a schematic.** A worker that `talos_machine` upgraded and that was then rolled back is not in the next plan, with or without `ignore_changes`. A node destroyed and made again comes up on the file's version.
- **A change of version by `talos_machine` with `-target`:** 179 s for a worker, the same order as `talosctl`, and it prints only that it is still modifying.
- **An extension added on an unchanged version,** with `ignore_changes = [image]`: the sync changes each node's machine config and the ISOs, reboots nothing, and the next sync plans no change while every node runs the old schematic. `talosctl upgrade --image` with the new schematic's installer then behaves as any upgrade. A node shows its schematic in `talosctl get extensions`, in `talosctl get imagefactoryschematic` and in the node's annotation `extensions.talos.dev/schematic`. A worker made again comes up with the extension.
- **Not checked:** a node or a control plane made again while it loops, a failure after `machined` starts, an extension removed.

## What `cluster sync` can tell from a plan, and a worker made halfway through a minor upgrade

A run of 2026-12-29 on the dev platform's VMs: three control planes and a worker with Cilium and no kube-proxy, Talos v1.15.0, built at Kubernetes v1.36.8 with the file on v1.37.4. Raw output is in `work/reports/iteration-10/` of the iteration's worktree.

- **A VM that is only gone,** its disk kept: the plan creates `libvirt_domain` and updates `terraform_data.vms`. No `talos_machine` changes. The VM starts on its old disk and config.
- **A node made again,** VM and system disk gone: the plan also creates `libvirt_volume.system` (`system_controlplane` on a control plane) and replaces the node's `terraform_data.config_iso`. `talos_machine` is still unchanged, so the volume is what tells a made node apart. An added node creates its `talos_machine` too.
- **An upgrade interrupted at the first kubelet** left every control plane's machine config on v1.37.4 for the API server, controller manager and scheduler, and every kubelet on v1.36.8.
- **A worker made again then** joined with a kubelet on v1.37.4 beside the others on v1.36.8. It was `Ready` 100 s after the apply, ran 20 pods, was still `Ready` five minutes later, and its kubelet logged no `forbidden` line, unlike a worker ahead of the API servers ([a minor upgrade](#a-minor-upgrade-from-v136-to-v137)).
- **`cluster upgrade` with the file a minor behind the nodes** fails in its dry run: `unsupported upgrade path 1.37->1.36`.

## A control plane lost in the middle of a minor upgrade

Run on the dev platform's VMs at `866ad8a9`, Talos v1.15.0, three control planes and a worker, v1.36.8 to v1.37.4. Lost: the VM and both its volumes destroyed. Two states: the upgrade stopped before the lost node's API server moved, and after every API server moved with two kubelets still to go.

- **`cluster upgrade` does not carry on without the dead node** while Kubernetes lists it: the dry run exits 1 in 3 to 4 seconds and nothing changes. It takes its nodes from Kubernetes, not from the cluster's file, so taking the node out of the file does not help it.
- **Once the Node object is deleted, the upgrade runs,** whether or not the dead etcd member is still listed. Run to the end in the later state: every node on v1.37.4 in 15 seconds.
- **With the dead node left in the file, the two commands are enough.** Sync makes it again, on the version the refusal names where it refuses first, and the upgrade then finishes. The way back of the upgrade procedure, "When it stops", worked in both states.
- **With the node taken out of the file while Kubernetes lists it, they are stuck.** Sync refuses with the file on either minor and names the upgrade, and the upgrade fails on the dead node. [The runbook for a host that is gone for good](../../../docs/runbooks/remove-a-host-that-is-gone-for-good.md) does not end there: its "sync it" step is refused.
- **The way out that ended healthy:** `kubectl delete node` for the dead control plane, `cluster upgrade --apply`, `cluster sync --apply`, then `talosctl etcd remove-member`. Two control planes and the worker `Ready` on v1.37.4, every Kustomization `True`, a ConfigMap made before the loss still there. No page names `kubectl delete node` for a control plane.
- **Sync removes neither the Node object nor the etcd member** of a control plane taken out of the file.
- **For a sync that runs the upgrade as a step:** it meets the same failure for a dead node that Kubernetes lists. Making a node again needs no upgrade first; dropping one needs its Node object gone first.
- **Not run:** the upgrade to the end from the earlier state with the Node deleted, the removal case in the earlier state beyond previews, a dead worker, two dead control planes, and a control plane moved to another host.

## A plan saved before an upgrade, applied after it

Run on the dev platform's VMs on 2026-12-29: three control planes and a worker, Talos v1.15.0, `cluster tofu -- plan -out`, `cluster upgrade --apply`, `cluster tofu -- apply` of the saved plan. Raw output is in `work/reports/iteration-12/` of the iteration's worktree.

- **A bump with a machine config change, v1.36.8 to v1.37.3:** the apply completes. The change reaches every node, and no component or kubelet restarts.
- **A patch bump alone, v1.37.3 to v1.37.4:** the apply completes, and replaces each config ISO. Component versions and start times, kubelet processes and boot IDs are unchanged, and the next plan says `No changes`.

## Lost nodes under a sync that upgrades

Run by hand on the dev platform's VMs on 2026-12-29: three control planes and a worker, v1.36.8 with the file on v1.37.4, the upgrade stopped with every API server, controller manager and scheduler on v1.37.4 and three kubelets on v1.36.8. `small-cp-3`'s VM and disk were destroyed. Raw output is in `work/reports/iteration-12/lost/` of the iteration's worktree.

- **A config change beside the lost node** is refused, and a sync without it makes the node again, names the nodes left behind, and the node joins etcd with no hand step.
- **Lost again and taken out of the file,** the sync's dry run fails and names `kubectl delete node`. After that command the next sync upgrades and applies.
- **The dead etcd member stays** until `talosctl etcd remove-member`; the upgrade ran with it listed.

## A lost node made on the version the cluster runs, by hand

A spike on 2026-12-30 for iteration 13, on the dev platform's VMs with the CLI of `main` at `74eb498d` unchanged: three control planes and a worker on v1.36.8, the file on v1.37.4. The file was set back and forward by hand; no sync that edits it was written. Raw output is in `work/reports/iteration-13-spike/` of the main checkout.

- **The order works end to end:** file back, a sync that makes the lost node, file forward, the upgrade, a last sync. Run with a lost worker, and with a lost control plane and worker beside a sysctl patch for every node. The lost control plane's etcd member was replaced with no step by hand.
- **The last plan is not the config ISOs alone.** It updates every `talos_machine` in place and replaces every config ISO. Each machine config differs only in the `image:` lines of the Kubernetes components, from the running version to the file's, and each ISO only in its config's hash. The plan's JSON shows that, so a version-only plan can be told from any other. Applying it restarted nothing.
- **`Ready` right after the apply is the lost node's.** Kubernetes showed the destroyed node `Ready` for 36 s after the apply ended, then `Unknown`, then a new `bootID` not ready, then `Ready`. The Node's name and UID stay; `bootID`, `machineID` and `systemUUID` change. A new `bootID` and then `Ready` is the test. The apply does not wait for it.
- **`tofu apply` of a saved plan reads the cluster's file again.** A file made invalid after the plan failed the apply halfway, with the worker's config ISO already overwritten. A changed version alone did not fail it, and the planned version was applied.
- **A sync killed with the file set back loses the bump without a word:** the next sync says `nothing changed` and exits 0. Only `git status` shows it, and only when the bump was committed.
- **A killed CLI does not stop `tofu`:** after `SIGKILL` of the CLI alone, `tofu` ran on and applied the whole plan. After `SIGKILL` of the process group in an apply, a volume the state does not hold stayed on the host, and the next apply failed on it until `virsh vol-delete` by hand. That happens today, with no edit.
- **A plain text replace of the version line** changes nothing, silently, for a quoted value or key, an anchor or a value on the next line, and edits the wrong line after a commented-out copy. Replacing at the position the YAML parser gives worked for all shapes tried but an alias and a block scalar.
- **Sync prints a plan while it makes it.** `tofu show` of a saved plan prints the same list of changes.
- **Not run:** a sync that edits the file itself, Ctrl-C, two control planes lost, a control plane lost between two API servers' upgrades, a patch that needs a reboot, another command started while the file is set back, and the two other ways to give OpenTofu the version.

## What deleting a lost node's Node object touches

Read in the source on 2026-12-30 for iteration 13. Nothing here was run.

- **TopoLVM deletes storage claims when a Node object is deleted.** `topolvm-node` puts the finalizer `topolvm.io/node` on its Node, and on the Node's deletion the controller deletes the claims selected to that node, also where the data disk outlived the VM ([research](../../research/topolvm.md#a-node-that-is-deleted)). The clean-up runs in one controller pod; if that pod ran on the lost node, the deletion waits for it to be scheduled elsewhere.
- **Not verified:** that only nodes with a data disk carry the finalizer.

## An upgrade with the file's first control plane lost

Run on 2026-12-30 on the dev platform's VMs, three control planes and a worker on v1.37.3, the file on v1.37.4, the lost VM undefined or suspended. Raw output is in `work/reports/iteration-13/` of the branch's worktree.

- **The fault:** with the first control plane lost, `cluster upgrade` exits 1 at `talosctl`'s first call, also after `kubectl delete node`. With the third lost and its Node deleted, it exits 0. A `cluster sync` that upgrades does the same.
- **The cause:** `talosctl upgrade-k8s` asks the node it is given for its version and then for the kubeconfig, which was the talosconfig's, the first control plane.
- **The fix:** the node is `127.0.0.1`, so the control plane that takes the connection answers, as `cluster kubeconfig` has it. An upgrade with `--apply` and the sync that then made the lost node again passed.
- **While Kubernetes lists a lost control plane,** the upgrade still fails on it, whichever it is.
- **Still the first control plane:** the default node of `cluster talosconfig`, so a `talosctl` command without `--nodes` goes to it, and the node of OpenTofu's `talos_cluster`.
