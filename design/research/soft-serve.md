# Soft Serve

What Soft Serve v0.12.4 does as a Git service for Flux, which the dev platform's Git service depends on. Gathered 2026-12-13 in rootless Podman 6.2.1 with Flux 2.10.1 in a `kind` cluster. Every fact was tried (**L**).

- **It runs as a service:** on the host's network with only its SSH listener, set by three environment switches; the image is 60.7 MB and it holds 14 to 17 MB at rest. No configuration file is needed.
- **A new server is open:** anyone may read, with or without a key. `anon-access no-access` and `allow-keyless false` close it, if set before a repository exists. `SOFT_SERVE_ANON_ACCESS` and `SOFT_SERVE_ALLOW_KEYLESS` in its environment override those settings on every check, from the first start; `settings` then warns and changes nothing that applies.
- **Access is per repository:** a key is a user, and a user is a collaborator of a repository as read-only or read-write. With both settings closed, a read key clones and cannot push, a write key does both, and an unregistered key or none gets nothing.
- **A registered key, a read key too, can make a repository** by pushing to a name that does not exist, and owns it. It cannot change another repository, a user or a setting. A write key can raise or lower another key's access on a repository with `repo collab`. No setting stops either.
- **It is driven over SSH with an admin key,** with no terminal: `settings`, `repo create`, `user create`, `repo collab add`, `user delete`. The first admin key comes from `SOFT_SERVE_INITIAL_ADMIN_KEYS`, on the first start only. Adding what exists fails, so a caller lists first. It will not delete a user that owns a repository.
- **The host key** is ed25519, in the data folder, the same after a restart and in a new container on the same data. One placed there before the first start is used.
- **Key types:** it took ed25519, RSA and ECDSA; the platform's deploy key is ed25519.
- **Flux reads from it** (a GitRepository over `ssh://` on a port that is not 22, with `identity` and `known_hosts` in its Secret) **and pushes to it** (an ImageUpdateAutomation with a write key over SSH and no `provider: github`); with a read key the push fails as not authorized, with no commit.
- **sshd with `git-shell` and an 11-line forced-command wrapper** passed the same access checks, on the workstation and not in a container; it needs an image with sshd and git.
- **Not tried:** its data across an upgrade.
