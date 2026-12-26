# Spike: the platform's Cilium on Talos nodes in rootless podman

**Question 1 is a firm no, so the spike stopped there.** Cilium's agent can't start in a rootless container: the kernel refuses every eBPF map and program there. No Helm value changes that.

- Code: `spike/cilium-containers/`, branch `cilium-container-spike`, on `b05f7484`.
- Machine: Fedora 45, kernel 7.3.10, podman 6.2.1, crun 1.32, SELinux enforcing. Talos v1.15.0, Kubernetes v1.37.4, Cilium 1.20.6.
- Time used: about 15 minutes of the three hours.

```sh
spike/cilium-containers/probe.sh                          # the kernel alone, no cluster
mise x -- spike/cilium-containers/spike.sh up             # fails at the worker, see "What failed"
mise x -- spike/cilium-containers/spike.sh cilium         # the platform's values, then small's
mise x -- spike/cilium-containers/spike.sh evidence
mise x -- spike/cilium-containers/spike.sh probe
mise x -- spike/cilium-containers/spike.sh down
```

## 1. Does the platform's Cilium start? No

The node was a control plane with no flannel and no kube-proxy: API server up in 44 s, node registered and `NotReady`, as it should be without a CNI.

**With the platform's values as they are,** the agent pod stops in its init container `mount-bpf-fs`. The operator runs; Envoy runs but is not ready.

```text
cilium-lzbt2                         0/1     Init:Error   2 (43s ago)
--- pod/cilium-lzbt2 mount-bpf-fs
mount: /sys/fs/bpf: permission denied.
```

**With changed values,** the agent container then starts and exits, with the same error every time:

| Change                                                                                                                                                                  | Gives up                                                        | Result   |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------- | -------- |
| `bpf.autoMount.enabled=false`, `devices=eth0`                                                                                                                           | pinned maps that outlive the agent; the NIC name of a real node | fatal    |
| the first row, and off: kube-proxy replacement, socket LB, BPF masquerade, WireGuard and strict mode, L2 announcements, Hubble, L7 proxy, Envoy; legacy host routing on | nearly all the platform sets                                    | the same |
| the first row, and the agent's hidden `dry-mode`                                                                                                                        | the whole datapath, so also policies                            | the same |

```text
level=fatal msg="unable to set memory resource limits" ... error="failed to set memlock rlimit: operation not permitted"
```

**The memlock message is a symptom.** Cilium's eBPF library first creates a map; only when that is refused does it try to raise the limit (`cilium/ebpf` v0.22.0, `rlimit/rlimit_linux.go`, `detectMemcgAccounting`). Raising the limit would only move the failure to the first map.

**Do eBPF programs load? No.** A privileged pod on the Talos node (`spike.sh probe`); a plain rootless container with `--cap-add all` and no seccomp, masking or SELinux label says the same (`probe.sh`):

```text
CapEff: 000001ffffbeffff
mount bpffs: rc=32          (mount: /b: permission denied.)
map create: rc=255          (Error: map create failed: Operation not permitted)
prog load: rc=255           (bpf_object__probe_loading(): -EPERM)
```

The capabilities are those of podman's user namespace. For these calls the kernel wants them in the host's own. A network interface, a `clsact` qdisc and a WireGuard link could be made, so eBPF is what is missing, not network rights.

## 2 to 6. Not run

The brief stops at the first firm no. Service on its own node, network policy, Flux's layer, Alloy, cost and the GitHub runner have no answer from this spike.

## What would need root

None of these was run.

- **Rootful containers.** `sudo podman run ...` with the flags of `spike.sh`'s `node`. The nodes would load eBPF programs into the host's kernel, with the host's root. That it then works is a guess, but a near one: see below.
- **`sudo sysctl kernel.unprivileged_bpf_disabled=0`** (now 2) lets any user of the host load a few simple program types. A guess: not enough, since Cilium's `tc` programs still need the capabilities.
- **A BPF token:** root on the host lets one user namespace's bpffs use eBPF. The library Cilium 1.20.6 uses looks for one by itself (`internal/sys/token.go`). I found no option for it in podman-run's man page or crun's strings, so it would take a root helper of our own. A guess: Cilium does calls a token does not cover.

## What failed

- **The worker never joined,** so all of the above is from the control plane. Its kubelet's first error was `error creating fsnotify watcher: too many open files`. The host allows 256 inotify instances per user, and another session's four-node cluster was running. A guess: the two together used them up; I did not count them.
- **A kubelet in that loop piles up mounts:** `/sys/kernel/security` doubled with its restarts to 65,535 mounts, then `no space left on device`. I stopped the worker. A test that starts such nodes should stop them as soon as the kubelet fails.
- **Talos refuses the platform's `forwardKubeDNSToHost: false`** in a container: `forwardKubeDNSToHost must be enabled in container mode`. The platform sets it because of BPF masquerade. So a Talos container can't hold the platform's machine config unchanged, with root or without.
- My first nodes died when the script ended: `scripts/test-slice` stops conmon with the run. The nodes now go into the slice with `--cgroup-parent`, and the script stays outside.

## Where I left the brief

- **The machine config is not rendered by `tofu/modules/talos-config`.** It is `talosctl gen config` with that module's pod range, no flannel and no kube-proxy. The firewall, kubelet, OIDC and VM documents are left out.
- **Nodes are in `10.32.77.0/24`,** without the API proxy, to keep clear of the other session's cluster.

## What I would do next

1. **For the two CI scenarios, use kind on rootful Docker,** as `adi/bridge/live/run` does. It already runs this Cilium version in default deny with Flux's controllers, and its workflow passed on `ubuntu-latest` in its last four runs on `main`. It is not Talos, and it sets three Cilium values of its own instead of the platform's. How many of the platform's values start there is the next thing to try. Alloy reads Talos paths, so its DaemonSet may need stand-ins.
2. **If the scenarios must run rootless,** ask question 4 with flannel and without the Cilium release. It would test the layers' readiness, not the network. Policies need their CRDs, and nothing would enforce them. Not tried.
3. **For Cilium settings and policies with Talos machine configs, use VMs.** Rootful Talos containers would still refuse the host DNS setting above.
