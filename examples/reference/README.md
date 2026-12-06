# The reference project

An example autark8s project: what an adopter's repository holds. It has three clusters, `ci`, `observability` and `production`, on three hosts.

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

## The example keys

This project ships with example keys, so that the checks and the examples work. They are nothing-up-my-sleeve values: nobody holds their private halves, and anyone can check that.

- **How they are made:** each public key is the SHA-256 hash of a published phrase and a label. No key pair was generated, so there is no private half to leak.
  - An age public key is any 32 bytes, so the recipient is the hash itself.
  - An Ed25519 SSH public key is a point on the curve, which about half of all 32-byte values are. A counter is appended to the label, and the first hash that is a point is the key.
- **How to check:** [`scripts/example-keys`](../../scripts/example-keys) holds the phrase and prints the keys: the example admin's age recipient and SSH key, and one age recipient per cluster name. They are the keys in `.sops.yaml` and under `admins` in `autark8s.yaml`.
- **The example secrets:** the encrypted files here are encrypted to these keys, with random or placeholder values. They show where each secret lives and what it is called, and nothing can read them.

A project made with `autark8s init` has none of them: it starts with your own keys ([Quickstart](../../docs/quickstart.md#2-add-yourself-as-an-admin)).
