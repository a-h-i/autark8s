# Control plane

What runs on a cluster's control-plane node, how its memory is divided, and how big to make it. Every example cluster has one control-plane node, with 2 vCPUs and 6 GiB of memory (`examples/reference/topology/clusters/<cluster>.yaml`, pool `controlplane`).

## 1. The rules

| Rule                                                                                                                                                                                      | Enforced by                                                                                                                 |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| A cluster has at least one control-plane node                                                                                                                                             | The topology module, which fails the plan ([docs/project/topology.md](../docs/project/topology.md#rules-the-module-checks)) |
| Every node holds back memory for Talos and the kubelet, and evicts pods before its memory runs out: `systemReserved` 512Mi, `kubeReserved` 768Mi, `evictionHard` `memory.available` 300Mi | The kubelet config in `tofu/modules/talos-config/patches/common.yaml.tftpl`                                                 |
| The API server writes an audit log under this repo's policy                                                                                                                               | `KubeAuditPolicyConfig` in `tofu/modules/talos-config/patches/controlplane.yaml.tftpl`                                      |
| The cluster runs no kube-proxy: Cilium replaces it                                                                                                                                        | `KubeProxyConfig` in the same file, a setting Talos reads on control planes                                                 |
| A pod runs on a control plane only if it tolerates its taint                                                                                                                              | The taint Talos puts on control planes. No file here changes it                                                             |

## 2. What runs there

- **Talos's own services,** outside Kubernetes: `machined`, `apid`, `trustd`, `containerd` and the kubelet. **etcd** is a Talos service too, not a pod.
  - A control plane's system disk carries etcd. `autark8s cluster sync` names the control plane when a plan deletes or replaces that disk: the etcd member is lost and the command doesn't remove it, which can break quorum.
- **The control plane's static pods,** which Talos writes: `kube-apiserver`, `kube-controller-manager` and `kube-scheduler`.
  - `kube-apiserver` is most of the node's memory. It caches the objects the cluster watches, so it grows with the number of objects and CRDs, not with load.
  - It writes the audit log ([observability.md](observability/observability.md#9-the-kubernetes-audit-log)), which Alloy ships to Loki.
- **DaemonSets that run on every node:** the Cilium agent and Cilium's Envoy ([cni.md](networking/cni.md)), and the node Alloy.
  - Alloy tolerates every taint (`kubernetes/controllers/alloy/helmrelease-node.yaml`).
- **Deployments that tolerate the control-plane taint:** CoreDNS, and controllers whose charts allow it, such as the Cilium operator.
  - metrics-server tolerates it and prefers workers: it takes the second replica on the control plane only when the cluster has one schedulable worker (`controllers/metrics-server/helmrelease.yaml`).
- **Everything else stays off.** TopoLVM's node pods tolerate every taint but are pinned by hostname to the nodes with data disks (`<cluster>/controllers/generated/topolvm-nodes-patch.yaml`).
  - The public-address announcements skip control planes (`configs/lb-ipam/l2-policy.yaml`).

## 3. How its memory is divided

From the VM's `memory_mib`, in order:

1. **The kernel and Talos's base** take some before the node reports its capacity. Expect a couple of hundred MiB; this is an estimate, not a setting.
2. **The reservations,** the same on every node: 512Mi for Talos's services and etcd, 768Mi for the kubelet and container runtime, and the 300Mi eviction threshold. 1,580 MiB in all.
3. **What is left is allocatable:** what pods may use before the kubelet evicts some of them. Static pods count against it.

| VM memory | Allocatable, estimated |
| --------- | ---------------------- |
| 4 GiB     | about 2.3 GiB          |
| 6 GiB     | about 4.2 GiB          |
| 8 GiB     | about 6.2 GiB          |

`kubectl describe node <node>` shows the real figure.

## 4. What its memory goes to

- **`kube-apiserver` grows with the number of objects.** Every CRD and every object the controllers watch is held in its cache. A cluster with many CRDs, such as the Gateway, Cilium and cert-manager ones, needs more than a bare one.
- **Alloy grows with what its node produces:** the log streams it tails, the series it scrapes and, on a control plane, the audit log. Its request is 1 GiB (`helmrelease-node.yaml`).
- **The Cilium agent** requests 704Mi, and the operator 256Mi (`controllers/cilium/values.yaml`). The agent grows with the node's pods, policies and connections.
- **The controller manager, the scheduler, CoreDNS and Cilium's Envoy** are small beside these. The controller manager grows with the number of objects it reconciles.
- **CPU is small.** Pods on a control plane rarely use a fraction of a core; 2 vCPUs leave 1.5 allocatable after the 250m reservations of `systemReserved` and `kubeReserved`.

On a small cluster of this shape, expect the pods to use a few GiB in all, with `kube-apiserver` the largest share. That is an estimate to plan from. Measure your own: a cluster's peak depends on its objects.

## 5. How big to make it

- **Control planes on more hosts make the API name more available.** The name points at every host that runs a control plane, and each host's proxy passes a connection on to another host while its own control planes are down ([api-proxy.md](networking/api-proxy.md)). Control planes of several clusters can share a host. Inside the cluster, components reach the API through KubePrism, Talos's local load balancer on every node, which uses whichever control plane is up.
- **Start a control plane at 6 GiB and 2 vCPUs,** as the example clusters do. That leaves about 4.2 GiB allocatable.
  - The cost: 6 GiB of a host's memory is not available to workloads. `autark8s-host-capacity` shows what each host has left.
- **Grow it to 8 GiB,** as a rule of thumb, when the pods' peak gets within a quarter of allocatable, or when the cluster holds many objects. The quarter is a margin to act on, not a measured limit.
  - The cost: another 2 GiB per control plane.
- **Where to look:** the Nodes row of the Cluster capacity dashboard (`dashboards/clusters/capacity.json`) shows a node's memory used against its allocatable. `PodsEvicted` warns when a kubelet starts evicting ([alerting.md](observability/alerting.md#2-where-alerts-are-defined)); [docs/troubleshooting/pods-short-of-resources.md](../docs/troubleshooting/pods-short-of-resources.md) says what to check.
- **A control plane too small** evicts the pods that aren't static, those using the most above their request first. Alloy goes last, because it runs at `system-node-critical` priority, so the node's own metrics survive it. A starved `kube-apiserver` is worse: the cluster stops answering.
