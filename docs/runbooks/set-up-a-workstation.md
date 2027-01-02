# Setting up a workstation

- **The goal:** a person can work on the project's repository from their machine, with the access their role needs.
- **Triggered by:** a new person, or a new machine.

The project is already your team's own, made as [the quickstart](../quickstart.md) says. The first admin made their age key there, and takes steps 2 and 3 from here (step 5 needs no action on Linux or macOS); the whole page is for everyone after.

What you set up depends on your role. `autark8s doctor <role>` checks a machine for one, and each role includes the ones before it:

| Role                | For                                                                                                      | Steps                                                                                                                              |
| ------------------- | -------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `repo`, the default | Editing the project, and running `autark8s check`                                                        | 1, 3 and 6. Step 7 too, to read a cluster through your identity provider                                                           |
| `admin`             | Also decrypting secrets, and running OpenTofu and the `autark8s` commands that access hosts and clusters | All, plus `ssh-keygen` and `ssh-keyscan` (`openssh-clients` on Fedora/RHEL, `openssh-client` on Debian and Ubuntu; macOS has them) |

Both roles work on Linux and macOS (see step 3 for bash 5 on macOS and step 5 for how decrypted files stay in memory).

Run every command from the project's root. If a result is not what a step says, stop. Once `autark8s` runs, [the check](#6-the-check) says what is wrong and how to fix it.

## 1. The project

Ask an admin for access to your team's project repository, and clone it.

## 2. The root step (admin)

OpenTofu builds the VMs' config ISOs with `xorriso`.

<!-- tabs -->

**Linux**

You run this yourself, because the scripts never call `sudo`:

```sh
# Fedora/RHEL
sudo dnf install -y xorriso
# Debian/Ubuntu
sudo apt install -y xorriso
```

**macOS**

Homebrew's needs no root:

```sh
brew install xorriso
```

<!-- /tabs -->

## 3. The tools

The scripts need bash 5 or later.

<!-- tabs -->

**Linux**

A current distribution's bash is 5 or later; `bash --version` says.

**macOS**

