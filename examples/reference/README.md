# The reference project

An example autark8s project: what an adopter's repository holds. It has three clusters, `ci`, `observability` and `example-forgejo`, on three hosts.

A project holds only what is its own. The platform's parts (the Kubernetes bases, the OpenTofu modules, the Ansible roles, the scripts) are not copied into it: it refers to them.

## Layout

```
reference/
├── autark8s.yaml                the project's settings
├── mise.toml                    the tool pins and the autark8s tools
├── .sops.yaml                   who can decrypt what
├── accounts/                    provider credentials, encrypted
├── topology/
│   ├── hosts/                   one file per host
│   ├── clusters/                one file per cluster
│   └── vswitches/
├── ansible/
│   ├── requirements.yml         the collections, pinned
│   ├── files/admins.pub         the admins' public keys
│   └── inventory/
│       ├── group_vars/          what every host shares, encrypted
│       └── host_vars/           one encrypted file per host
├── talos/
│   ├── oidc.yaml                the API servers' sign-in
│   └── <cluster>/               the cluster's secrets and its own machine config patches
├── tofu/
│   └── clusters/<cluster>/      the cluster's root: the modules it calls, its DNS, its providers, its state's secrets
└── kubernetes/
    ├── settings/                the settings every cluster shares: DNS, sign-in, the repo's URLs
    └── <cluster>/
        ├── kustomization.yaml   what Flux applies first for this cluster
        ├── cluster-vars.yaml    generated from the topology
        ├── lb-pools.yaml        generated from the topology
        ├── <cluster>.autark8s.yaml   the platform for this cluster
        ├── controllers/         the controllers this cluster runs: its list, values and secrets
        ├── configs/             their configuration
        └── apps/                the apps it runs
```

A folder that holds `autark8s.yaml` is a project's root. Every path above is relative to it.

## What is where today

The files of these three clusters are still at the repository's root, in the folders the platform's own sources share with them: `topology/`, `accounts/`, `ansible/inventory/`, `talos/`, `tofu/clusters/` and the per-cluster folders under `kubernetes/`. This folder holds the layout they move into.
