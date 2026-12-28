# Overview

**Your servers. Your cloud. Your rules.**

autark8s is an open-source platform for running production Kubernetes infrastructure on bare-metal servers you own or rent, without assembling an entire platform from scratch. Everything a host or a cluster runs is declared in one Git repository you control, with no cloud control plane and no management cluster sitting above your workloads.

## How a project works

You keep a single Git repository—your **project**—that declares your hosts, clusters, settings, and encrypted secrets. The **platform** arrives as signed, pinned releases: the `autark8s` CLI, Ansible host collection, OpenTofu modules, and a read-only Kubernetes OCI artifact ([A project and the platform](concepts/project-and-platform.md)).

- **Hosts** run minimal AlmaLinux 10 with LUKS-encrypted drives, nftables, libvirt/KVM, and Grafana Alloy, applied by Ansible.
- **Nodes** are [Talos Linux](concepts/talos-linux.md) VMs provisioned by OpenTofu—multiple isolated clusters can share one physical server, or one cluster can span servers over a private VLAN.
- **Clusters** reconcile from Git via [Flux](concepts/flux-and-the-three-layers.md), starting with Cilium (WireGuard encryption, default-deny network policies, L2 announcements and DSR), cert-manager, metrics, and Alloy, with optional capabilities switched on per cluster.
- **No lock-in:** every file in your project is plain input for standard tools (Ansible, OpenTofu, Talos, Flux, Kubernetes). Nothing needs a service of ours to keep running.

## Where to start

| If you want to                                                       | Go to                                                                  |
| -------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| Build your first cluster from an empty folder                        | [Quickstart](quickstart.md)                                            |
| Understand the files and folders in your project repo                | [Project](project/README.md)                                           |
| Switch on HTTPS, Postgres, observability, CI runners, or private CAs | [Capabilities](capabilities/README.md)                                 |
| Perform a day-2 task (new cluster, host, app, upgrade)               | [Runbooks](runbooks/README.md)                                         |
| Execute a shared step (install a host, upgrade Talos, add an admin)  | [Procedures](procedures/README.md)                                     |
| Diagnose a failing host, node, or cluster                            | [Troubleshooting](troubleshooting/README.md)                           |
| Look up a term used across the docs                                  | [Concepts](concepts/README.md)                                         |
| Check exact CLI flags or host playbook tasks                         | [CLI](cli/autark8s.md) and [Playbooks](reference/playbooks/install.md) |
| Read how a subsystem works and why it was built that way             | [Architecture](../design/README.md)                                    |

## Inspect without hardware

You don't need bare-metal servers to evaluate the model:

- Browse the [reference project](../examples/reference/README.md) to see four hosts and three clusters (`production`, `ci`, `observability`) declared end to end.
- Install the CLI from the [Quickstart](quickstart.md#1-start-a-project) and run `autark8s init` in an empty folder to inspect the generated project structure and offline checks (`autark8s check`).

## Join in

Do you run autark8s, or are you thinking about it? Come and say hello in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions). We'd love to hear how you run it: your servers, your clusters, and what you learned on the way. Questions and requests are just as welcome. Everyone can read along, so leave out secrets and snapshots.
