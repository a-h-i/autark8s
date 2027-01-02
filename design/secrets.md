# Secrets

Every secret the platform itself needs is in the repo, encrypted with SOPS and age. A file's path decides who can decrypt it.

- **Why in the repo:** a cluster can be rebuilt from the repo and one admin's key, with no secret store to run first, and nothing extra to maintain. It suits the secrets a cluster starts from and the ones a third party hands you.
- **The cost:** a secret changes by a commit, nothing rotates on its own, and every admin can decrypt everything.
- **It doesn't exclude a secret store.** An app whose secrets should be generated, rotated or kept out of git can use one. The platform offers OpenBao as an optional part ([openbao.md](openbao.md)) and needs none; the store's own first secrets still start here.

The keys and the encrypted files the repo ships with are examples that nobody can decrypt. [The reference project's README](../examples/reference/README.md#the-example-keys) says what they are.

## 1. The rules

| Rule                                                                                                     | Enforced by                                                                                                                                                                 |
| -------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Every `*.sops.yaml` file is encrypted, and so is every value in it that SOPS should have encrypted       | The `sops-encrypted` check                                                                                                                                                  |
| No encrypted file sits in the platform's own folders under `kubernetes/`, where no cluster's key applies | The `sops-placement` check                                                                                                                                                  |
| No secret is in any other file                                                                           | The `gitleaks` check, which skips `*.sops.yaml` encrypted files but scans `.sops.yaml`; it also catches post-quantum age private keys (`AGE-SECRET-KEY-PQ-`)                |
| A decrypted value lives only in memory, under `autark8s/` in the runtime folder, with mode 0700          | `cli/internal/runtimedir`, which every command that decrypts to a file goes through. It refuses a folder that isn't on tmpfs or a RAM disk, and makes the RAM disk on macOS |
| A script never replaces a secret that exists                                                             | Each script that creates one                                                                                                                                                |

[Setting up a workstation](../docs/runbooks/set-up-a-workstation.md) says how a machine gets a folder in memory.

A project's cluster has a folder of its own, so two projects with a cluster of the same name never share a file:

```text
<runtime folder>/autark8s/<project-name>/<path-hash>/<cluster>/
<runtime folder>/autark8s/<project-name>/<path-hash>/project.txt
```

- **`<path-hash>` tells projects apart:** the first 16 hexadecimal digits of the SHA-256 of the project folder's path, links resolved. So two checkouts of one repository have two folders, and a link pointed at another project does not carry the first one's.
- **`<project-name>` is there to be read,** and tells nothing apart: the last part of the path, kept to ASCII letters, digits, `.`, `_` and `-`, and to 64 bytes. A project has no name of its own.
- **`project.txt` holds the whole path,** since the name gives only its last part.
- **`cluster kubeconfig --oidc` has the same levels** under `${XDG_CONFIG_HOME:-~/.config}/autark8s/`. Its file holds no secret, and does not expire.
- **What this accepts:** a project that is moved gets a new folder. One made again at the same path gets the old one. On macOS, one path typed in two cases may give two. Two paths with the same name and the same 16 digits would share a folder: that does not happen by accident, and `project.txt` is replaced without being compared.
- **Rejected:** the path escaped into one name (the OpenTofu module's shell command loses a `\`, and a deep path passes 255 bytes); the path as nested folders (a `:`, a comma, a space or a `;` breaks `kubectl`, Helm or that command); the hash alone, which nobody can read.

`autark8s cluster runtime-folder <cluster>` prints a cluster's folder, and makes it when it is missing, so no page and no script spells the path.

- **Why a command:** it needs no age key, and it doesn't depend on what `TALOSCONFIG` is in that shell. A path taken from `TALOSCONFIG` puts a snapshot on disk when that is a person's own `~/.talos/config`.
- **It has no `--oidc`:** that folder is on disk, and must not be offered for a snapshot.

**A failed `cluster kubeconfig` or `cluster talosconfig` prints its usual line with `/dev/null` as the path,** a mistyped flag included. Outside a pod, `eval` or `export` then leaves `kubectl` or `talosctl` on no cluster, not on the one the shell had.

- **What this accepts:**
  - A script that checks only for empty output takes `/dev/null` for a path.
  - `export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"` and `eval "$(autark8s cluster kubeconfig <cluster>)"` return exit status 0 on failure even under `set -e`, so a script that needs the exit code must capture the output before `export` or `eval` (or check that the file is non-empty).
  - Outside a pod, `kubectl` with `KUBECONFIG=/dev/null` falls back to `http://localhost:8080`; in a pod it uses the pod's service account, so it reaches that cluster.
  - `talosctl` with `TALOSCONFIG=/dev/null` fails immediately with EOF.
  - On Ctrl-C an interactive bash drops the whole line it ran, so the shell keeps the config it had.
  - An `autark8s` that is not on `PATH` prints nothing.
- **Rejected:** the path in the cluster's own folder (`talosctl` skips a `TALOSCONFIG` that does not exist and uses `~/.talos/config`); `export KUBECONFIG=/dev/null` on every page (it protects only who copies the whole block).

## 2. Who can decrypt what

- **Admin keys:** one per person, at `~/.config/sops/age/keys.txt` (`~/Library/Application Support/sops/age/keys.txt` on macOS). `XDG_CONFIG_HOME` replaces the folder before `sops/`. `sops` also reads the file `SOPS_AGE_KEY_FILE` names, beside that one. An admin can decrypt every file.
- **Cluster keys:** one per cluster. A cluster's key decrypts that cluster's Kubernetes secrets and nothing else: not another cluster's, and not an admins-only file.
  - Its private half is in the repo, in `talos/<cluster>/bootstrap.sops.yaml`, encrypted to the admins, so the cluster can be rebuilt.
- **Kind of key:** `age-keygen` (in the pinned `age`) and `autark8s cluster add` generate post-quantum hybrid keys (ML-KEM-768 + X25519, `age1pq1...`). A classic X25519 recipient is accepted for either.
- **`.sops.yaml`** holds both lists and the rules that apply them by path:
  - **A cluster's Kubernetes secrets** (`.sops.yaml` matches `kubernetes/<cluster>/.*\.sops\.ya?ml$`, and `sops-placement` restricts encrypted files there to `controllers/`, `configs/`, `etcd-backup/` and `apps/`) are encrypted to the admins and that cluster's key. Only `data` and `stringData` are encrypted: Flux can't apply a manifest whose `apiVersion`, `kind` or `metadata` it can't read, and the checks read them too.
  - **`talos/`, `tofu/`, `ansible/`, `accounts/` and `dns/`** are encrypted to the admins only, and whole.
  - **Anywhere else, encrypting fails:** there is no catch-all rule. The first rule that matches a path wins.
- **A new admin** is added as [the procedure](../docs/procedures/add-an-admin.md) says.
- **A removed admin** goes from `autark8s.yaml` first, then from the secrets.
  - `autark8s admin remove <name>` refuses to remove the only admin with an age key. Otherwise it brings the secrets in line, whoever it names, so running it again finishes an interrupted removal; it skips that only where no admin holds an age key. For a name `autark8s.yaml` doesn't have it then exits 1 and says nobody was removed: it can't tell a finished rerun from a mistyped name, and a typo must not read as a removal. Re-encrypting first would keep the admin's SSH key in the project whenever one secret can't be decrypted.
  - What is left to do is read from each file's own recipients, never from a record of rotations owed, which the files make unnecessary. `sops rotate --rm-age` drops the key and renews the data key in one write.
  - A secret whose key was dropped with `sops updatekeys` alone keeps its data key, and no command can tell: `sops rotate -i <file>` renews it.
  - A secret whose path no rule matches fails `autark8s secret sync` and its `--check`: nobody controls who can read it.

## 3. Where a secret lives

- **Beside what reads it.** A secret that one tool owns sits in that tool's folder.
  - An app's Secret is one file beside the app, in the cluster's own folder, named after the Secret: `kubernetes/<cluster>/apps/<app>/<secret>.sops.yaml`.
  - A host's secrets are Ansible variables: `ansible/inventory/host_vars/<host>.sops.yaml`.
- **`accounts/<service>.sops.yaml`** holds the credentials of an outside account that several tools or people use, such as a provider's API user. One file per account, named after the service and the kind of login: `hetzner-robot`, not `hetzner`.
- **A file's keys are plain text;** only the values are encrypted. `yq 'del(.sops) | keys' <file>` shows what a file holds without a key.
- **Every cluster has the same three files,** all made once by `autark8s cluster add`, as the [create a cluster](../docs/runbooks/create-a-cluster.md) runbook says:

  | File                                      | Holds                                                                                       |
  | ----------------------------------------- | ------------------------------------------------------------------------------------------- |
  | `talos/<cluster>/bootstrap.sops.yaml`     | The cluster's age key, and the deploy key Flux fetches this repo with                       |
  | `talos/<cluster>/secrets.sops.yaml`       | Talos's secrets bundle: the cluster's CAs, tokens and the key that encrypts Secrets in etcd |
  | `tofu/clusters/<cluster>/state.sops.yaml` | The passphrase that encrypts the cluster's OpenTofu state and plans                         |

- **In the cluster,** `autark8s cluster bootstrap` applies two Secrets from `bootstrap.sops.yaml`: `flux-system`, the deploy key beside the Git host's public keys, and `sops-age`, the cluster's age key, which Flux decrypts the cluster's secrets with. Flux doesn't manage either; a rebuilt cluster gets them again from the bootstrap.

## 4. Adding or changing a secret

- **A new secret:** `autark8s secret new` creates the file at the path its reader expects, already encrypted, with the keys you name. A `<key>` gets an empty value, to fill in with `sops edit <file>`; a `--generate <key>` gets a random one.
  - A Kubernetes Secret: `autark8s secret new --k8s-secret <namespace>/<name> kubernetes/<cluster>/apps/<app>/<file>.sops.yaml <key>...`. Its type is `Opaque` unless `--type` names another.
  - A registry pull Secret, as an example of another type: `autark8s secret new --k8s-secret my-app/registry-pull --type kubernetes.io/dockerconfigjson kubernetes/<cluster>/apps/my-app/registry-pull.sops.yaml .dockerconfigjson`.
  - Any other file: `autark8s secret new <path> <key>...`, with the keys at the top level.
  - Until every key has a value, the `sops-encrypted` check fails on the file, so an unfilled secret can't be pushed.
- **A generated value** is 64 characters of `0-9a-f` from the system's random source, which is 256 bits, and stays until someone changes it.
  - **It reaches `sops` on its standard input** and is nowhere else: on success, `secret new` prints neither it nor its key's name, and writes no plain text to disk. On error (a bad, repeated or unencrypted key name), it prints the offending key's name, never its value.
  - **A failed encryption shows what `sops` says,** as for a typed value: `sops` does not repeat its input, and withholding its words would leave the reason for the failure unknown.
  - **Hex needs no escaping** in a connection string, a URL or a shell word, and is what `openssl rand -hex 32` prints. Not used: 32 letters and digits (190 bits, and code of its own to pick characters evenly), Go's `rand.Text()` (26 characters, refused by a program that wants 32) and base64 (`+` and `/` break a URL). An app that refuses 64 characters, or asks for a capital letter or a symbol, would change this.
  - **A flag names each generated key,** so the other keys are written as before. Not used: a mark on the key, `password=random`, which reads as "type the value here" and ends with a real password in a shell history; one flag for the whole file, as an app often wants a `username` and a `password` in one Secret.
  - **A key SOPS would leave readable is refused** before anything is written: the CLI looks at what `sops` wrote, so it follows the file's rule, such as the `_unencrypted` suffix outside `kubernetes/`.
  - **It is encrypted to the file's recipients,** so every admin can read it. In return a cluster comes back from the repo and one admin's key.
  - **A file that exists is refused,** so the command replaces no value and adds no key.
- **`sops edit` puts plain text outside the CLI's hands.** It decrypts the whole file, generated values included, into a temporary file for the editor, which may be on disk. A file with no empty key does not need to go there at creation (nothing prevents editing it later).
- **An existing secret:** `sops edit <file>`, which decrypts it into an editor and encrypts it again on save. Never open the file in an editor and add a key yourself: the new value would be plain text.
- **A value changed by a script:** `sops set`, never `yq -i`, which would write it in plain text.
- **Code that needs one value** takes that one key, with `sops decrypt --extract '["<key>"]' <file>`, from its output, as `autark8s cluster sync` takes the Kubernetes CA certificate.
- **An Ansible task that takes a secret** sets `no_log: true` and passes the value in a module's arguments or on `stdin`. Never on a command line, in `copy` with `content` (which writes a temporary file on the workstation), or in a `debug`. The storage role's `add_passphrase.yml` and `keep_luks.yml` are the examples.
- **`ansible-inventory --list` prints secrets.** The inventory decrypts `ansible/inventory/host_vars/*.sops.yaml` into each host's variables. To read one variable that isn't secret: `ansible <host> -m ansible.builtin.debug -a var=<name>`.
- **A value that isn't secret** can stay readable in an encrypted file: SOPS doesn't encrypt a key that ends in `_unencrypted`. The file's integrity check still covers it, so it too is changed with `sops edit`.

## 5. OpenTofu state

State and plans are encrypted before they leave the machine. The state holds the decrypted Talos secrets bundle, so the bucket must hold only ciphertext.

- `autark8s tofu <root> -- <tofu args>` runs OpenTofu in any root under `tofu/` with encryption enforced for state and plans, keyed by the passphrase in `state.sops.yaml`. OpenTofu then refuses to write either one unencrypted.
- `autark8s cluster tofu <cluster>` is the same command for a cluster's root, and `autark8s cluster sync` runs OpenTofu the same way. Run directly, `tofu` can't read the state.

## 6. What can't be recovered

Keep the repo and the admins' keys backed up.

- **A host's disk passphrase,** in its `host_vars` file: the file in git is the only copy, and without it the host's disks can't be unlocked. Every real install replaces it, so the one before is in git's history only.
- **An OpenTofu root's state passphrase,** in `state.sops.yaml`: the file in git is the only copy, and without it the state can't be read.
- **A cluster's Talos secrets,** in `talos/<cluster>/secrets.sops.yaml`: without them the cluster can't be restored. Once OpenTofu has saved state, the state holds the decrypted bundle too (section 5), so it is a second copy while the state passphrase still decrypts it.
- **The admins' keys:** if every admin loses theirs, nothing in the repo can be decrypted.
