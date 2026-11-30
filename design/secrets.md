# Secrets

How secrets work in this repo: who can decrypt what, and where each secret lives. Every secret is in the repo, encrypted with SOPS and age. A file's path decides who can decrypt it. On the machine that runs the scripts, decrypted values only ever land on tmpfs.

## 1. Two kinds of age key

- **Admin keys:** one per person, at `~/.config/sops/age/keys.txt`.
  - An admin can decrypt every file.
  - They're listed under `x-admins` in `.sops.yaml`.
- **Cluster keys:** one per cluster, listed under `x-cluster-keys` in `.sops.yaml`.
  - A cluster's key decrypts that cluster's Kubernetes secrets, and nothing else.
  - Its private half is in the repo, in `talos/<cluster>/bootstrap.sops.yaml`, encrypted to admins only, so the cluster can be rebuilt.
  - So a cluster can read its own manifests' secrets, but never another cluster's, and never an admins-only secret.

## 2. Who can decrypt what: `.sops.yaml`

- **Recipients by name.** `x-admins` and `x-cluster-keys` are top-level keys that SOPS ignores. They exist so the rules can refer to recipients through YAML anchors, such as `*example-admin`.
- **A cluster's Kubernetes secrets** (`kubernetes/infrastructure/{controllers,configs}/<cluster>/`, `kubernetes/apps/<cluster>/`) are encrypted to the admins plus that cluster's key.
  - Only `data` and `stringData` are encrypted (`encrypted_regex: ^(data|stringData)$`).
  - `apiVersion`, `kind` and `metadata` stay readable, so the object can be found and checked without a key.
- **`talos/`, `tofu/`, `ansible/` and `accounts/`** are encrypted to admins only, and encrypted whole.
- **There's no catch-all rule.** `sops encrypt` fails for a file anywhere else, because no rule matches.
- **The first rule that matches wins.** Rules use an unanchored `path_regex`, so relative and absolute paths both match.

## 3. Where a secret lives

- **Beside what reads it.** A secret that one tool owns sits in that tool's folder: a cluster's Kubernetes secrets in its `kubernetes/` folders, and the Talos, OpenTofu and Ansible secrets in theirs.
- **`accounts/<service>.sops.yaml`** holds the credentials of an outside account that several tools or people use: a provider's API user, a registrar login, a mailbox the admins share.
  - One file per account, named after the service and, where a provider has several kinds of login, the one it is: `hetzner-robot`, not `hetzner`.
  - It isn't a place for a secret that one tool owns.
- **A secret's file is named `<name>.sops.yaml`.** SOPS keeps key names in plain text, so `yq 'del(.sops) | keys' <file>` shows what a file holds without decrypting it.

## 4. The example keys

The keys the repo ships with are examples, and nothing-up-my-sleeve values: nobody holds their private halves, and anyone can check that.

- **How they are made.** Each public key is the SHA-256 hash of a published phrase and a label. No keypair was generated. The private half would be the discrete logarithm of a hash output, which nobody can compute.
  - An age public key is any 32 bytes, so the recipient is the hash itself.
  - An Ed25519 SSH public key is a point on the curve, which about half of all 32-byte values are. A counter is appended to the label, and the first hash that is a point is the key.
- **How to check.** `scripts/example-keys` holds the phrase and prints the keys: the example admin's age recipient and SSH key, and one age recipient per cluster name. They are the keys in `.sops.yaml` and `ansible/files/admins.pub`, and the script tests compare them.
- **What follows.** A secret encrypted to them can't be decrypted by anyone, and the SSH key lets nobody in. A copy of the repo that still has them is locked out, not exposed. The encrypted files the repo ships with are encrypted to them, with random or placeholder values: they show where each secret lives and what it is called, and nothing reads them.

[Getting started](../docs/getting-started.md) says how to replace them with your own.

## 5. Adding or changing a secret by hand

- **A new secret:** `scripts/secret-skeleton` creates the file at the path its reader expects, already encrypted, with the keys you name and empty values. Then fill them in with `sops edit <file>`. The value is never on disk in plain text.
  - A Kubernetes Secret: `scripts/secret-skeleton --secret <namespace>/<name> kubernetes/apps/<cluster>/<app>/<file>.sops.yaml <key>...`. `--type` sets its type, such as `kubernetes.io/dockerconfigjson` with the key `.dockerconfigjson`.
  - Any other file: `scripts/secret-skeleton <path> <key>...`, with the keys at the top level.
  - SOPS picks the recipients from the path. Until every key has a value, the `sops-encrypted` check fails on the file, so an unfilled secret can't be pushed.
