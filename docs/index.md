# Overview

**Your servers. Your cloud. Your rules.**

autark8s is an open-source platform for running production Kubernetes infrastructure on bare-metal servers you own or rent, without assembling an entire platform from scratch. Everything a host or a cluster runs is declared in one Git repository you control, with no cloud control plane and no management cluster sitting above your workloads.

## How a project works

You keep a single Git repository—your **project**—that declares your hosts, clusters, settings, and encrypted secrets. The **platform** arrives as signed, pinned releases: the `autark8s` CLI, Ansible host collection, OpenTofu modules, and a read-only Kubernetes OCI artifact ([A project and the platform](concepts/project-and-platform.md)).

- **Hosts** run minimal AlmaLinux 10 with LUKS-encrypted drives, nftables, libvirt/KVM, and Grafana Alloy, applied by Ansible.
- **Nodes** are [Talos Linux](concepts/talos-linux.md) VMs provisioned by OpenTofu—multiple isolated clusters can share one physical server, or one cluster can span servers over a private VLAN.
- **Clusters** reconcile from Git via [Flux](concepts/flux-and-the-three-layers.md), starting with Cilium (WireGuard encryption, default-deny network policies, L2 announcements and DSR), cert-manager, metrics, and Alloy, with optional capabilities switched on per cluster.
- **Telemetry:** Alloy on hosts and clusters runs only once the project states an [observability ingest](concepts/the-observability-ingest.md).
- **No lock-in:** every file in your project is plain input for standard tools (Ansible, OpenTofu, Talos, Flux, Kubernetes). Nothing needs a service of ours to keep running.

## Where to start

| Section                 | What you can do                                                                                                                                                                                                         |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Get started             | Follow the [quickstart](quickstart.md), [try a cluster locally](runbooks/try-on-your-own-machine.md), or [run your first app](tutorials/your-app-runs.md).                                                              |
| Guides                  | [Set up a workstation](runbooks/set-up-a-workstation.md), [start with several servers](runbooks/start-with-several-servers.md), [add an app](runbooks/add-an-app.md), or [enable a capability](capabilities/README.md). |
| Operations              | Follow a [runbook](runbooks/README.md) for a task or a [procedure](procedures/README.md) for one step.                                                                                                                  |
| Troubleshooting         | [Diagnose a problem](troubleshooting/README.md) with a host, node, or cluster.                                                                                                                                          |
| Reference               | Look up [project files](project/README.md), [CLI commands](cli/autark8s.md), or [host playbooks](reference/playbooks/install.md).                                                                                       |
| Concepts & Architecture | [Look up a term](concepts/README.md) or [see how the platform works](../design/README.md).                                                                                                                              |

## Inspect without hardware

You don't need bare-metal servers to evaluate the model:

- Browse the [reference project](../examples/reference/README.md) to see four hosts and three clusters (`production`, `ci`, `observability`) declared end to end.
- Install the CLI from the [Quickstart](quickstart.md#1-start-a-project) and run `autark8s init` in an empty folder to inspect the generated project structure and offline checks (`autark8s check`).
