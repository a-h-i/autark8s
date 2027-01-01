# Admin and repo roles

A person works on a project in one of two roles. A role is what their machine and keys let them do, and `autark8s doctor <role>` checks that a machine is ready for it. Each role includes the ones before it.

## `repo`

- **Edits the project and runs `autark8s check`:** changes `topology/`, the settings and the clusters' folders, writes the files that follow from the topology with `autark8s cluster sync <cluster> --files-only`, and pushes.
- **Needs** bash 5 or later, the project's mise tools installed as locked, and a git `origin` that Flux pulls from.
- **Needs no age key,** and can't decrypt a secret, run OpenTofu or install a host without one. It can read a cluster by signing in through your identity provider ([sign-in and roles](../../design/sign-in-and-roles.md#3-signing-in-to-a-cluster)).
- **Checked by** `autark8s doctor` or `autark8s doctor repo`: the group `repo`.

## `admin`

- **Everything `repo` does, and** decrypts secrets, runs OpenTofu and the `autark8s` commands that access hosts and clusters, and reaches a cluster with its own key, with no provider.
- **Is someone whose age key and SSH key are in `autark8s.yaml`,** added by `autark8s admin add --age` and `--ssh` ([adding an admin](../procedures/add-an-admin.md)). The age key decrypts every secret ([secrets](secrets.md)); the SSH key is the one that logs in to the hosts.
- **Needs** the age key at `~/.config/sops/age/keys.txt` (default on macOS is `~/Library/Application Support/sops/age/keys.txt`; when you put the key at `~/.config/sops/age/keys.txt`, macOS also needs `SOPS_AGE_KEY_FILE` set to it: [setting up a workstation](../runbooks/set-up-a-workstation.md)), `XDG_RUNTIME_DIR` on tmpfs on Linux (on macOS, `autark8s` makes a RAM disk), `xorriso`, `ssh-keygen` and `ssh-keyscan`.
- **Checked by** `autark8s doctor admin`: the groups `repo` and `admin`.

## Not the same as a sign-in role

The groups `admin` and `developer` that your identity provider sends are RBAC roles inside a cluster and in Grafana. They share the name `admin` and nothing else: a person with that group has no age key, and an admin works on a cluster without the provider ([design/sign-in-and-roles.md](../../design/sign-in-and-roles.md#2-the-convention-one-provider-one-set-of-roles-a-client-per-app)).

## Where to go next

- [Setting up a workstation](../runbooks/set-up-a-workstation.md): the steps for each role.
