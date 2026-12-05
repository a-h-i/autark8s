# Research

The vendor facts behind the design, one file per vendor or tool. A design page says what the repo does and why; these files say what the tools were found to do, each fact with its source, so a claim can be checked and re-checked when a version changes.

| File                                                         | Covers                                                                                                                                                                                                                                      |
| ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [hetzner.md](hetzner.md)                                     | Dedicated servers, installimage and LUKS, IP addressing, the vSwitch, the Robot API, and Object Storage                                                                                                                                     |
| [talos.md](talos.md)                                         | Talos 1.14: config documents and how a node gets its config, the firewall, policy routing, kube-apiserver settings, KubePrism, and nodes with two NICs                                                                                      |
| [opentofu-providers.md](opentofu-providers.md)               | The Talos, libvirt and sops providers, the S3 backend and its locking, and state encryption                                                                                                                                                 |
| [flux-operator.md](flux-operator.md)                         | ResourceSets and FluxInstance, SOPS with Flux, and image automation                                                                                                                                                                         |
| [host-storage.md](host-storage.md)                           | mdadm, cryptsetup, dracut and systemd on a host's drives and boot, for the `storage` role, including a root on md as Hetzner's installimage builds it, removing and replacing a mirrored drive, and what `lsblk` reads from udev's database |
| [host-install.md](host-install.md)                           | Anaconda and kickstart, starting the installer with kexec, SSH into it, what it leaves behind, UEFI boot entries, and QEMU's firmware (SeaBIOS and OVMF)                                                                                    |
| [initramfs.md](initramfs.md)                                 | What the kernel accepts as an initramfs: concatenated cpio archives and the 4-byte rule for an uncompressed one; and where the other notes cover what runs inside one                                                                       |
| [networkmanager.md](networkmanager.md)                       | Keyfiles, bridges, VLANs and checkpoints, for the `network` role                                                                                                                                                                            |
| [chimera.md](chimera.md)                                     | The Chimera Linux image and mise's tools on musl, for the BSD-userland job                                                                                                                                                                  |
| [cilium.md](cilium.md)                                       | Cilium on Talos, L2 announcements with two NICs, direct server return, WireGuard, network policy, and Cluster Mesh                                                                                                                          |
| [envoy-gateway.md](envoy-gateway.md)                         | The chart and CRDs, the proxy, Gateway addresses, basic auth, headers, and certificates                                                                                                                                                     |
| [external-dns.md](external-dns.md)                           | The Gateway API sources and their RBAC, domain filters, sync policy, and TXT ownership                                                                                                                                                      |
| [topolvm.md](topolvm.md)                                     | lvmd's volume groups and device classes, one lvmd per group of nodes, capacity and scheduling                                                                                                                                               |
| [cloudnative-pg.md](cloudnative-pg.md)                       | The operator chart, the Barman Cloud plugin, monitoring, and how a cluster is initialised                                                                                                                                                   |
| [radar.md](radar.md)                                         | The chart, OIDC sign-in, the service account's grants, and how it finds metrics                                                                                                                                                             |
| [alloy.md](alloy.md)                                         | Pipelines, buffering and retries, the chart as a DaemonSet, validation, scraping, rule sync, and the host install                                                                                                                           |
| [loki.md](loki.md)                                           | Deployment modes, retention, multi-tenancy, caches, the ingester WAL, and sizing                                                                                                                                                            |
| [mimir.md](mimir.md)                                         | The `mimir-distributed` chart, retention, tenant federation, caches, ingester durability, sizing, and the chart on S3-compatible storage                                                                                                    |
| [tempo.md](tempo.md)                                         | The charts and monolithic mode, retention, multi-tenant queries, ingester durability, sizing, and the chart on S3-compatible storage                                                                                                        |
| [grafana.md](grafana.md)                                     | The community chart, SQLite, configuration and secrets, Pod Security, Git Sync, data source provisioning, and multi-tenant queries                                                                                                          |
| [actions-runner-controller.md](actions-runner-controller.md) | Runner scale sets: charts and CRDs, the GitHub App, Docker-in-Docker mode, resources, scaling, and metrics                                                                                                                                  |
| [buildkit.md](buildkit.md)                                   | buildkitd on Kubernetes, the buildx remote driver, garbage collection, and registry mirrors                                                                                                                                                 |
| [zot.md](zot.md)                                             | Zot as a pull-through cache: the chart, sync, retention, access control, and Docker daemon mirrors                                                                                                                                          |

## Conventions

- **Each fact carries a marker** saying how it is known:
  - **V** means the fact was read in the cited source.
  - **V (code)** means that source is code.
  - **V: same page** means the source is the link given above it.
  - **V: observed on** a host, a cluster or a workstation means it was seen there, on the date given.
  - **V (as built)** means it was seen while building the setup the file describes.
  - **L** means it was tried on a workstation, with the tool or command named.
  - **I** means it is inference.
- **Each file gives the date and the version it was checked for.** A fact holds for that version. The version a file names can be older than the one the repo pins: check a fact again before relying on it after an upgrade.
- **A statement about this repo** (what it pins, sets or leaves unset) is a fact about the repo on the date given. A change that makes one wrong updates it in the same commit.
- **Prices** exclude VAT, and are the provider's on the date given.

## Adding a fact

- Put it in its vendor's file, with its source link and a marker.
- For a new vendor or tool, start a file and add a row to the table above.
- Date a section checked later than the file's own date.
