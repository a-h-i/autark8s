# Spike: the platform's Cilium, Flux and Talos's firewall on Talos nodes in docker

**Yes to all of it, on a GitHub `ubuntu-24.04` runner.** Talos nodes in rootful docker run `small`'s machine config, the platform's Cilium in default deny, Talos's firewall, and the controllers layer, Alloy included. Three settings had to change.

**It belongs on a runner or a VM, not on a workstation:** the nodes and Cilium write the host's own sysctls.

- Code: `spike/talos-docker/`, branch `talos-docker-spike`. Runs: [51930172648](https://github.com/a-h-i/autark8s/actions/runs/51930172648) (stopped by a bug in the script after question 2) and [51930744075](https://github.com/a-h-i/autark8s/actions/runs/51930744075), at `b567535a`, where every step passed. I ran the same commit a second time: every result was the same, with the layer Ready in 53 s.
- Runner: 4 CPUs, 16 GB, kernel 7.0.0-1018-aws, docker 28.0.4. Talos v1.15.0, Kubernetes v1.37.4, Cilium 1.20.6, Flux 2.10.2.
- The steps below are `spike.sh`'s. The workflow is gone from the branch's tip; it is in `b567535a`.

## What had to change

| Change                                                | Why                                     | Gives up                              |
| ----------------------------------------------------- | --------------------------------------- | ------------------------------------- |
| Talos: `forwardKubeDNSToHost: true`                   | Talos refuses `false` in a container    | the platform's own setting            |
| CoreDNS: forward to `9.9.9.9`, not `/etc/resolv.conf` | with the line above, outside names fail | the path CoreDNS takes on a real node |
| Cilium: `devices: eth+`, not `enp+`                   | docker names the NICs `eth0` and `eth1` | the NIC name of a real node           |

## 1. Does the cluster come up with no CNI and no kube-proxy? Yes

`spike.sh render`, `spike.sh up`. API server after 34 s, both nodes registered after 57 s, `NotReady` until Cilium runs.

- **Config:** `tofu/modules/talos-config`'s own output for `small`, with its secrets, names, addresses and both networks, given as pre-made configs in `USERDATA`. The containers have the flags talosctl gives its own.
- **Refused:** only `forwardKubeDNSToHost: false`: `forwardKubeDNSToHost must be enabled in container mode`.
- **Ignored:** the link aliases `net0` and `net1`, and with them the MTU of 1400. No alias appears though eth0 has the MAC. A guess: a veth has no permanent address, which the selector reads. Docker gives the addresses and routes. `UnattendedInstallConfig` raises no error and installs nothing.
- **`talosctl cluster create docker` with the module's patches fails:** its generated config has etcd documents of its own, which clash with the module's: `etcd config is already set in v1alpha1 config (.cluster.etcd)`. The command then waits for the nodes without saying so.

## 2. Does the platform's Cilium start? Yes, with `devices: eth+`

`spike.sh cilium_as_is`, then `spike.sh cilium`. Unchanged, the agent stops:

```text
unable to determine direct routing device. Use --direct-routing-device to specify it
```

With the one change, both agents were Ready 12 s later. **eBPF maps and programs load:**

```text
KubeProxyReplacement:   True   [eth0  10.32.1.11 (Direct Routing), eth1  10.33.1.11]
Routing:                Network: Native   Host: BPF
Masquerading:           BPF   [eth0, eth1]   10.128.0.0/9
Encryption:             Wireguard   [NodeEncryption: Enabled, cilium_wg0 (..., Peers: 1)]
eBPF programs: 214  maps: 179
```

The other values are the platform's: WireGuard strict mode, L2 announcements, Hubble. That they are set is shown; what strict mode drops and L2 announcements were not tested.

## 3. Services and pods? Yes, all eight ways

`spike.sh network`: from a pod on each node, to a Service and to a pod on each node.

```text
small-worker-1 -> 10.108.215.193:80    Service, backend on its own node     exit=0
small-cp-1     -> 10.104.43.199:80     Service, backend on its own node     exit=0
small-cp-1     -> 10.129.1.202:8080    pod on its other node                exit=0
small-worker-1 -> 10.129.0.161:8080    pod on its other node                exit=0
```

**DNS:** a cluster name resolves. An outside name fails until CoreDNS forwards past the node:

```text
ghcr.io:443   CoreDNS as it is          exit=1 DNS: lookup ghcr.io on 10.96.0.10:53: server misbehaving
ghcr.io:443   CoreDNS asks 9.9.9.9      exit=0
```

A guess at the cause: the node's resolver is a node address, which the platform's `coredns` policy (egress to `world` only) does not admit, or BPF masquerade breaks it, as the module's comment says. I did not separate the two.

## 4. Does default deny take effect? Yes

The platform's `policyEnforcementMode: always` and `kubernetes/configs/security`. The same connection, before and after a CiliumNetworkPolicy:

```text
small-worker-1 -> 10.129.1.202:8080    blocked, same node     exit=1 TIMEOUT
small-cp-1     -> 10.129.1.202:8080    blocked, other node    exit=1 TIMEOUT
spike/try-1:36354 <> spike/on-small-worker-1:8080 policy-verdict:none EGRESS DENIED (TCP Flags: SYN)
small-worker-1 -> 10.129.1.202:8080    allowed, same node     exit=0
small-cp-1     -> 10.129.1.202:8080    allowed, other node    exit=0
```

## 5. Does Talos's firewall work? Yes, beside Cilium too

`spike.sh firewall`, the module's rules unchanged. One port, two sources; only `10.32.1.0/24` is the node network:

```text
from 10.32.1.1 to 10.32.1.11:10250: open
from 10.33.1.1 to 10.33.1.11:10250: dropped (timeout)
from 10.33.1.1 to 10.33.1.10:50000: open               (apid's rule admits 10.33.1.1 on a control plane)
from 10.33.1.1 to 10.33.1.11:50000: dropped (timeout)  (not on a worker)
```

`talosctl get nftableschain` shows `ingress`, hook `input`, policy `drop`.

## 6. Does the controllers layer become Ready? Yes, in 65 s

`spike.sh layer`. Flux's source, kustomize and helm controllers from `flux install`, then the real `infra-controllers` Kustomization of `kubernetes/cluster`, with `wait: true`. Only its source differs: a registry container holds the tree the ArtifactGenerator would make.

```text
infra-controllers          True   Applied revision: no-alloy@sha256:50016ae0...
cert-manager, cilium, kube-state-metrics, kubelet-csr-approver, metrics-server, prometheus-operator-crds   True
```

No HelmRelease failed. The approver signed the control plane's serving certificate; I signed the worker's by hand earlier, to read its logs.

## 7. Does Alloy's DaemonSet start? Yes

`spike.sh alloy`, the layer as the fixture has it: `daemonset "alloy" successfully rolled out`, 2 of 2 pods `2/2 Running`, no restart. It reads the pods' logs and can't write, as the fixture's address does not exist (`lookup observability.infra.example.com: no such host`). Its two HelmReleases were still installing when the step ended, so whether the full layer becomes Ready was not seen.

## 8. Cost

| What                                                                                            | Value                                           |
| ----------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| The whole job, tools and tests included                                                         | 5 min 42 s                                      |
| Cluster start to the layer Ready, with 60 s spent on the unchanged Cilium and 66 s on the tests | 4 min 53 s                                      |
| Memory with the layer Ready (`docker stats`)                                                    | 1.5 GiB control plane, 0.95 GiB worker          |
| Peak (`memory.peak`, page cache included)                                                       | 3.6 GiB and 3.4 GiB, each node limited to 6 GiB |
| Images in the nodes, before Alloy                                                               | 566 MiB and 817 MiB                             |
| Received by the nodes, before Alloy                                                             | 703 MB and 989 MB                               |

The runner had 12.5 GB available with the layer Ready.

## What it writes on the host

`spike.sh sysctls`, on the runner, before and after:

| Who               | Sysctl                             | Before             | After                   |
| ----------------- | ---------------------------------- | ------------------ | ----------------------- |
| Talos             | `fs.inotify.max_user_instances`    | 1280               | 8192                    |
| Talos             | `fs.aio-max-nr`                    | 65536              | 1048576                 |
| Talos and kubelet | `kernel.panic`                     | 0 or -1, by runner | 10                      |
| Talos and kubelet | `vm.overcommit_memory`             | 0                  | 1                       |
| kubelet           | `kernel.panic_on_oops`             | 0                  | 1                       |
| Cilium            | `kernel.unprivileged_bpf_disabled` | 2                  | 1, fixed until a reboot |
| Cilium            | `kernel.timer_migration`           | 1                  | 0                       |

The values are measured; who writes each is from the sources (Talos `kernel_param_defaults.go`, Kubernetes `setupKernelTunables`, Cilium `pkg/datapath/loader/base.go`). The snapshot leaves out noisy keys and the per-interface network ones. The kernel also loads modules for them, such as `wireguard` and `xt_TPROXY`.

**This happened on the maintainer's workstation** before I saw it: my first two clusters there raised `fs.inotify.max_user_instances` from 256 to 8192. `kernel.panic`, `kernel.panic_on_oops` and `vm.overcommit_memory` have the values above there too, but I had not read them before. Cilium never ran there. I changed nothing back. `spike.sh up` now refuses to run outside CI.

## Where I left the brief

- Questions 2 to 8 ran on the runner, as the coordinator decided, not on this machine.
- Pre-made configs in plain `docker create`, not `talosctl cluster create docker`, for the reason in question 1.
- `flux install`, not the Flux Operator and FluxInstance the bootstrap uses.

## Not tried

- `infra-configs` and `apps`; only the security policies of `configs` were applied.
- A LoadBalancer address, Gateway API traffic, storage, and an upgrade or reboot of a node.
- More than one control plane, and a Talos config change on a running node.
- Podman as root, and GitHub's arm64 runners.

## What I would do next

1. **Build the test on this,** for Cilium settings, network policies and the firewall, as a CI job. Keep it off workstations with the same guard as `spike.sh up`.
2. **Keep the VM tests** for what a container leaves out: disks and installs, link config and MTU, host DNS as the platform sets it, upgrades and reboots.
3. **Settle the DNS cause first.** If only the policy is in the way, a test-only policy for the node's resolver would replace the CoreDNS change.
4. **For issue #1466,** Alloy's DaemonSet starting here means its config and policies may be testable the same way, with a stand-in for the ingest address. A guess until tried.
