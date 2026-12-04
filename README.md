# autark8s

Kubernetes on hosts you run yourself, with everything a host or a cluster runs described in one Git repository.

![One Git repository describes three hosts and three clusters. Each cluster is a set of Talos VMs: a cluster spans hosts, and a host carries several clusters.](design/assets/architecture-overview.svg)

The picture shows the examples the repo ships: three clusters on three hosts.

The name joins *autarkeia*, the Greek word for self-sufficiency, with k8s. Say it "autarkes" (aw-TAR-kess), like the Greek for "self-sufficient".

## What it is

A starting point for running Kubernetes on rented or owned bare-metal servers, without a cloud provider's control plane. Each server is a libvirt host set up by Ansible; each cluster is a set of Talos VMs created by OpenTofu and run by Flux. It ships with three example clusters: `observability`, `ci`, and `example-forgejo`, which runs an app with a database of its own.

What a host and a cluster run, by layer, with the tool that applies each layer from Git:

![Four layers and their components. Host: AlmaLinux, libvirt and KVM, LVM and LUKS, nftables, Alloy, applied by Ansible. Node, a VM: Talos Linux and Kubernetes, applied by OpenTofu. Platform: Cilium, Envoy, cert-manager, external-dns, TopoLVM, CloudNativePG, Alloy, applied by Flux. Apps: your workloads, the LGTM stack, CI runners, Forgejo, applied by Flux.](design/assets/architecture-layers.svg)

The project was born to cut costs and dependence on cloud providers while staying a reliable and maintainable platform. Maximum performance wasn't the primary goal; the improvement is a bonus.

[Getting started](docs/getting-started.md) says how to turn a copy of this repo into your own.

## Design

- **Self-sufficient.** Everything needed to rebuild a host or a cluster is in this repo: its description, its configuration and its secrets, encrypted.
- **Hosts and clusters are described separately,** so one host can carry VMs from several clusters, and a cluster can span hosts.
- **One base, one overlay per cluster.** Clusters share what they have in common and never edit each other's folders.
- **Observable from the first day.** Hosts and clusters send their telemetry to the observability cluster; an alert lives next to what it watches.
- **Checked before it runs.** Tool versions are pinned, and the checks and tests run locally and in CI. They need internet access for what they download.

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

- **Hetzner first.** Some of it still assumes Hetzner: installing a server (the rescue system, `installimage` and the Robot API), the vSwitch rules, and helper scripts such as the auction watcher. The aim is to be provider-neutral, and PRs to that end are welcome.
- **AlmaLinux hosts.** The Ansible roles that set a host up assume AlmaLinux 10.
- **GitHub only.** Flux fetches the repository from GitHub over SSH with a read-only deploy key, and `scripts/known_hosts.github` holds GitHub's host keys. The CI runners are GitHub Actions runners. Another Git host needs its own host keys and URL, and another CI system its own runners.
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
