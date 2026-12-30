# Part 1: the mesh

**Outcome:** a cluster's nodes reach each other by their node addresses on machines that share no vSwitch.

**Tracked in:** [#134](https://github.com/a-h-i/autark8s/issues/134).

**Its place in the design:** [promise 1](../design.md#3-promise-1-the-mesh). The other parts rely on one thing only: a machine in the mesh carries the node addresses that are on it.

## What it touches

| Where                   | What changes                                                                                                      |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------- |
| The topology            | A cluster says its network is a mesh. Today the `topology` module refuses several hosts without a vSwitch         |
| A host's network        | For each such cluster a WireGuard interface with its own key and port, and routes to the nodes on other machines  |
| A host's firewall       | WireGuard's ports, from the cluster's other machines; forwarding between a cluster's bridge and its own mesh only |
| Cilium's values         | Nothing, if the test confirms it. Otherwise its tunnel mode, for clusters on a mesh                               |
| `autark8s cluster sync` | It says when a change of machines or nodes needs `host configure` on the others                                   |

## Iterations

1. **A cluster on two hosts (wave 1).** `host configure` and `cluster sync` bring up a cluster whose nodes are on two hosts without a vSwitch. A cluster on a vSwitch sees no difference.
2. **Its machines change (wave 2).** A machine joins, leaves or is gone for good, and a node moves to another host, while the cluster keeps serving.
3. **It can be run (wave 3).** A key can be replaced, a peer that is down shows up in the dashboards and alerts, and the docs cover what a machine must be able to reach.

## What it must not do

- **Imitate a switch.** Nothing above may depend on layer 2 between machines ([why](../decisions.md#a-routed-mesh-not-an-imitated-switch)).
- **Assume a peer is a hypervisor.** A bare-metal machine is a peer like any other.