- **An existing secret:** `sops edit <file>`, which decrypts it into an editor and encrypts it again on save. Never open the file in an editor and add a key yourself: the new value would be plain text.
- **A value that isn't secret** can stay readable in an encrypted file: SOPS doesn't encrypt a key that ends in `_unencrypted`, such as `alloy_ingest_url_unencrypted`. The file's integrity check still covers it, so it too is changed with `sops edit`.
- **Never commit a plain-text secret.** Three checks in `scripts/check` look for one:
  - `sops-encrypted`: every `*.sops.yaml` file has SOPS's integrity check, and every value SOPS should have encrypted is encrypted. It catches a value added with an editor.
  - `sops-placement`: no encrypted file sits under a `base/` or under `kubernetes/clusters/`, where no cluster's key applies.
  - `gitleaks`: no secret anywhere else, by gitleaks' default rules. It skips `*.sops.yaml`, which `sops-encrypted` covers.

## 6. The servers' secrets

| File | Holds | Read by |
|---|---|---|
| `ansible/inventory/host_vars/<server>.sops.yaml` | `luks_passphrase`, random, one per server | The install and storage roles, and `scripts/unlock` |
| `ansible/inventory/group_vars/hosts.sops.yaml` | `alloy_ingest_url_unencrypted` and `alloy_ingest_password`, one for all servers | The alloy role |
| `accounts/hetzner-robot.sops.yaml` | `username` and `password` of the Robot webservice user | `scripts/robot` |

- **`scripts/host-luks-init`** gives every server that has no `luks_passphrase` a random one (`openssl rand -hex 64`), and never replaces one.
- A server's passphrase can't be recovered once its file is lost: the file in git, encrypted to the admins, is the only copy.
- An admin writes the other two files by hand.

## 7. A cluster's secrets

