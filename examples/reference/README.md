# The reference project

An example autark8s project: what an adopter's repository holds. It has three clusters, `ci`, `observability` and `production`, on four hosts.

A project holds only what is its own. The platform's parts (the Kubernetes bases, the OpenTofu modules, the Ansible roles, the scripts) are not copied into it: it refers to them.

## Layout

```
reference/
├── autark8s.yaml                the project's settings
├── mise.toml                    the tool pins and the autark8s tools
├── .mise/autark8s.toml          the platform-managed tool pins written by `autark8s update`
├── .mise/conf.d/                autark8s-completion.toml: Tab completion written by `autark8s update`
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
    ├── settings/                the settings every cluster shares: sign-in, the repo's URLs, and generated/ (the ingest)
    └── <cluster>/
        ├── kustomization.yaml   what Flux applies first for this cluster
        ├── cluster-vars.yaml    generated from the topology
        ├── lb-pools.yaml        generated from the topology
        ├── <cluster>.autark8s.yaml   the platform for this cluster
        ├── controllers/         the controllers this cluster runs: its list, values and secrets
        ├── configs/             their configuration
        └── apps/                the apps it runs
```

A folder that holds `autark8s.yaml` is a project's root. Every path above is relative to it. Keep adopter-created dashboards under `dashboards/project/`; `autark8s update` only manages known platform dashboard paths. Grafana syncs the repository's `dashboards/` tree ([Project dashboards](../../docs/project/dashboards.md)).

## The production cluster's secrets

`production` runs Forgejo with its database (`kubernetes/production/apps/forgejo/db-postgres/`), OpenBao, and a Valkey of the project's own (`kubernetes/production/apps/valkey/`), in Forgejo's namespace `forgejo`. Secrets made in the cluster, entered by a person or written by an operator live in OpenBao, never in git. Apps read them through external-secrets: each app namespace has a `SecretStore` named `openbao` that reaches only its own `secret/<namespace>/` path.

| Kind                | Example                                                                                                                      | How it gets there                                                                                                 |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| Generated           | Valkey's password; Forgejo's admin password, `INTERNAL_TOKEN` and `SECRET_KEY`; each at its own path under `secret/forgejo/` | A `Password` generator, a `PushSecret` that writes it once (`IfNotExists`), and an `ExternalSecret` the app reads |
| Entered by a person | Forgejo's OpenID Connect client secret, at `secret/forgejo/oidc`                                                             | An admin writes it once; an `ExternalSecret` reads it                                                             |
| From an operator    | Forgejo's database credentials, at `secret/forgejo/db`                                                                       | A `PushSecret` copies CloudNativePG's `db-postgres-app`; an `ExternalSecret` gives Forgejo `forgejo-db`           |

- **A generated value never changes.** Its `PushSecret` writes only when the path has no value, and no `ExternalSecret` generates one. It exists only in OpenBao, so OpenBao's snapshots are its backup.
- **A new database password reaches Forgejo when its pod restarts,** up to about 20 minutes after CloudNativePG changes it: the `PushSecret` and the `ExternalSecret` each refresh every 10 minutes.
- **Valkey and Forgejo both read Valkey's password** from `secret/forgejo/valkey-auth`, through the namespace's one store: Valkey for its config, Forgejo for its connection strings.
- **SOPS keeps what must exist before OpenBao:** its access certificate at the KMS, its OpenID Connect client secret and its snapshot bucket's credential, in `kubernetes/production/controllers/openbao/`, and the database backup bucket's credential.

### Before the first start

- **The KMS key and its access certificate.** OpenBao unseals through OVHcloud KMS, over KMIP at `eu-west-par.okms.ovh.net:5696`. Create both by hand, in the OVHcloud Control Panel or its API, before OpenBao first starts:
  1. In the KMS domain in `eu-west-par`, create an access certificate for OpenBao. Save its certificate and private key into `openbao-kmip.sops.yaml` (`client.crt`, `client.key`); the private key can't be downloaded again.
  2. Create a symmetric AES-256 key in the same domain and make sure it is active. Its id is `KMIP_KEY_ID` in `kubernetes/production/controllers/openbao/cluster.yaml`.
  3. The key outlives the cluster: OpenBao's snapshots are sealed with it.
- **The OpenID Connect clients.** The provider in `kubernetes/settings/operator-oidc-vars.yaml` needs a client for OpenBao (`OPENBAO_OIDC_CLIENT_ID`) and one for Forgejo (`FORGEJO_OIDC_CLIENT_ID`).
  - OpenBao's client allows the callbacks `http://localhost:8250/oidc/callback` and `http://localhost:8200/ui/vault/auth/oidc/oidc/callback`.
  - Forgejo's client allows `https://git.apps.example.com/user/oauth2/oidc/callback`.

### Rebuilding the cluster

Restore OpenBao before any app starts. An app that starts first takes values the new OpenBao has just generated, and Forgejo writes its `SECRET_KEY` into its config for good, so its restored database can't be decrypted.

1. Before the rebuild, commit this to `kubernetes/production/kustomization.yaml`, so Flux creates the `apps` Kustomization already suspended:

   ```yaml
   patches:
     # Rebuild only: the apps layer starts suspended, until OpenBao is restored.
     - target:
         group: kustomize.toolkit.fluxcd.io
         kind: Kustomization
         name: autark8s
       patch: |
         - op: add
           path: /spec/patches
           value:
             - target:
                 kind: Kustomization
                 name: apps
               patch: |
                 - { op: add, path: /spec/suspend, value: true }
   ```

2. Rebuild the cluster, then restore OpenBao's latest snapshot ([restore-openbao.md](../../docs/procedures/restore-openbao.md)).
3. Revert the commit. Flux then applies `apps` without `suspend`. Don't `flux resume` instead: the next reconcile would suspend it again.

If an app started before the restore anyway, delete Forgejo's `/data/gitea/conf/app.ini`, or recreate its volume, after the restore, so Forgejo writes the restored keys.

### The one manual step

Forgejo starts once its client secret is in OpenBao. An admin signs in to OpenBao and writes it:

```sh
kubectl -n openbao port-forward svc/openbao-active 8200
BAO_ADDR=http://127.0.0.1:8200 bao login -method=oidc role=admin
BAO_ADDR=http://127.0.0.1:8200 bao kv put secret/forgejo/oidc client-secret=<Forgejo's client secret>
```

## The example keys

This project ships with example keys, so that the checks and the examples work. They are nothing-up-my-sleeve values: nobody holds their private halves, and anyone can check that.

- **How they are made:** each public key is the SHA-256 hash of a published phrase and a label. No key pair was generated, so there is no private half to leak.
  - An age public key is any 32 bytes, so the recipient is the hash itself.
  - An Ed25519 SSH public key is a point on the curve, which about half of all 32-byte values are. A counter is appended to the label, and the first hash that is a point is the key.
- **How to check:** [`scripts/example-keys`](../../scripts/example-keys) holds the phrase and prints the keys: the example admin's age recipient and SSH key, and one age recipient per cluster name. They are the keys in `.sops.yaml` and under `admins` in `autark8s.yaml`.
- **The example secrets:** the encrypted files here are encrypted to these keys, with random or placeholder values. They show where each secret lives and what it is called, and nothing can read them.

A project made with `autark8s init` has none of them: it starts with your own keys ([Quickstart](../../docs/quickstart.md#1-start-a-project)).
