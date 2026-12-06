# Setting up a workstation

- **The goal:** a person can work on the repo from their machine, with the access their role needs.
- **Triggered by:** a new person, or a new machine.

The repo is already your team's own, set up as [the quickstart](../quickstart.md) says. The first admin made their age key there; this page is for everyone after.

What you set up depends on your role. `autark8s-doctor <role>` checks a machine for one, and each role includes the ones before it:

| Role                | For                                                                                        | Steps                                                                                                                                                                                            |
| ------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `repo`, the default | Editing the repo, and running `autark8s-check` and the tests                               | 1, 3 and 6. Step 7 too, to read a cluster through your identity provider                                                                                                                         |
| `admin`             | Also decrypting secrets, and running OpenTofu and the credential scripts against a cluster | All, and `ssh-keygen` (`openssh-client` on Debian and Ubuntu; Fedora and macOS have it). Step 5 needs action on macOS only: the scripts keep credentials in memory, which needs a RAM disk there |

This repo's `talos-validate` check needs podman or Docker, which runs kube-apiserver in a container; the doctor doesn't check for it.

The `repo` role works on Linux and on macOS, with Homebrew's bash: the scripts need bash 5 or later, and work with macOS's own tools. The `admin` role works on both too: on macOS, with a RAM disk.

Run every command from the repo root.

## 1. The repo

Ask an admin for access to your team's repository on GitHub, and clone it.

## 2. The root step (admin)

You run this yourself, because the scripts never call `sudo`. OpenTofu builds the VMs' config ISOs with `xorriso`.

```
sudo dnf install -y xorriso
```

On macOS, Homebrew's needs no root:

```
brew install xorriso
```

## 3. The tools

On macOS, install bash 5 with [Homebrew](https://brew.sh); macOS's own `/bin/bash` is 3.2, and the scripts refuse it. Homebrew's shell setup (`brew shellenv`) puts it first on `PATH`:

```
brew install bash
```

Install [mise](https://mise.jdx.dev/installing-mise.html). It installs per user, without root. Then:

```
mise trust
mise install --locked
```

`--locked` installs only what `mise.lock` records, and checks each download against its checksum. [Quickstart](../quickstart.md#1-start-a-project) says what else the pinned tools give you.

Entering the repo in a shell with `mise activate` installs the git pre-push hook. A different existing hook is moved to `.git/hooks/pre-push.old`.

## 4. Your age key (admin, person)

1. Create the key:

   ```
   mkdir -p ~/.config/sops/age
   age-keygen -o ~/.config/sops/age/keys.txt
   ```

2. Send its public key, and your SSH public key, to an admin.
3. The admin adds them as [adding an admin](../procedures/add-an-admin.md) says: the recipient in `.sops.yaml`, the SSH key under `admins` in `autark8s.yaml`, and `sops updatekeys` on every encrypted file.

## 5. A folder in memory (admin)

The scripts keep decrypted files under `$XDG_RUNTIME_DIR/autark8s/<cluster>/`, and refuse unless that folder is in memory.

- **Linux** needs nothing. `/run/user/<uid>` is a tmpfs of your own, which systemd removes when your last session ends. Nothing reaches the disk as long as swap is in memory or encrypted: Fedora's default zram swap is in memory.
- **macOS** has no tmpfs, so make a RAM disk, without root:

  ```
  autark8s-ramdisk
  export XDG_RUNTIME_DIR=/Volumes/autark8s-runtime
  ```

  - Put the `export` in your shell's profile.
  - The disk lasts until a reboot, not until you log out: run `autark8s-ramdisk` again after each reboot.
  - Remove it, with everything on it, when you're done: `diskutil eject /Volumes/autark8s-runtime`.
  - Its pages can reach swap, which macOS always encrypts on disk.

## 6. The check

```
autark8s-doctor
autark8s-doctor admin
```

On macOS, make the RAM disk (step 5) before `autark8s-doctor admin`. Run the one for your role. It prints a header per group, then one `OK` or `FAIL` line per check; every line should say `OK`. It exits 1 if a check failed, and 2 for a role it doesn't know.

## 7. Access to clusters and hosts

- **Clusters, as an admin:** your age key is enough, with no sign-in. The kubeconfig has the admin role and lasts 12 hours:

  ```
  eval "$(autark8s-kubeconfig <cluster>)"
  ```

- **Clusters, as anyone else:** sign in through your identity provider. It needs no age key, so the `repo` role can use it:

  ```
  eval "$(autark8s-kubeconfig <cluster> --oidc)"
  ```

  - Any `kubectl` command then opens the browser to sign in. Run `kubectl` inside the repo, where mise puts kubelogin (`kubectl oidc-login`) on `PATH`, or install kubelogin yourself to use it elsewhere.
  - Your role is the one your organisation maps your group to. The mapping is in `kubernetes/configs/oidc-rbac/`; [design/sign-in-and-roles.md](../../design/sign-in-and-roles.md) says how it works.
  - It works only once the clusters name a provider. Until then, only admins reach a cluster.

- **Hosts (admin):** for the people who run the hardware. Hetzner Robot access, and your SSH public key under `admins` in `autark8s.yaml`.

## Day to day

- **The checks:** `mise run check` runs the static checks (`autark8s-check`), on the platform and on the `forgejo` fixture project, and `mise run test` the script tests (`bats tests/scripts`), each in parallel. `mise run pre-push` runs both in parallel, and stops both at the first failure. CI runs the same two.
- **The pre-push hook** (`scripts/pre-push`) runs `mise run pre-push` before every push, on a copy of each commit being pushed. An uncommitted change or an untracked file in your checkout does not count. To skip it once, run `git push --no-verify`.
- **To change a tool version,** edit `mise.toml`, run `mise lock`, and commit both files. `mise lock` records each tool for Linux and macOS, on x64 and arm64.
