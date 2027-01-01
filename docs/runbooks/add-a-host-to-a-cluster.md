# Adding a host to a cluster

- **The goal:** an existing cluster has VMs on one more host.
- **Triggered by:** the cluster needs more capacity, which the Cluster capacity dashboard shows (`dashboards/clusters/capacity.json`; its hosts' room is on Host capacity, `dashboards/hosts/capacity.json`), or nodes on a second host.

Run every command from the repo root. `<cluster>` is the cluster and `<host>` the new host. If a result is not what a step says, stop: answer no when a command asks, don't push, and leave the cluster's VMs and volumes as they are. [Troubleshooting](../troubleshooting/README.md) lists its pages by what you see.

## 1. The host's description

[describe-a-host.md](../procedures/describe-a-host.md), every step: the first connection, the host file with its `storage` block, and the passphrase. At Hetzner, its section for Robot too.

- The `storage` block holds the volume groups the new VMs' disks go on. A data disk's `storage_pool` names one of them in step 3.
- Expected: `autark8s check --only topology-schema --only host-capacity` passes.

## 2. The vSwitch

At Hetzner, see the [Hetzner vSwitch guide](../procedures/hetzner-vswitch.md) for declaration and import.

A cluster with VMs on more than one host must be in a vSwitch file: `autark8s check`, `cluster sync` and the host commands refuse it otherwise, so this comes before step 3.

- **The cluster is already on a vSwitch:** nothing to do here. Step 5 connects the new host to it.
- **The cluster is on no vSwitch:** [put-a-cluster-on-a-vswitch.md](../procedures/put-a-cluster-on-a-vswitch.md), steps 1 and 2, in step 3's commit. Its step 4 moves the running VMs onto the vSwitch, in step 7 here.

## 3. The topology change

One commit, on `main`, not pushed until step 9: a push deploys the Kubernetes part before the new nodes exist.

1. `topology/clusters/<cluster>.yaml`: `hosts` gains `<host>`, and a pool gains the new nodes, each with `host: <host>` and an `ip_last_octet` unused in the cluster. A data disk's `storage_pool` is a volume group from the host's host file.
2. `autark8s cluster sync <cluster> --files-only` writes the files that follow from the topology. When a new node has a data disk, a new type of storage adds a class, and a new set of disk names adds an lvmd.
3. What the cluster's workloads need from the new nodes, such as a node selector or a replica count.
4. `mise run check`.
5. Commit.

## 4. The install

1. [install-a-host.md](../procedures/install-a-host.md), steps 1 to 4: a system to start from, the install, the unlock and the comparison.
2. **Update it:** [update-a-host.md](../procedures/update-a-host.md). The install brings only the base packages of its day, and the update's reboot costs nothing while the host runs no VMs.

## 5. The vSwitch connection

[put-a-cluster-on-a-vswitch.md](../procedures/put-a-cluster-on-a-vswitch.md), step 3. Connect the new host with your provider. At Hetzner, use the [Hetzner vSwitch guide](../procedures/hetzner-vswitch.md) to preview additions and removals, apply and verify readiness.

## 6. The setup

[install-a-host.md](../procedures/install-a-host.md), steps 5 and 6, the setup and the reboot. The setup builds the host's bridge for the cluster from step 3's topology, and its API proxy when the host runs a control plane. When it does, also run `autark8s host configure <other host> --apply` on each other host that runs one of the cluster's control planes: each lists the new host as a backup ([api-proxy.md](../../design/networking/api-proxy.md)). It needn't wait for step 5's `ready`: the bridge and its VLAN port are the host's own, and its check reads only the host.

## 7. The VMs

This is simplest with no [Kubernetes upgrade](../procedures/upgrade-kubernetes.md) open: every node runs the file's `kubernetes_version`. With one open, the sync below [upgrades first](../../design/kubernetes-upgrades.md#what-sync-does-with-a-version) where the nodes are a minor behind the file, and says so before it asks. Where it refuses or names another command, do what it says, then sync again. This was not run with an upgrade open.

1. **When step 2 put the cluster on a vSwitch:** [put-a-cluster-on-a-vswitch.md](../procedures/put-a-cluster-on-a-vswitch.md), step 4, every part of it. Its plan also creates the new VMs, as below.
2. **Otherwise:** `autark8s cluster sync <cluster> --verbose`. It shows OpenTofu's whole plan, then a short list, and asks: read the plan before you answer.

What the new VMs add to the plan:

- Each new VM gets its domain, its system and data volumes and its config ISO on the new host's provider, and a Talos machine. The new host also gets the cluster's way-out network, at the same address as on the other hosts, and the Talos ISO.
- `terraform_data.vms` changes in place: it records the VMs' IDs.
- **Answer no** if a volume is destroyed or replaced, or a VM is on another host's provider.
- The apply prints the new nodes' addresses in `node_ips`.

## 8. The nodes

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl wait node --all --for=condition=Ready --timeout=10m
kubectl -n kube-system rollout status ds/cilium
```

- Expected: every node `Ready`, the new ones among them, and Cilium on each.
- Pods on a new node reach the old ones once a workload runs there: a pod that starts and talks to anything resolves names through CoreDNS on another node, across the vSwitch.
- When it doesn't work: [cross-vswitch-connectivity.md](../troubleshooting/cross-vswitch-connectivity.md).

## 9. The push

1. Push step 3's commit. Flux applies it; `kubectl -n flux-system get kustomizations` shows every layer `True` at the pushed revision.
2. The sync:
   - `kubectl -n topolvm-system get pods`: one lvmd more for each new group, and a node plugin on each new node, all ready.
   - `kubectl get storageclass`: the new type's class.
   - The workloads that step 3 aimed at the new nodes run there: `kubectl get pods -A -o wide`.
3. `autark8s cluster sync <cluster>` ends with `<cluster> matches its topology: nothing changed`.
