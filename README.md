# autark8s

Kubernetes on hosts you run yourself, with everything a host or a cluster runs described in one Git repository.

![One Git repository describes three hosts and three clusters. Each cluster is a set of Talos VMs: a cluster spans hosts, and a host carries several clusters.](design/assets/architecture-overview.svg)

The picture shows the examples the repo ships: three clusters on three hosts.

The name joins _autarkeia_, the Greek word for self-sufficiency, with k8s. Say it "autarkes" (aw-TAR-kess), like the Greek for "self-sufficient".

## What it is

autark8s creates and maintains Kubernetes clusters across different servers and providers. In a declarative way, from server disk layout to API gateways and Grafana dashboards. Run your clusters on rented or owned bare-metal servers, without a cloud provider's control plane.
[Getting started](docs/getting-started.md)

![Four layers and their components. Host: AlmaLinux, libvirt and KVM, LVM and LUKS, nftables, Alloy, applied by Ansible. Node: Talos Linux and Kubernetes, applied by OpenTofu. Cluster services: Cilium, Envoy, cert-manager, external-dns, TopoLVM, CloudNativePG, Alloy, applied by Flux. Apps: your workloads, the LGTM stack, CI runners, Forgejo, applied by Flux.](design/assets/architecture-layers.svg)

The project was born to cut costs and dependence on cloud providers while staying a reliable and maintainable platform. Maximum performance wasn't the primary goal; the improvement is a bonus.

## What you get

- **Flexible topology.** One host can carry VMs from several clusters, and a cluster can span hosts.
- **Cluster isolation.** Clusters don't depend on each other to function, nor do they see internals.
- **Open to extension.** Clusters share what they have in common, but can extend and override to fit their needs.
- **Observable on day one.** Hosts and clusters send their telemetry to the observability cluster, with sensible default alerts.
- **Adapts to your budget.** High-performance brand new servers? A patchwork of uneven second-hand servers? Either way, autark8s utilizes them to deliver production-grade clusters with deep observability and flexible layouts.
- **Automation first.** Reduced operational burden through playbooks and scripts that make daily operations and frequent tasks manageable and consistent.
- **Clear documentation.** Documented design, runbooks and procedures.
- **No steep learning curve.** Getting started guides, guided procedures for operations, no esoteric knowledge required.

## Principles

- **Self-sufficient.** Batteries included, without vendor lock-in or pay-gated features.
- **Security first.** Sensible defaults and practices such as encrypted drives, default-deny network policies, WireGuard.
- **Rigorous testing.** Everything tested, statically, on VMs, in CI and on real servers.
- **Updates you control.** New versions and migrations are tested, changes documented, you control when to update.
- **Not everything is flexible.** We test the core and base layers extensively, to have every component swappable is simply not maintainable at that level of rigor.
- **The way out stays open.** An autark8s project is plain files for standard tools: Ansible, OpenTofu, Talos, Flux and Kubernetes manifests. Nothing in it needs a service of ours to keep running, and no management cluster sits above your clusters.

## What autark8s decides, and what stays yours

autark8s is for people who want independence, so it must never become a tyrant.

| Kind of choice             | Examples                                                            | What autark8s does                                                                                  |
| -------------------------- | ------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| The platform's core        | Talos, Cilium, Flux, the repo's layout                              | Decides. There is one way, and it isn't made configurable.                                          |
| Defaults and good practice | Encrypted drives, network policies, alerts, dashboards              | Turns them on. Overridable, and `autark8s update` keeps your change when it brings a newer version. |
| Your autonomy              | Your identity provider, your object store, your servers, your names | Doesn't take away your choice. It speaks a standard, such as OpenID Connect or S3, not one vendor.  |

