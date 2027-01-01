# Concepts

Short explanations of the terms used across the documentation—both autark8s's own vocabulary and the underlying tools it builds on.

## Project and access

| Concept                                               | Summary                                                                           |
| ----------------------------------------------------- | --------------------------------------------------------------------------------- |
| [A project and the platform](project-and-platform.md) | What lives in your Git repository versus what arrives in pinned autark8s releases |
| [Admin and repo roles](admin-and-repo-roles.md)       | The two workstation roles (`repo` and `admin`) checked by `autark8s doctor`       |
| [Secrets: SOPS and age](secrets.md)                   | How secrets stay encrypted in Git and how file paths decide who can decrypt them  |

## Hosts and boot

| Concept                                                         | Summary                                                                             |
| --------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| [Hosts, clusters and nodes](hosts-clusters-and-nodes.md)        | Physical servers (hosts), Kubernetes clusters, and Talos VMs (nodes)                |
| [An encrypted root, and its unlock over SSH](encrypted-root.md) | LUKS encryption on host drives and unlocking hosts at boot                          |
| [A rescue system](rescue-system.md)                             | Network-booted Linux used by providers to install or recover a server               |
| [kexec: how the install starts its installer](kexec.md)         | Jumping straight into the AlmaLinux installer without USB sticks or provider images |
| [Consoles: a screen or a serial port](consoles.md)              | Hardware consoles vs. serial ports when watching a server boot                      |

## Clusters, networking, and telemetry

| Concept                                                   | Summary                                                                        |
| --------------------------------------------------------- | ------------------------------------------------------------------------------ |
| [Talos Linux](talos-linux.md)                             | Immutable, API-driven OS with no SSH running on every cluster node             |
| [etcd and quorum](etcd-and-quorum.md)                     | Where a cluster keeps its state, and how many control planes it can lose       |
| [An app's data](app-data.md)                              | Where an app's data lives, and what keeps it when a host or a cluster is lost  |
| [OpenTofu roots and state](opentofu-roots-and-state.md)   | Per-cluster OpenTofu roots and encrypted S3 remote state                       |
| [Flux and the three layers](flux-and-the-three-layers.md) | How Flux reconciles `controllers`, `configs`, and `apps` in dependency order   |
| [Networks](networks.md)                                   | The two networks of every node, and when a cluster needs a vSwitch             |
| [The observability ingest](the-observability-ingest.md)   | Where hosts send metrics and logs, and clusters send metrics, logs, and traces |