Install bash 5 with [Homebrew](https://brew.sh); macOS's own `/bin/bash` is 3.2, and the scripts refuse it. Homebrew's shell setup (`brew shellenv`) puts it first on `PATH`:

```sh
brew install bash
```

<!-- /tabs -->

Install [mise](https://mise.jdx.dev/installing-mise.html) (`>= 2026.12.18`). It installs per user, without root. Then:

```sh
mise trust
mise install --locked
```

`--locked` installs only what `mise.lock` records, and checks each download against its checksum.

**Tab completion:** with [mise activated](https://mise.jdx.dev/getting-started.html#activate-mise) in your shell, Tab completes `autark8s` commands, your clusters', hosts', vSwitches', admins' and OpenTofu roots' names inside the project, the components for `cluster component add`, the telemetry signals for `cluster signal add` and `remove` and for `observability retention`, the certificate issuers for `cluster issuer add` and `remove`, and the values of the flags that take one of those names, a node pool or a VM, or a fixed word such as a role or a check.

- **bash** needs [bash-completion](https://github.com/scop/bash-completion), loaded by your shell. Without it, Tab after `autark8s` prints an error.
- **zsh and fish** need nothing more.
- **With mise's shims instead of `mise activate`,** run `mise completion <shell> --tool autark8s --install` once in the project, and add any lines it prints for your shell's file.

**The CLI without mise:** get the archive `autark8s-<version>-<os>-<arch>.tar.gz` from [the release](https://github.com/a-h-i/autark8s/releases/tag/@AUTARK8S_TAG@), where `<version>` is the tag without its `v`, and verify it with the GitHub CLI:

```sh
gh attestation verify autark8s-*-<os>-<arch>.tar.gz --repo a-h-i/autark8s \
  --signer-workflow a-h-i/autark8s/.github/workflows/release.yaml --source-ref refs/tags/@AUTARK8S_TAG@
```

It exits with status 0; anything else, don't run it. The archive holds `bin/autark8s`: put it on your `PATH`. For Tab completion, `autark8s completion <shell> --help` says how to load it.

An admin who runs the host playbooks also installs the Ansible collections they use, pinned in `ansible/requirements.yml`:

```sh
mise run ansible-deps
```

It needs `git` and GitHub, not Ansible Galaxy. It installs the list and nothing else: a collection you add there needs its dependencies in the list too.

## 4. Your age key (admin)

1. Create the key:

   ```sh
   mkdir -p ~/.config/sops/age
   age-keygen -o ~/.config/sops/age/keys.txt
   ```

   On macOS, also add `export SOPS_AGE_KEY_FILE=~/.config/sops/age/keys.txt` to your shell's profile, and open a new terminal: sops looks in `~/Library/Application Support/sops/age/keys.txt` there.

2. Send its public key, and your SSH public key, to an admin.
3. The admin adds them as [adding an admin](../procedures/add-an-admin.md) says: both keys under `admins` in `autark8s.yaml` with `autark8s admin add`, which rewrites `.sops.yaml` and re-encrypts the secrets files you can decrypt to the new list (others are named for `autark8s secret sync`).

## 5. A folder in memory (admin)

Nothing to do. `autark8s` refuses to write decrypted files to disk and keeps each cluster's under `autark8s cluster runtime-folder <cluster>`:

- **Linux:** `/run/user/<uid>` (tmpfs, cleared when your last session ends or at reboot if lingering is on via `loginctl enable-linger`). tmpfs pages can reach swap, so swap should be in memory or encrypted (Fedora's zram swap stays in memory).
- **macOS:** a 64 MiB RAM disk at `/Volumes/autark8s-runtime` created automatically without root (or the RAM disk `XDG_RUNTIME_DIR` points at), kept until reboot and removable with `diskutil eject /Volumes/autark8s-runtime`. Its pages can reach encrypted swap.

## 6. The check

Run the one for your role:

**`repo` role**

```sh
autark8s doctor
```

**`admin` role**

```sh
autark8s doctor admin
```

It prints a header per group, then one `OK` or `FAIL` line per check, with how to fix each failure; every line should say `OK`. It exits 1 if a check failed. It changes nothing; `--fix` installs what it can without root: a newer mise, `mise.lock` and the project's tools.

## 7. Access to clusters and hosts

- **Clusters, as an admin:** your age key is enough, with no sign-in. The kubeconfig has the admin role and lasts 12 hours:

  ```sh
  eval "$(autark8s cluster kubeconfig <cluster>)"
  ```

- **Clusters, as anyone else:** sign in through your identity provider. It needs no age key, so the `repo` role can use it:

  ```sh
  eval "$(autark8s cluster kubeconfig <cluster> --oidc)"
  ```

  - Any `kubectl` command then opens the browser to sign in. Run `kubectl` inside the project, where mise puts kubelogin (`kubectl oidc-login`) on `PATH`, or install kubelogin yourself to use it elsewhere.
  - Your role is the one your provider's groups give you: `admin` is cluster-admin and `developer` reads ([sign-in and roles](../../design/sign-in-and-roles.md)).
  - It works only once the clusters name a provider. Until then, only admins reach a cluster.

- **Hosts (admin):** for the people who run the hardware. At Hetzner, Robot access; and your SSH public key under `admins` in `autark8s.yaml`.

## Day to day

- **The checks:** `mise run check` runs `autark8s check` on the project and checks the admins' keys, in parallel. Run it before you push.
- **To change a tool version,** pin the tool in `[tools]` of `mise.toml`, run `mise lock`, and commit what changed. A pin there wins over the release's in `.mise/autark8s.toml`, which `autark8s update` writes. `mise lock` records each tool for Linux and macOS, on x64 and arm64.
