# Spike: the platform's Cilium, Flux and Talos's firewall on Talos nodes in docker

**Interim. Stopped before question 2: the nodes change the host's own sysctls, and Cilium would change two more, one of them until a reboot.** The brief leaves host sysctls to the maintainer. Questions 1 and 5 are answered, both yes.

- Code: `spike/talos-docker/`, branch `talos-docker-spike`.
- Machine: Fedora 45, kernel 7.3.10, docker 29.10.2. Talos v1.15.0, Kubernetes v1.37.4.

## What the nodes change on the host

`fs.inotify.max_user_instances` was 256 before the first cluster (`/etc/sysctl.d/50-kde-inotify-survey-max_user_instances.conf` sets it) and 8192 after. A privileged container writes the sysctls that have no namespace straight to the host.

| Who writes      | Sysctl                                 | Value   | On this host                                                       |
| --------------- | -------------------------------------- | ------- | ------------------------------------------------------------------ |
| Talos           | `fs.inotify.max_user_instances`        | 8192    | changed by this spike, from 256                                    |
| Talos, kubelet  | `kernel.panic`, `vm.overcommit_memory` | 10, 1   | have these values now; not read before, so who set them is unknown |
| kubelet         | `kernel.panic_on_oops`                 | 1       | the same                                                           |
| Talos           | `fs.aio-max-nr`                        | 1048576 | had it already, from libvirt's file                                |
| Cilium, not run | `kernel.unprivileged_bpf_disabled`     | 1       | is 2; the kernel does not let 1 be changed again before a reboot   |
| Cilium, not run | `kernel.timer_migration`               | 0       | not read                                                           |

Sources: Talos v1.15.0 `kernel_param_defaults.go`, Kubernetes v1.37.4 `container_manager_linux.go` (`setupKernelTunables`), Cilium 1.20.6 `pkg/datapath/loader/base.go:300-304`. That Cilium's writes reach the host is a guess from the source, not seen.

To put the known one back: `sudo sysctl -w fs.inotify.max_user_instances=256`. A reboot puts all of them back.

## 1. Does the cluster come up with no CNI and no kube-proxy? Yes

`spike.sh render`, then `spike.sh up`. Both nodes registered, `NotReady` as expected without a CNI, about 80 s after the containers started (from log times and node ages, not a timed run).

```text
small-cp-1       NotReady   control-plane   v1.37.4   10.32.1.10   Talos (v1.15.0)
small-worker-1   NotReady   <none>          v1.37.4   10.32.1.11   Talos (v1.15.0)
```

- **Config:** `tofu/modules/talos-config`'s own output for `small`, secrets, addresses and names included, given as pre-made configs in `USERDATA`. The containers have the flags talosctl gives its own, and the fixture's two networks.
- **Refused:** only `forwardKubeDNSToHost: false` (`talosctl validate --mode container`: `forwardKubeDNSToHost must be enabled in container mode`). Set to true.
- **Ignored:** the link aliases `net0` and `net1`, so the links' MTU 1400 too: no `LinkAliasSpec` appears, though eth0 has the MAC. A guess: a veth has no permanent address, which the selector reads. Docker gives the addresses and the default route. Nothing was installed on a disk; `UnattendedInstallConfig` raised no error.
- **`talosctl cluster create docker` with the module's patches fails:** its generated config has etcd documents of its own, and the nodes refuse the module's beside them: `etcd config is already set in v1alpha1 config (.cluster.etcd)`. The command then waits without saying so.

## 5. Does Talos's firewall work? Yes

The platform's rules as rendered, no change. One port, two sources:

```text
from 10.32.1.1 to 10.32.1.11:10250 open               (kubelet-nodes admits 10.32.1.0/24)
from 10.33.1.1 to 10.33.1.11:10250 dropped (timeout)
from 10.33.1.1 to 10.33.1.10:50000 open               (apid admits 10.33.1.1 on a control plane)
from 10.33.1.1 to 10.33.1.11:50000 dropped (timeout)  (not on a worker)
```

`talosctl get nftableschain`: `ingress`, hook `input`, policy `drop`. Not tried: the firewall together with Cilium.

## 2 to 4, 6 to 8. Not run

They wait for a decision on the host's sysctls.
