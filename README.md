# autark8s

Kubernetes on servers you run yourself, with everything a server or a cluster runs described in one Git repository.

The name joins *autarkeia*, the Greek word for self-sufficiency, with k8s. Say it "autarkes" (aw-TAR-kess), like the Greek for "self-sufficient".

## What it is

A starting point for running Kubernetes on rented or owned bare-metal servers, without a cloud provider's control plane. Each server is a libvirt host set up by Ansible; each cluster is a set of Talos VMs created by OpenTofu and run by Flux. It ships with two example clusters, `observability` and `ci`.

The project was born to cut costs and dependence on cloud providers while staying a reliable and maintainable platform. Maximum performance wasn't the primary goal; the improvement is a bonus.

[Getting started](docs/getting-started.md) says how to turn a copy of this repo into your own.

## Design

- **Self-sufficient.** Everything needed to rebuild a server or a cluster is in this repo: its description, its configuration and its secrets, encrypted.
- **Git is the only way in.** A change is a commit, applied by Flux in a cluster and by Ansible on a server.
- **Servers and clusters are described separately,** so one server can carry VMs from several clusters, and a cluster can span servers.
- **One base, one overlay per cluster.** Clusters share what they have in common and never edit each other's folders.
- **Observable from the first day.** Hosts and clusters send their telemetry to the observability cluster; an alert lives next to what it watches.
- **Checked before it runs.** Tool versions are pinned, and the checks and tests run offline, locally and in CI.

### Why VMs instead of nodes directly on the servers

A server is usually bigger than one cluster's node. VMs let one server carry nodes of several clusters, each with its own cores, memory and disks, and let a node be rebuilt or resized without reinstalling the server. The host stays a small, plain Linux system that runs nothing but the VMs.

### Is bare metal still faster when the nodes are VMs?

Yes. The gain comes from owning the hardware, not from skipping virtualization.

- **CPU:** no other tenant shares your cores. A VM is pinned to cores of its own, or floats over a shared pool with a weight. You decide how overcommitted a server is, if at all, how SMT siblings are used, and so what a vCPU really is for a node.
- **Storage:** a node's disks are volumes on the server's own NVMe or SSD drives, attached through virtio, with no network in the path. That is typically much faster than network-attached storage.

## Conventions

- **Design:** [design/README.md](design/README.md) lists the design pages, and says what in them is a rule, a choice of ours, or a sample to replace.
- **Layout:** where each thing lives is in [design/layout.md](design/layout.md).
- **Secrets:** in the repo, encrypted with SOPS and age; a file's path decides who can decrypt it ([design/secrets.md](design/secrets.md)).
- **Labels:** Kubernetes' well-known keys first, our own only under `autark8s.org/` ([design/labelling-convention.md](design/labelling-convention.md)).

## Operating it

- **[Runbooks](docs/runbooks/README.md):** one per goal, such as a new cluster or one more server in a cluster.
- **[Procedures](docs/procedures/README.md):** steps several runbooks share, such as installing a server.
- **[Troubleshooting](docs/troubleshooting/README.md):** what healthy looks like, how to check it, and the causes seen.
- **[Image automation](docs/image-automation.md):** how to have a cluster deploy your own images as they are built.
- **[Writing them](docs/runbook-writing-guide.md):** what makes a runbook, a procedure and a troubleshooting page.

## Current limitations

- **Not run end to end.** Every part is here and checked offline, but the repo as published has not built a server and a cluster from start to finish. Examples ship for the parts that are yours to set (domain, provider, GitHub organisation, secrets).
- **Hetzner first.** Some of it still assumes Hetzner: installing a server (the rescue system, `installimage` and the Robot API), the vSwitch rules, and helper scripts such as the auction watcher. The aim is to be provider-neutral, and PRs to that end are welcome.
- **AlmaLinux hosts.** The Ansible roles that set a server up assume AlmaLinux 10.
- **GitHub only.** Flux fetches the repository from GitHub over SSH with a read-only deploy key, and `scripts/known_hosts.github` holds GitHub's host keys. The CI runners are GitHub Actions runners. Another Git host needs its own host keys and URL, and another CI system its own runners.
- **Nodes are always VMs.** Running a node directly on a server isn't supported yet.
- **Nothing reconciles the hosts.** Ansible sets a server up when someone runs it; there is no counterpart to Flux for hosts, and no settled design for one.

## Licence

Copyright (c) 2026 the autark8s authors, listed in [AUTHORS](AUTHORS).

This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0. If a copy of the MPL was not distributed with this file, You can obtain one at <https://mozilla.org/MPL/2.0/>. The full text is in [LICENSE](LICENSE).