This is an early project, built in phases. Where the repo falls short of this today, [Current limitations](#current-limitations) says so.

## FAQ

### Why VMs instead of nodes directly on the hosts

A host is usually bigger than one cluster's node. VMs let one host carry nodes of several clusters, each with its own cores, memory and disks, and let a node be rebuilt or resized without reinstalling the host. The host stays a small, plain Linux system that runs no workloads.

### Is bare metal still faster when the nodes are VMs?

Yes. The gain comes from owning the hardware, not from skipping virtualization.

- **CPU:** no other tenant shares your cores. A VM is pinned to cores of its own, or floats over a shared pool with a weight. You decide how overcommitted a host is, if at all, how SMT siblings are used, and so what a vCPU really is for a node.
- **Storage:** a node's disks are volumes on the host's own NVMe or SSD drives, attached through virtio, with no network in the path. That is typically much faster than network-attached storage.

## Conventions

- **Design:** [design/README.md](design/README.md) lists the design pages, and says what in them is a rule, a choice of ours, or a sample to replace.
- **Research:** [design/research/](design/research/README.md) holds the vendor facts behind the design, each with its source.
- **Layout:** where each thing lives is in [design/layout.md](design/layout.md).
- **Secrets:** in the repo, encrypted with SOPS and age; a file's path decides who can decrypt it ([design/secrets.md](design/secrets.md)).
- **Labels:** Kubernetes' well-known keys first, our own only under `autark8s.org/` ([design/labelling-convention.md](design/labelling-convention.md)).

## Operating it

- **[Runbooks](docs/runbooks/README.md):** one per goal, such as a new cluster or one more host in a cluster.
- **[Procedures](docs/procedures/README.md):** steps several runbooks share, such as installing a host.
- **[Troubleshooting](docs/troubleshooting/README.md):** what healthy looks like, how to check it, and the causes seen.
- **[Image automation](docs/image-automation.md):** how to have a cluster deploy your own images as they are built.
- **[Writing them](docs/runbook-writing-guide.md):** what makes a runbook, a procedure and a troubleshooting page. Dashboards and tests have guides too: [dashboards](docs/dashboard-writing-guide.md), [tests](docs/test-writing-guide.md).
- **[AGENTS.md](AGENTS.md):** instructions for coding agents working in the repo.

## Current limitations

autark8s is a young project, with limited maintainers. As we grow this list will shrink.

- **AlmaLinux hosts.** The Ansible roles that set a host up assume AlmaLinux 10.
- **GitHub only.** Flux fetches the repository from GitHub over SSH with a read-only deploy key, and `scripts/known_hosts.github` holds GitHub's host keys. The CI runners are GitHub Actions runners. Another Git host needs its own host keys and URL, and another CI system its own runners.
- **Route 53 for DNS.** The shared bases for external-dns and for the certificate issuer name Route 53. Another DNS provider means changing those two bases.
- **Nodes are always VMs.** Running a node directly on a host isn't supported yet.
- **A cluster's API is reached through one host.** The API name points at the host of the cluster's first control plane, and that host forwards the Kubernetes and Talos ports to it ([why](design/networking/cni.md#4-public-addresses)). We are looking to improve this. Until then:
  - While that host is down, the API can't be reached from outside the cluster, even when other control planes run on other hosts. Workloads keep running.
  - Another control plane can probably still be reached through its own host, the same way the forward reaches the first one: [an untested procedure](docs/procedures/reach-the-api-through-another-host.md) has two ways to do it.
  - A host can forward for one cluster only, since every cluster uses the same two ports on the host's one address. The first control planes of two clusters therefore go on different hosts, and the topology module refuses a plan that puts them on one.
- **Nothing reconciles the hosts.** Ansible sets a host up when someone runs it; there is no counterpart to Flux for hosts, and no settled design for one.

## Licence

Copyright (c) 2026 the autark8s authors, listed in [AUTHORS](AUTHORS).

This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0. If a copy of the MPL was not distributed with this file, You can obtain one at <https://mozilla.org/MPL/2.0/>. The full text is in [LICENSE](LICENSE).

The logos under [design/assets/](design/assets/README.md) are trademarks of their owners and are not covered by this licence: each keeps its own terms, listed there.