| File | Holds | Read by |
|---|---|---|
| `talos/<cluster>/bootstrap.sops.yaml` | `cluster_age_key` and `cluster_age_recipient`: the cluster's age key; `flux_deploy_key` and `flux_deploy_key_pub_unencrypted`: the deploy key Flux fetches this repo with, and its public half, readable | `scripts/cluster-bootstrap`, which turns them into the cluster's `sops-age` and `flux-system` secrets; otherwise kept so the cluster can be rebuilt |
| `talos/<cluster>/secrets.sops.yaml` | Talos's secrets bundle (`talosctl gen secrets`): the cluster ID and secret, the bootstrap token, the secretbox key that encrypts Secrets in etcd, the trustd token, the CAs for etcd, Kubernetes, the aggregator and the Talos API, and the service-account signing key | The `cluster` module (`tofu/modules/cluster`), through the `sops` provider, which renders the machine configs and bootstraps the cluster from it; `scripts/kubernetes-ca`, which reads only the Kubernetes CA's certificate, `certs.k8s.crt` |
| `kubernetes/infrastructure/controllers/<cluster>/alloy/alloy-ingest.sops.yaml` | The Secret `alloy-ingest` (`username`, `password`) of a cluster that writes to the observability cluster's ingest: the cluster's name, which the ingest takes as the tenant, and a random password. Encrypted to the admins and that cluster's key | The cluster's Alloy, as environment variables; the ingest holds the same pair |
| `kubernetes/infrastructure/controllers/<cluster>/external-dns-aws.sops.yaml` and `kubernetes/infrastructure/configs/<cluster>/cert-manager-route53.sops.yaml` | The Secrets `external-dns-aws` and `cert-manager-route53` of a cluster that runs the Gateway (`access_key_id`, `secret_access_key`): the keys of two IAM users, each allowed only the Route 53 actions its controller needs. Encrypted to the admins and that cluster's key. The examples hold AWS's documented example keys | external-dns, as environment variables; cert-manager's ClusterIssuer `letsencrypt-dns01`, in its DNS-01 solver |
| `kubernetes/apps/observability/lgtm/observability-s3.sops.yaml` | The store's access key ID and secret key, for Mimir, Loki and Tempo. The shipped file is an example encrypted to the example keys. Written by hand | The LGTM stack |
| `kubernetes/apps/observability/lgtm/ingest-htpasswd.sops.yaml` | The password hashes of the users `ci` and `hosts` of the ingest | The ingest's listener |
| `kubernetes/apps/observability/lgtm/grafana-oidc.sops.yaml` | Grafana's client secret at the OpenID Connect provider | Grafana |
| `kubernetes/apps/observability/lgtm/alertmanager-slack.sops.yaml` | One Slack webhook URL per tenant | Alertmanager |
| `kubernetes/apps/observability/lgtm/alertmanager-dead-mans-switch.sops.yaml` | The URL the Watchdog alert pings | Alertmanager |
| `kubernetes/apps/observability/radar/radar-oidc.sops.yaml` | Radar's client secret at the OpenID Connect provider. Written by hand | Radar |
| `kubernetes/apps/ci/arc-runners/arc-github-app.sops.yaml` | The Secret `arc-github-app`: the GitHub App's ID, its installation's ID and its private key (`github_app_id`, `github_app_installation_id`, `github_app_private_key`). The shipped file is an example encrypted to the example keys. Written by hand | The ARC listeners and runner scale sets, to register runners and take jobs |
| `kubernetes/apps/ci/zot/zot-sync-credentials.sops.yaml` | The Secret `zot-sync-credentials`: a Docker Hub user and access token in Zot's `credentials.json`, which lifts Docker Hub's anonymous pull limit. The shipped file is an example encrypted to the example keys. Written by hand | Zot's sync of Docker Hub |
| `talos/<cluster>/kubernetes-ca.crt` | The Kubernetes CA's certificate. Public, so it isn't encrypted | Anyone who needs to trust the cluster's API server |
| `tofu/clusters/<cluster>/state.sops.yaml` | `passphrase`: random, encrypts the cluster's OpenTofu state and plans. **A lost passphrase loses the state** | `scripts/tofu`, for every run |
| `tofu/clusters/<cluster>/backend.sops.yaml` | `access_key_id` and `secret_access_key`: the S3 credentials of the state bucket. Written by hand. Optional: `scripts/tofu` skips a missing file | `scripts/tofu`, which exports them as `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` |
| `tofu/clusters/<cluster>/dns.sops.yaml` | `access_key_id` and `secret_access_key`: the Route 53 credentials of the root's `dns.tf`. Written by hand | `dns.tf`, through the sops provider |

Once per cluster, in this order:

1. **`scripts/cluster-key-init <cluster>`** creates the cluster's age key on tmpfs and stores both halves in `bootstrap.sops.yaml`. It prints the recipient, which you put under `x-cluster-keys` in `.sops.yaml` in place of the example key, and the cluster's creation rules use it.
2. **`scripts/deploy-key-init <cluster>`** creates an ed25519 key pair on tmpfs and stores the private key as `flux_deploy_key` in the same file, and the public key as `flux_deploy_key_pub_unencrypted`. It prints the public key: add it to your GitHub repository as a read-only deploy key named `flux-<cluster>`. It needs `cluster-key-init` first, refuses to replace a key, and only admins can decrypt the private key: the file's rule in `.sops.yaml` is the admins-only one for `talos/`, so it needs no rule of its own. SOPS leaves a key that ends in `_unencrypted` readable, and the file's integrity check still covers it. The Git host is GitHub: the host keys in `scripts/known_hosts.github` are GitHub's.
3. **`scripts/talos-secrets-init <cluster>`** runs `talosctl gen secrets` for the Talos contract that `talos_version` in `topology/clusters/<cluster>.yaml` names, and stores the bundle in `secrets.sops.yaml`. It also writes the Kubernetes CA's certificate to `kubernetes-ca.crt`. Commit both.

Then, once per cluster, **`scripts/tofu-state-init <cluster>`** writes `tofu/clusters/<cluster>/state.sops.yaml` with a random passphrase (`openssl rand -base64 24`), encrypted to the admins. It refuses to replace the file: the state can't be read without its passphrase. The plain text goes to `sops` on its standard input, never to a file.

**State and plans are encrypted before they leave the machine.** `scripts/tofu <cluster> <tofu args>` decrypts the passphrase and builds OpenTofu's `TF_ENCRYPTION`: a pbkdf2 key and AES-GCM, with `enforced = true` for both state and plans. It then unsets the passphrase and runs `tofu` in `tofu/clusters/<cluster>/`, with the S3 credentials from `backend.sops.yaml` when the file exists.

