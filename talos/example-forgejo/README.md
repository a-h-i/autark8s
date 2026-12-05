# Talos: example-forgejo

The `example-forgejo` cluster's own machine-config patches go in `patches/` here. [talos/README.md](../README.md) says how they apply. It has one, `patches/all/geneve-nodes.yaml`, which admits the Geneve packets of Cilium's direct server return from the node network ([direct-server-return.md](../../design/networking/direct-server-return.md)). The other folders are there to show where each kind goes.

| Folder                                     | Applies to                                               |
| ------------------------------------------ | -------------------------------------------------------- |
| `patches/all/`                             | Every node of the cluster.                               |
| `patches/controlplane/`, `patches/worker/` | Every node of that role.                                 |
| `patches/pools/<pool>/`                    | Every node of that node pool: `controlplane`, `workers`. |
| `patches/nodes/`                           | One VM each, in `<vm>.yaml`.                             |
