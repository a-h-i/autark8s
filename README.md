# autark8s

**Your servers. Your cloud. Your rules.**

An open-source platform for running production Kubernetes infrastructure on hardware you control, without assembling an entire platform from scratch. Everything a host or a cluster runs is declared in one Git repository—from a server's encrypted disk layout to gateways, certificates, databases, and Grafana dashboards.

**Start here:** [autark8s.org](https://autark8s.org/) · [Docs overview](https://autark8s.org/docs/latest/) · [Quickstart](https://autark8s.org/docs/latest/quickstart/)

![One Git repository describes four hosts and three clusters. Each cluster is a set of Talos VMs: a cluster spans hosts, and a host carries several clusters.](design/assets/architecture-overview.svg)

The picture shows the [reference project](examples/reference/README.md) shipped in this repository: three clusters on four hosts.

The name joins _autarkeia_, Greek for self-sufficiency, with k8s; say it aw-TAR-kess.

## Why autark8s

Managed Kubernetes trades away your margins, data residency, and exit path. Building bare-metal Kubernetes yourself trades away months of platform engineering—and every upgrade after it. autark8s gives you the third option: an opinionated, tested platform you run on rented or owned bare-metal servers, with no cloud control plane and no management cluster sitting above your workloads.

![Four layers and their components. Host: AlmaLinux, libvirt and KVM, LVM and LUKS, nftables, Alloy, applied by Ansible. Node: Talos Linux and Kubernetes, applied by OpenTofu. Cluster services: Cilium, Envoy Gateway, cert-manager, external-dns, ADI bridge, TopoLVM, CloudNativePG, Alloy, OpenBao, external-secrets, applied by Flux. Apps: your workloads, the LGTM stack, Forgejo, CI runners, Zot registry, BuildKit, Radar, Valkey, applied by Flux.](design/assets/architecture-layers.svg)

## Evaluate without hardware

You don't need bare-metal servers to inspect or try autark8s:

- **Walk day-2 changes** on [autark8s.org](https://autark8s.org/) (generated directly from the `autark8s` CLI).
- **Browse a complete project** in [examples/reference/](examples/reference/README.md): hosts, clusters, vSwitches, Talos patches, and Flux layers.
- **Try the CLI locally:** run `autark8s init` in an empty folder to inspect the starter project layout and run `autark8s check` without a cluster or age key (after `mise trust && mise install` fetches the pinned tools).
- **Try a cluster on your own Linux machine:** follow [Trying autark8s on your own machine](https://autark8s.org/docs/latest/runbooks/try-on-your-own-machine/) to run the quickstart on a single `x86_64` workstation (Fedora, AlmaLinux 10, Debian 13, or Ubuntu 26.04; more than 32 GiB of RAM, 20 GiB of it free, and 30 GiB of free disk) with the [dev platform](https://autark8s.org/docs/latest/architecture/dev-platform/), which provides a local VM server, Git repository, S3 bucket, DNS, and a private CA.

## Principles

- **Self-sufficient.** Batteries included, without vendor lock-in or pay-gated features. No management cluster sits above your clusters.
- **Flexible topology, isolated clusters.** One host carries VMs of several clusters, and a cluster can span hosts. Clusters don't depend on each other, and don't see each other's internals.
- **Security first.** Sensible defaults such as encrypted drives, default-deny network policies, and WireGuard.
- **Observable on day one.** Hosts and clusters send their telemetry to an observability cluster, with default alerts and dashboards.
- **You state the facts; the rest follows.** Your hosts, clusters, and settings are files you write, checked by a strict schema. What follows from them is derived, and what changes a live system shows its dry run first ([the project model](https://autark8s.org/docs/latest/architecture/the-project-model/)).
- **The way out stays open.** A project is plain files for standard tools: Ansible, OpenTofu, Talos, Flux, and Kubernetes manifests. Nothing in it needs a service of ours to keep running.
- **Tested, and updated when you choose.** Tested statically, on VMs in CI, and on real servers. Each release documents its changes, and you decide when to take it.

## What autark8s decides, and what stays yours

autark8s is for people who want independence, so it must never become a tyrant.

| Kind of choice             | Examples                                                            | What autark8s does                                                                                  |
| -------------------------- | ------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| The platform's core        | Talos, Cilium, Flux, the repo's layout                              | Decides. There is one way, and it isn't made configurable.                                          |
| Defaults and good practice | Encrypted drives, network policies, alerts, dashboards              | Turns them on. Overridable, and `autark8s update` keeps your change when it brings a newer version. |
| Your autonomy              | Your identity provider, your object store, your servers, your names | Doesn't take away your choice. It speaks a standard, such as OpenID Connect or S3, not one vendor.  |

## FAQ

### Why VMs instead of nodes directly on the hosts

A host is usually bigger than one cluster's node. VMs let one host carry nodes of several clusters, each with its own cores, memory, and disks, and let a node be rebuilt or resized without reinstalling the host. The host stays a small, plain Linux system that runs no workloads.

### Is bare metal still faster when the nodes are VMs?

Yes. The gain comes from owning the hardware, not from skipping virtualization.

- **CPU:** no other tenant shares your cores. A VM is pinned to cores of its own, or floats over a shared pool with a weight. You decide how overcommitted a host is, if at all, how SMT siblings are used, and so what a vCPU really is for a node.
- **Storage:** a node's disks are volumes on the host's own NVMe or SSD drives, attached through virtio, with no network in the path. That is typically much faster than network-attached storage.

## Documentation

Read the versioned adopter documentation at **[autark8s.org/docs](https://autark8s.org/docs/latest/)** (where release tags and cross-links are rendered for each release):

- **[Quickstart](https://autark8s.org/docs/latest/quickstart/):** from an empty folder to a first cluster.
- **[Project](https://autark8s.org/docs/latest/project/):** how a project repository is structured and configured.
- **[Capabilities](https://autark8s.org/docs/latest/capabilities/):** optional features you can switch on per cluster.
- **[Runbooks](https://autark8s.org/docs/latest/runbooks/):** one per day-2 goal, such as adding a host, cluster, or app.
- **[Procedures](https://autark8s.org/docs/latest/procedures/):** steps several runbooks share, such as installing a host or upgrading Talos.
- **[Troubleshooting](https://autark8s.org/docs/latest/troubleshooting/):** what healthy looks like, how to check it, and the causes seen.
- **[Concepts](https://autark8s.org/docs/latest/concepts/):** terms the other pages use, explained briefly.
- **[CLI](https://autark8s.org/docs/latest/cli/autark8s/):** command reference for `autark8s` and its Hetzner auction watcher.
- **[Playbooks](https://autark8s.org/docs/latest/playbooks/install/):** reference pages for each host playbook.
- **[Architecture](https://autark8s.org/docs/latest/architecture/):** how each part works, and why.

## Join in

Do you run autark8s, or are you thinking about it? Come and say hello in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions). We'd love to hear how you run it: your servers, your clusters, and what you learned on the way. Questions and requests are just as welcome. Everyone can read along, so leave out secrets and snapshots.

## Contributing

- **[CONTRIBUTING.md](CONTRIBUTING.md):** how to work on autark8s, and where its guides are.
- **[Code of Conduct](CODE_OF_CONDUCT.md):** what everyone who takes part agrees to, and how to report a problem.
- **[SECURITY.md](SECURITY.md):** how to report a vulnerability.

## Licence

Copyright (c) 2026 the autark8s authors, listed in [AUTHORS](AUTHORS).

This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0. If a copy of the MPL was not distributed with this file, You can obtain one at <https://mozilla.org/MPL/2.0/>. The full text is in [LICENSE](LICENSE).

The logos under [design/assets/](design/assets/README.md) are trademarks of their owners and are not covered by this licence: each keeps its own terms, listed there.
