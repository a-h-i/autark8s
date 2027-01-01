# Secrets: SOPS and age

A project keeps its secrets in its own repository, encrypted. Each file's path decides who can decrypt it. [design/secrets.md](../../design/secrets.md) says why, and which file holds what.

## age keys

age is a small encryption tool. An age key has two halves:

- **The private key,** which decrypts. Keep it private and backed up.
- **The public key, or recipient,** which starts with `age1pq1` for a post-quantum hybrid ML-KEM-768 + X25519 key, or `age1` for a classic X25519 key. Anything encrypted to it, the private key opens.

A project has two kinds:

- **Each admin's,** at `~/.config/sops/age/keys.txt` (default on macOS is `~/Library/Application Support/sops/age/keys.txt`; when you put the key at `~/.config/sops/age/keys.txt`, macOS also needs `SOPS_AGE_KEY_FILE` set to it: [setting up a workstation](../runbooks/set-up-a-workstation.md)). An admin can decrypt every file. The pinned `age-keygen` creates post-quantum hybrid keys by default.
- **Each cluster's,** made by `autark8s cluster add`, which creates a post-quantum hybrid key. It decrypts that cluster's Kubernetes secrets and nothing else. Its private half is in the repo, encrypted to the admins, and the bootstrap gives it to the cluster's Flux.

Classic X25519 keys remain accepted. A secret is only as resistant to a future quantum computer as the weakest recipient key it is encrypted to, so every admin's key, and the cluster's for its Kubernetes secrets, must be post-quantum.

## SOPS and `.sops.yaml`

SOPS encrypts a file's values to a list of recipients, and leaves its keys readable.

- **`.sops.yaml`** holds the rules: which recipients a file is encrypted to, by its path. A cluster's Kubernetes secrets go to the admins and that cluster; `talos/`, `tofu/`, `ansible/`, `accounts/` and `dns/` to the admins only. A path no rule matches can't be encrypted.
- **The CLI writes it** from `autark8s.yaml`, when `autark8s admin add --age`, `autark8s admin remove` or `autark8s cluster add` changes the age keys, or you run `autark8s secret sync`. Never edit it by hand.
- **A new recipient** doesn't open the files already encrypted: `autark8s admin add --age` re-encrypts them ([adding an admin](../procedures/add-an-admin.md)), and `autark8s secret sync` re-encrypts any file whose recipients don't match `.sops.yaml`.
- **A removed recipient** may still know every value it could read. `autark8s admin remove` re-encrypts every file without it and with a new data key (`sops rotate`), so it can't read what is written later. Run again after an interruption, it finishes, and exits 1 because the admin is already gone. `autark8s secret sync --check` names every file still encrypted to a key its rule doesn't name. Change each value it could read where the value comes from.
- **A new secret** is made with `autark8s secret new`, which writes the file encrypted. A key is left empty for you to fill in, or, with `--generate`, gets a random value that is not printed. Fill in the empty ones with `sops edit`, never in an editor.

## Plain text only in memory

The tools that decrypt a secret to a file write it only under `autark8s/` in the runtime folder, which is in memory: `XDG_RUNTIME_DIR` on tmpfs on Linux; on macOS, a RAM disk, which `autark8s` makes when it needs one. A decrypted secret is then never written to a disk. `autark8s cluster runtime-folder <cluster>` prints a cluster's folder.

## Where to go next

- [design/secrets.md](../../design/secrets.md): the rules, where each secret lives, and what can't be recovered.
- [Setting up a workstation](../runbooks/set-up-a-workstation.md): your age key, and the folder in memory.
