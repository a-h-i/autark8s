# Assets

The diagrams of this repo, and the logos of the projects it builds on.

- **The diagrams** are ours: `architecture-overview.svg` and `architecture-layers.svg`, used in the top-level [README](../../README.md).
- **Each project's logo** is in a folder named after the project, as its owner publishes it, with the licence file that came with it where there was one.

## The logos are not ours

Every logo here is a trademark of its owner. This repo uses one only to name the project it runs, and claims no endorsement by it. The repo's licence, MPL 2.0, covers none of them: each keeps the terms in the table.

**To add one:** take the file from the project's own brand page or repository, unchanged, with its licence file if it ships one, and add a row.

| Project              | File                               | From                                                                                                         | Terms                                                                                                                                                     |
| -------------------- | ---------------------------------- | ------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Alloy                | `alloy/logo.svg`                   | [grafana/alloy](https://github.com/grafana/alloy), `internal/web/ui/src/images/logo.svg`                     | [Grafana Labs' trademark policy](https://grafana.com/trademark-policy/)                                                                                   |
| AlmaLinux            | `almalinux/icon-circle.svg`        | [AlmaLinux/almalinux.org](https://github.com/AlmaLinux/almalinux.org/tree/master/static/branding)            | [Brand book](https://almalinux.org/branding/brand-book) and [trademark policy](https://almalinux.org/p/the-almalinux-os-trademark-usage-policy/)          |
| Ansible              | `ansible/community-mark-black.svg` | [ansible/logos](https://github.com/ansible/logos), `community-marks/`                                        | CC BY-SA 4.0, and `ansible/TRADEMARKS.md`                                                                                                                 |
| cert-manager         | `cert-manager/icon-color.svg`      | [cncf/artwork](https://github.com/cncf/artwork), `projects/cert-manager/`                                    | CC BY 4.0, logo © Jetstack Ltd. (`cert-manager/LICENSE`)                                                                                                  |
| Cilium               | `cilium/icon-color.svg`            | [cncf/artwork](https://github.com/cncf/artwork), `projects/cilium/`                                          | `cilium/LICENSE.md`                                                                                                                                       |
| CloudNativePG        | `cloudnativepg/icon-color.svg`     | [cncf/artwork](https://github.com/cncf/artwork), `projects/cloudnativepg/`                                   | `cloudnativepg/LICENSE.md`                                                                                                                                |
| Envoy                | `envoy/icon-color.svg`             | [cncf/artwork](https://github.com/cncf/artwork), `projects/envoy/`                                           | `envoy/LICENSE.md`                                                                                                                                        |
| external-dns         | `external-dns/logo.png`            | [kubernetes-sigs/external-dns](https://github.com/kubernetes-sigs/external-dns), `docs/img/external-dns.png` | The repository's licence, Apache 2.0; no terms of its own                                                                                                 |
| external-dns (96 px) | `external-dns/logo-96.png`         | `logo.png` scaled to 96 px for the diagram                                                                   | The same                                                                                                                                                  |
| Flux                 | `flux/icon-color.svg`              | [cncf/artwork](https://github.com/cncf/artwork), `projects/flux/`                                            | `flux/LICENSE.md`                                                                                                                                         |
| Forgejo              | `forgejo/logo.svg`                 | [forgejo/meta](https://codeberg.org/forgejo/meta/src/branch/readme/branding)                                 | CC BY-SA 4.0, logo by Caesar Schinas                                                                                                                      |
| Grafana              | `grafana/icon.svg`                 | [grafana/grafana](https://github.com/grafana/grafana), `public/img/grafana_icon.svg`                         | [Grafana Labs' trademark policy](https://grafana.com/trademark-policy/)                                                                                   |
| Kubernetes           | `kubernetes/logo.svg`              | [kubernetes/kubernetes](https://github.com/kubernetes/kubernetes/tree/master/logo)                           | Apache 2.0 or CC BY 4.0 (`kubernetes/LICENSE`), and its [usage guidelines](https://github.com/kubernetes/kubernetes/blob/master/logo/usage_guidelines.md) |
| libvirt              | `libvirt/logo-square.svg`          | [libvirt.org/logos](https://libvirt.org/logos/)                                                              | No terms stated with the logo                                                                                                                             |
| OpenTofu             | `opentofu/icon-color.svg`          | [cncf/artwork](https://github.com/cncf/artwork), `projects/opentofu/`                                        | `opentofu/LICENSE`                                                                                                                                        |
| Talos Linux          | `talos/logo.svg`                   | [siderolabs/docs](https://github.com/siderolabs/docs/tree/main/public/talos/v1.15/images)                    | No terms stated with the logo                                                                                                                             |
| TopoLVM              | `topolvm/logo.svg`                 | [topolvm/topolvm](https://github.com/topolvm/topolvm), `docs/img/TopoLVM_logo.svg`                           | The repository's licence, Apache 2.0; no terms of its own                                                                                                 |

The files from `cncf/artwork` come under the Linux Foundation's [trademark usage guidelines](https://www.linuxfoundation.org/legal/trademark-usage), which each `LICENSE.md` quotes.

## In the diagrams

The diagrams are generated by `scripts/diagrams/` (`mise run diagrams`). `architecture-layers.svg` embeds these logos at icon size, since an image on GitHub can't load another file. Two are not embedded as they are here: external-dns's is scaled down, and TopoLVM's shows its symbol without the name.
