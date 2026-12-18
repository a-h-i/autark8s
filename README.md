# autark8s

Kubernetes on hosts you run yourself, with everything a host or a cluster runs described in one Git repository.

![One Git repository describes four hosts and three clusters. Each cluster is a set of Talos VMs: a cluster spans hosts, and a host carries several clusters.](design/assets/architecture-overview.svg)

The picture shows the examples the repo ships: three clusters on four hosts.

The name joins _autarkeia_, the Greek word for self-sufficiency, with k8s. Say it "autarkes" (aw-TAR-kess), like the Greek for "self-sufficient".

## What it is

autark8s creates and maintains Kubernetes clusters across different servers and providers, declaratively: from a server's disk layout to API gateways and Grafana dashboards. Run your clusters on rented or owned bare-metal servers, without a cloud provider's control plane.

**Start here:** the [quickstart](docs/quickstart.md), from an empty folder to a first cluster.

![Four layers and their components. Host: AlmaLinux, libvirt and KVM, LVM and LUKS, nftables, Alloy, applied by Ansible. Node: Talos Linux and Kubernetes, applied by OpenTofu. Cluster services: Cilium, Envoy Gateway, cert-manager, external-dns, TopoLVM, CloudNativePG, Alloy, OpenBao, external-secrets, applied by Flux, with the supporting services listed beneath. Apps: your workloads, the LGTM stack, Forgejo, CI runners, Zot registry, BuildKit, Radar, Valkey, applied by Flux.](design/assets/architecture-layers.svg)

The project was born to cut costs and dependence on cloud providers while staying a reliable and maintainable platform. Maximum performance wasn't the primary goal; the improvement is a bonus.

## Principles

- **Self-sufficient.** Batteries included, without vendor lock-in or pay-gated features. No management cluster sits above your clusters.
- **Flexible topology, isolated clusters.** One host carries VMs of several clusters, and a cluster can span hosts. Clusters don't depend on each other, and don't see each other's internals.
- **Security first.** Sensible defaults such as encrypted drives, default-deny network policies and WireGuard.
- **Observable on day one.** Hosts and clusters send their telemetry to an observability cluster, with default alerts and dashboards.
- **You state the facts; the rest follows.** Your hosts, clusters and settings are files you write, checked by a strict schema. What follows from them is derived, and what changes a live system shows its dry run first ([the project model](design/the-project-model.md)).
- **The way out stays open.** A project is plain files for standard tools: Ansible, OpenTofu, Talos, Flux and Kubernetes manifests. Nothing in it needs a service of ours to keep running.
- **Tested, and updated when you choose.** Tested statically, on VMs in CI, and on real servers. Each release documents its changes, and you decide when to take it.
- **Not everything is flexible.** The core is tested deeply, so it is not made swappable: every swappable component would multiply what has to be tested.

## What autark8s decides, and what stays yours

autark8s is for people who want independence, so it must never become a tyrant.

| Kind of choice             | Examples                                                            | What autark8s does                                                                                  |
| -------------------------- | ------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| The platform's core        | Talos, Cilium, Flux, the repo's layout                              | Decides. There is one way, and it isn't made configurable.                                          |
| Defaults and good practice | Encrypted drives, network policies, alerts, dashboards              | Turns them on. Overridable, and `autark8s update` keeps your change when it brings a newer version. |
| Your autonomy              | Your identity provider, your object store, your servers, your names | Doesn't take away your choice. It speaks a standard, such as OpenID Connect or S3, not one vendor.  |

## FAQ

### Why VMs instead of nodes directly on the hosts

A host is usually bigger than one cluster's node. VMs let one host carry nodes of several clusters, each with its own cores, memory and disks, and let a node be rebuilt or resized without reinstalling the host. The host stays a small, plain Linux system that runs no workloads.

### Is bare metal still faster when the nodes are VMs?

Yes. The gain comes from owning the hardware, not from skipping virtualization.

- **CPU:** no other tenant shares your cores. A VM is pinned to cores of its own, or floats over a shared pool with a weight. You decide how overcommitted a host is, if at all, how SMT siblings are used, and so what a vCPU really is for a node.
- **Storage:** a node's disks are volumes on the host's own NVMe or SSD drives, attached through virtio, with no network in the path. That is typically much faster than network-attached storage.

## Operating it

- **[Runbooks](docs/runbooks/README.md):** one per goal, such as a new cluster or one more host in a cluster.
- **[Procedures](docs/procedures/README.md):** steps several runbooks share, such as installing a host.
- **[Troubleshooting](docs/troubleshooting/README.md):** what healthy looks like, how to check it, and the causes seen.
- **[Design](design/README.md):** how each part works, and why.

## Contributing

- **[CONTRIBUTING.md](CONTRIBUTING.md):** how to work on autark8s, and where its guides are. Coding agents start at [AGENTS.md](AGENTS.md).
- **[Code of Conduct](CODE_OF_CONDUCT.md):** what everyone who takes part agrees to, and how to report a problem.
- **[SECURITY.md](SECURITY.md):** how to report a vulnerability.

## Licence

Copyright (c) 2026 the autark8s authors, listed in [AUTHORS](AUTHORS).

This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0. If a copy of the MPL was not distributed with this file, You can obtain one at <https://mozilla.org/MPL/2.0/>. The full text is in [LICENSE](LICENSE).

The logos under [design/assets/](design/assets/README.md) are trademarks of their owners and are not covered by this licence: each keeps its own terms, listed there.
