# Talos: ci

The `ci` cluster's own machine-config patches go in `patches/` here. [talos/README.md](../README.md) says how they apply. It has none: the folders are there to show where each kind goes.

| Folder                                     | Applies to                                                           |
| ------------------------------------------ | -------------------------------------------------------------------- |
| `patches/all/`                             | Every node of the cluster.                                           |
| `patches/controlplane/`, `patches/worker/` | Every node of that role.                                             |
| `patches/pools/<pool>/`                    | Every node of that node pool: `controlplane`, `services`, `runners`. |
| `patches/nodes/`                           | One VM each, in `<vm>.yaml`.                                         |
