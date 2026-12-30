# Part 3: bare metal

**Outcome:** a machine that runs Talos itself is a node of a cluster, beside VMs or without them.

**Tracked in:** [#135](https://github.com/a-h-i/autark8s/issues/135).

**Its place in the design:** it keeps both promises with no host below it. The other parts rely on one thing only: it is a machine in the topology like any other.

## What it touches

| Where            | What changes                                                                                                                                                                                                                                                                        |
| ---------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The topology     | A host file says it runs Talos; a node on it has no sizes. Commands for hypervisors refuse such a machine and say why                                                                                                                                                               |
| Talos's config   | The mesh, the machine's own network, its disks. It has no way-out network: its default route is its own                                                                                                                                                                             |
| Talos's firewall | The machine is on the internet with no host before it: WireGuard is open, and on a control plane 6443 and 50000                                                                                                                                                                     |
| Cilium's values  | They name the VMs' network cards today, `enp+`; a machine has others, and its node address is on WireGuard. NodePorts answer on node addresses only (`nodePort.addresses`): Cilium takes a NodePort's traffic before Talos's firewall sees it, and here a card has a public address |
| The API name     | A bare-metal control plane answers for itself, with its own A record. The hosts' API proxies count it among the control planes they fall back on                                                                                                                                    |

## Iterations

1. **One worker (wave 1).** A machine with Talos installed by hand joins a cluster on a mesh as a worker, from its host file and the cluster file.
2. **Any role, and its end (wave 2).** A bare-metal control plane works, beside VMs and in a cluster with no hypervisor. A machine is upgraded, lost and replaced.
3. **From the first command (wave 3).** `autark8s` installs it from whatever Linux it runs ([#151](https://github.com/a-h-i/autark8s/issues/151)), its disks are encrypted without a TPM ([#154](https://github.com/a-h-i/autark8s/issues/154)), and its metrics arrive with no host Alloy ([#155](https://github.com/a-h-i/autark8s/issues/155)). This may become several iterations.

## What it must not do

- **Bring a second kind of cluster.** The same Kubernetes files run on VMs and on bare metal.
- **Lift the control-plane taint.**
