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

Run every command from the project's root.

## 1. The project

Ask an admin for access to your team's project repository, and clone it.

## 2. The root step (admin)

OpenTofu builds the VMs' config ISOs with `xorriso`.

<!-- tabs -->

**Linux**

You run this yourself, because the scripts never call `sudo`:

```sh
sudo dnf install -y xorriso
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

Install [mise](https://mise.jdx.dev/installing-mise.html) (`>= 2026.12.5`). It installs per user, without root. Then:

```sh
mise trust
mise install --locked
```

`--locked` installs only what `mise.lock` records, and checks each download against its checksum.

**The CLI without mise:** get the archive `autark8s-<version>-<os>-<arch>.tar.gz` from [the release](https://github.com/a-h-i/autark8s/releases/tag/@AUTARK8S_TAG@), where `<version>` is the tag without its `v`, and verify it with the GitHub CLI:

```sh
gh attestation verify autark8s-*-<os>-<arch>.tar.gz --repo a-h-i/autark8s \
  --signer-workflow a-h-i/autark8s/.github/workflows/release.yaml --source-ref refs/tags/@AUTARK8S_TAG@
```

It exits with status 0; anything else, don't run it. The archive holds `bin/autark8s`: put it on your `PATH`.

An admin who runs the host playbooks also installs the Ansible collections they use, pinned in `ansible/requirements.yml`:

```sh
mise run ansible-deps
```

## 4. Your age key (admin)

1. Create the key:

   ```sh
   mkdir -p ~/.config/sops/age
   age-keygen -o ~/.config/sops/age/keys.txt
   ```

   On macOS, also add `export SOPS_AGE_KEY_FILE=~/.config/sops/age/keys.txt` to your shell's profile: sops looks elsewhere there.

2. Send its public key, and your SSH public key, to an admin.
3. The admin adds them as [adding an admin](../procedures/add-an-admin.md) says: both keys under `admins` in `autark8s.yaml` with `autark8s admin add`, which rewrites `.sops.yaml` and re-encrypts every secrets file to the new list.

## 5. A folder in memory (admin)

The CLI keeps decrypted files in memory, in a folder for each cluster that `autark8s cluster runtime-folder <cluster>` prints: on a tmpfs on Linux, and on a RAM disk at `/Volumes/autark8s-runtime` that `autark8s` makes automatically on macOS. It refuses to write them to disk.

<!-- tabs -->

**Linux**

Nothing to do. `/run/user/<uid>` is a tmpfs of your own, which systemd removes when your last session ends, or only at a reboot when lingering is on for your user (`loginctl enable-linger`). Nothing reaches the disk as long as swap is in memory or encrypted: Fedora's default zram swap is in memory.

**macOS**

Nothing to do. macOS has no tmpfs, so the first `autark8s` command that decrypts a file makes a 64 MiB RAM disk at `/Volumes/autark8s-runtime`, without root, and says so.

- A RAM disk `XDG_RUNTIME_DIR` points at is used instead.
- The disk lasts until a reboot, not until you log out; the next command after a reboot makes it again.
- Remove it, with everything on it, when you're done: `diskutil eject /Volumes/autark8s-runtime`.
- Its pages can reach swap, which macOS always encrypts on disk.

<!-- /tabs -->

## 6. The check

```sh
autark8s doctor
autark8s doctor admin
```

Run the one for your role. It prints a header per group, then one `OK` or `FAIL` line per check, with how to fix each failure; every line should say `OK`. It exits 1 if a check failed. It changes nothing; `--fix` installs what it can without root: a newer mise, `mise.lock` and the project's tools.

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