- `enforced` makes OpenTofu refuse to write state or a plan unencrypted, so the bucket holds only ciphertext.
- This matters: the `sops_file` data source stores the decrypted Talos secrets bundle in state.
- Without the wrapper, `tofu state list` fails with "This state file is encrypted".
- Commands that evaluate the configuration also get a 2-hour Talos client certificate from `scripts/talosconfig` and a build folder under `runtime_dir`.

**`scripts/kubernetes-ca <cluster>`** writes `kubernetes-ca.crt` again from the bundle, after a CA rotation. It decrypts only the certificate.

**In the cluster,** `scripts/cluster-bootstrap` (after `scripts/tofu <cluster> apply`) decrypts `flux_deploy_key` and `cluster_age_key` into the cluster's folder on tmpfs and applies two Secrets in `flux-system` server-side, so their values never reach a command line or an annotation:
- **`flux-system`** holds `identity` (the deploy key) and `known_hosts` (`scripts/known_hosts.github`). The FluxInstance's `pullSecret` names it.
- **`sops-age`** holds `age.agekey`, the cluster's age key. Every layer Kustomization's `decryption.secretRef` names it, so Flux can decrypt the cluster's secrets and nothing else.
- Neither is in git in plain text, and Flux doesn't manage them: a rebuilt cluster gets them again from the bootstrap.

The init scripts share the same safeguards:

- They refuse to replace an existing secret.
- Plaintext exists only on tmpfs, and is deleted on exit.
- The encrypted file is written to a temp file, then moved into place, so a failure never leaves half a file.
- `--filename-override` applies the creation rule for the file's final path, even though the input sits on tmpfs.
- They all encrypt to whatever recipients `.sops.yaml` holds. With the example admin key still there, nobody can decrypt the result: [replace the example keys](../docs/getting-started.md) first.

## 8. Where decrypted values may live: `runtime_dir`

- `runtime_dir <cluster>` in `scripts/lib.sh` refuses to run unless `$XDG_RUNTIME_DIR` is in memory: on tmpfs on Linux, on a RAM disk on macOS. It then creates `$XDG_RUNTIME_DIR/autark8s/<cluster>/` with mode 0700. Where the scripts and this file say tmpfs, they mean that folder, on either.
- Every script that decrypts to a file writes there, and nowhere else. Mode 0700 keeps other users out, and tmpfs keeps it off the disk.
- `/run/user/<uid>` is a per-user tmpfs, which systemd removes when the user's last session ends. Nothing reaches the disk, as long as swap is in RAM. Fedora's default zram swap is.
- **macOS has no tmpfs.** `scripts/ramdisk` makes a RAM disk without root (`diskutil image attach --noMount ram://`, erased as HFS+ `autark8s-runtime`, at `/Volumes/autark8s-runtime` with mode 0700), and `XDG_RUNTIME_DIR` points at it. `runtime_dir` accepts a folder only on a device that `hdiutil info` lists with a `ram://` image path. How it differs from Linux:
  - The disk lasts until `diskutil eject /Volumes/autark8s-runtime` or a reboot, not until the user's last session ends. Eject it when you're done.
  - Its pages can reach swap, which macOS always encrypts on disk, where Fedora's zram keeps swap in RAM.

## 9. Adding an admin

1. The new admin creates an age key: `age-keygen -o ~/.config/sops/age/keys.txt`, and sends the public key (`age1…`) to an existing admin. The public key isn't a secret.
2. The existing admin adds it to `x-admins` in `.sops.yaml`, with its own anchor, in alphabetical order by person.
3. They add the new alias to every cluster's Kubernetes rule. A YAML anchor can't append to a list, so each rule lists the admins one by one.
4. They re-encrypt every file to the new list, from the repo root:

   ```
   git ls-files -z '*.sops.yaml' ':!:.sops.yaml' | xargs -0 -n1 sops updatekeys -y
   ```

   - `sops updatekeys` takes one file at a time. `-z` and `-0` separate the paths with NUL bytes, so a space in a path doesn't split it.
   - It covers only files git tracks. Run `sops updatekeys -y <path>` on any untracked one.
5. The new admin's SSH public key goes into `ansible/files/admins.pub`, one line per admin.
