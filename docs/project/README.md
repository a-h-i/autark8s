# Project

Your project is the Git repository `autark8s init` creates. It holds everything specific to your infrastructure—hosts, clusters, settings, apps, dashboards, and encrypted secrets—while the platform itself arrives by pinned release ([A project and the platform](../concepts/project-and-platform.md)).

## Layout

```text
my-infra/
├── autark8s.yaml         # Project settings: repo, DNS, defaults, admins, clusters
├── mise.toml             # Pinned CLI version and your own tools
├── .mise/autark8s.toml   # The release's tool versions (written by autark8s update)
├── .mise/conf.d/         # autark8s-completion.toml: Tab completion (written by autark8s update)
├── .sops.yaml            # Generated encryption rules (never edit by hand)
├── topology/             # Hosts, clusters, node pools, disks, and vSwitches
├── dns/                  # Encrypted DNS provider credentials
├── ansible/              # Ansible requirements and encrypted host secrets
├── talos/                # OIDC config and per-cluster Talos patches & secrets
├── tofu/                 # Thin OpenTofu roots (one per cluster, plus your own)
├── dashboards/           # Platform and project Grafana dashboards (synced by Grafana)
└── kubernetes/           # Per-cluster Flux layers, cluster settings, and your apps
```

## What you edit vs. what autark8s derives

- **You write** `autark8s.yaml`, `topology/`, `talos/oidc.yaml`, Talos patches, your app manifests, `dashboards/project/`, and secrets (via `autark8s secret new` and `sops edit`).
- **`autark8s` derives** `.sops.yaml`, `kubernetes/settings/` generated vars, `kubernetes/<cluster>/{cluster-vars,lb-pools}.yaml`, and `kubernetes/<cluster>/{controllers,configs}/generated/` from those facts. Never edit generated files by hand; run `autark8s cluster sync <cluster> --files-only` or `autark8s secret sync` after changing the inputs, and `autark8s check` verifies nothing drifted.
- **The platform artifact** (`kubernetes/autark8s/` inside Flux) is read-only and fetched at the release tag pinned in your project.

## Reference pages

| Page                                                  | What it covers                                                                                                                          |
| ----------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| [Project settings (`autark8s.yaml`)](settings.md)     | Top-level settings: default DNS resolvers, certificate issuers, observability ingest, private CA roots, Git repo, default state backend |
| [Topology (`topology/`)](topology.md)                 | Declaring hosts, hardware, storage layouts, clusters, node pools, VMs, and vSwitches                                                    |
| [DNS (`dns/`)](dns.md)                                | Configuring ADI DNS providers, zones, writer grants, and per-cluster records and certificates                                           |
| [Hosts (`ansible/`)](hosts.md)                        | Managing bare-metal hosts: install, unlock, pull, configure, update, reboot, and wipe                                                   |
| [OpenTofu (`tofu/clusters/`)](opentofu.md)            | Cluster OpenTofu roots, encrypted remote state, and credentials                                                                         |
| [Your own OpenTofu roots](your-own-opentofu-roots.md) | Running custom roots alongside clusters with `autark8s tofu`                                                                            |
| [Talos (`talos/`)](talos.md)                          | OIDC API sign-in, per-cluster Talos config patches, and applying changes to running clusters                                            |
| [Kubernetes (`kubernetes/`)](kubernetes.md)           | Flux layers, switching on platform components, overriding defaults, and upgrading releases                                              |
| [Dashboards (`dashboards/`)](dashboards.md)           | Dashboard ownership, release updates, and Grafana Git Sync                                                                              |
| [Git hooks and GitHub Actions](git-hooks-and-ci.md)   | Optional pre-push checks, pre-commit formatting, and a sample GitHub Actions workflow                                                   |
| [What autark8s reaches outside](outbound-access.md)   | The outgoing connections of clusters, hosts and your machine, for a firewall or a proxy                                                 |
