# Outline

Status: approved 2026-12-25

- **Why:** an adopter can't upgrade a running cluster's Kubernetes. [#1287](https://github.com/a-h-i/autark8s/issues/1287): two high-severity advisories name v1.37.3, v1.37.4 fixes both, and an existing cluster stays where it is.
- **What changes:** an adopter changes `kubernetes_version` in `topology/clusters/<cluster>.yaml` and runs `autark8s cluster upgrade <cluster>`, which shows what it would do and then upgrades the cluster.
- **How we'll know:** a cluster on the dev platform goes from v1.37.3 to v1.37.4 that way. Looked at when iteration 1 is released.
- **Demo moment:** the dry run lists what the upgrade would change; the second run does it, and `kubectl get nodes` shows every node on the new version.
- **First version:** the dry run and the upgrade. No etcd snapshot and no verification after.
- **How it is built:** in small iterations, each proven live. Before v1.0, polish comes one iteration at a time; doing much at once costs more errors.
- **Deferred until after Kubernetes:** Talos upgrades, a Talos version per node pool, and a change that restarts VMs reaching a cluster one VM at a time (the rest of #527).
- **Not doing:** a `cluster sync` that upgrades.
- **Assuming:** live proofs run on the dev platform.
