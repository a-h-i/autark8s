# Secrets

How secrets work in this repo: who can decrypt what, and where each secret lives. Every secret is in the repo, encrypted with SOPS and age. A file's path decides who can decrypt it.

## 1. Two kinds of age key

- **Admin keys:** one per person, at `~/.config/sops/age/keys.txt`.
  - An admin can decrypt every file.
  - They're listed under `x-admins` in `.sops.yaml`.
- **Cluster keys:** one per cluster, listed under `x-cluster-keys` in `.sops.yaml`.
  - A cluster's key decrypts that cluster's Kubernetes secrets, and nothing else.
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
- **What follows.** A secret encrypted to them can't be decrypted by anyone, and the SSH key lets nobody in. A copy of the repo that still has them is locked out, not exposed.

[Getting started](../docs/getting-started.md) says how to replace them with your own.

## 5. Adding or changing a secret by hand

- **A new secret:** write the file at the path its reader expects, then `sops encrypt --in-place <file>`. SOPS picks the recipients from the path.
- **An existing secret:** `sops edit <file>`, which decrypts it into an editor and encrypts it again on save. Never open the file in an editor and add a key yourself: the new value would be plain text.
- **Never commit a plain-text secret.** The `gitleaks` check in `scripts/check` looks for one by gitleaks' default rules.

## 6. Adding an admin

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
