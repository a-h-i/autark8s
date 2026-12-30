# Pods short of resources

A pod waits because no node has room for its requests (`PodNotScheduled`), a kubelet evicts pods to free memory, disk or process IDs (`PodsEvicted`), or a container is killed for using too much memory (`ContainerOOMKilled`). Run `eval "$(autark8s cluster kubeconfig <cluster>)"` first.

## Healthy

The Cluster capacity dashboard (`dashboards/clusters/capacity.json`), with `cluster` set and the time range covering the alert:

- **CPU and Memory:** requested stays under allocatable, with room for the next rollout's surge pods.
- **Nodes:** no node's requests are near its allocatable (orange at 75%, red at 90%), and memory used max stays under allocatable.
- **Workloads:** `Memory used of requested` is orange under 25% and red over 100%; compare `Memory used max` against the separate `Memory limit` column where one is set.

In the cluster:

```sh
kubectl describe nodes | grep -E '^Name:|Capacity:|Allocatable:|Pressure|Allocated resources|^  (cpu|memory)[: ]'
kubectl top nodes
kubectl get pods -A --field-selector=status.phase=Pending
kubectl get events -A --field-selector=reason=Evicted
```

- **Requests:** each node's requested CPU and memory stay under its allocatable, with room for the next rollout's surge pods.
- **Use:** `kubectl top nodes` shows memory in use under allocatable.
- No pod is `Pending` for more than a few seconds, outside `arc-runners` on `ci`, where runners wait for room by design.
- Every node's `MemoryPressure`, `DiskPressure` and `PIDPressure` are `False`.
- No `Evicted` events.

For one pod: `kubectl -n <namespace> describe pod <pod>`. Its events say why the scheduler can't place it (`Insufficient memory`, `Insufficient cpu`, or a node selector or taint nothing matches), and a container's `Last State` says `OOMKilled`.

## Causes seen

- **A control plane's pods outgrew its allocatable memory:** a small control-plane node has a few GiB of memory, of which pods may use only what is left after the system's reservations. When its pods use more, its kubelet evicts non-critical pods first, on `allocatableMemory.available`. Alloy runs at `system-node-critical` priority and is evicted last, so missing metrics mean Alloy itself was OOM-killed or eviction ran past lower-priority pods. `kubectl describe node <node>` shows `MemoryPressure` `True`, and `kubectl top node <node>` its memory over its allocatable.

## Likely causes

None of these has been confirmed; move one up to "Causes seen" when it is.

- **Requests that outgrew the cluster:** a new workload or more replicas, and every node's requests are near its allocatable. The way out is smaller requests (compare `kubectl top pod -A` with the pods' requests) or another node ([add-a-host-to-a-cluster.md](../runbooks/add-a-host-to-a-cluster.md)).
- **A volume pinned to a full node:** a TopoLVM claim ties its pod to one node, so the pod waits for that node even when others have room. The pod's events name the volume node affinity.
- **A memory limit set below what the container needs:** `ContainerOOMKilled` repeats for the same container, and `kubectl top pod` shows its memory at its limit.
