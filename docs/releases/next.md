## Breaking

- Some `autark8s` commands have new names, and the old ones are gone. `autark8s update` changes the old command names where your project's own starter files use them: the two admin key check tasks in `mise.toml` and two comments in `autark8s.yaml`. Rename them yourself anywhere else you call `autark8s`, such as scripts, CI and runbooks.

  | Before                                        | Now                                                                           |
  | --------------------------------------------- | ----------------------------------------------------------------------------- |
  | `autark8s add host <name> …`                  | `autark8s host add <name> …`                                                  |
  | `autark8s add vswitch <name> …`               | `autark8s vswitch add <name> …`                                               |
  | `autark8s admin add:ssh <name> <key>`         | `autark8s admin add <name> --ssh <key>`                                       |
  | `autark8s admin add:age <name> <recipient>`   | `autark8s admin add <name> --age <recipient>`                                 |
  | `autark8s admin check:ssh`, `admin check:age` | `autark8s admin check --ssh`, `admin check --age` (`admin check` checks both) |

- `autark8s cluster add` makes a whole cluster in one run, and the commands and scripts it replaces are gone. Change anything of yours that calls them, such as scripts and CI.

  | Before                                                                                                             | Now                                                                                    |
  | ------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------- |
  | `autark8s add cluster:topology`, `add cluster:talos`, `add cluster:tofu`, `add cluster:kubernetes`                 | `autark8s cluster add <name> …`, which writes all four parts                           |
  | `autark8s-cluster-key-init`, `autark8s-talos-secrets-init`, `autark8s-tofu-state-init`, `autark8s-deploy-key-init` | `autark8s cluster add`, which makes the keys and secrets they made                     |
  | `autark8s cluster add:age <cluster> <recipient>`                                                                   | `autark8s cluster add` sets the new cluster's key; nothing else does                   |
  | `autark8s state set --bucket … --endpoint … --region …`                                                            | `autark8s cluster add … --state-s3-bucket … --state-s3-endpoint … --state-s3-region …` |
  | `add cluster:tofu --state-bucket`, `--state-endpoint`, `--state-region`                                            | `cluster add --state-s3-bucket`, `--state-s3-endpoint`, `--state-s3-region`            |

- The state bucket in `autark8s.yaml` moves from `state` to `state.default.s3`, with the same `bucket`, `endpoint` and `region`. `autark8s update` moves it. Until a project is updated, every `autark8s` command that reads `autark8s.yaml` stops and says to run `autark8s update`.
- `autark8s admin add --age`, `admin remove` and `sops render` re-encrypt every secret to the new recipients themselves, with your age key, instead of printing the `sops updatekeys` command; `admin remove` also gives each file a new data key (`sops rotate`). A file you can't decrypt is named, with the command to run as an admin who can, and the command exits 1.
- `autark8s generate --yes` (`-y`) is now `autark8s generate --apply`. `autark8s update` takes `--apply` too; `--yes` still works there.
- The host scripts are now `autark8s host` commands, and the scripts are gone. `autark8s update` changes the comment in your `mise.toml` that names `autark8s-ansible`; rename the rest yourself in scripts, CI and runbooks. Each command shows its dry run, then asks in a terminal before it changes anything; `--apply` makes the change without asking.

  | Before                                       | Now                                    |
  | -------------------------------------------- | -------------------------------------- |
  | `autark8s-ansible install <host>… [--apply]` | `autark8s host install <host>…`        |
  | `autark8s-ansible host <host>… [--apply]`    | `autark8s host configure <host>…`      |
  | `autark8s-ansible storage <host>… [--apply]` | `autark8s host configure <host>…`      |
  | `autark8s-ansible update <host>… [--apply]`  | `autark8s host update <host>…`         |
  | `autark8s-ansible reboot <host>… [--apply]`  | `autark8s host reboot <host>…`         |
  | `autark8s-unlock <host>… [-- <ssh options>]` | `autark8s host unlock <host>…`         |
  | `autark8s-host-luks-init`                    | `autark8s host add` and `host install` |

- The `storage` playbook is gone: `host configure` shows the storage plan first in its dry run, with every action that would erase data under `erases`. A script that runs `autark8s.host.storage` with `ansible-playbook` runs `autark8s.host.host` instead.
- `autark8s host install --apply`, or a yes after its dry run, installs over a server's running VMs: there is no `--yes` any more. Run bare, the install playbook still halts for them unless `autark8s_yes` is set. A real install also replaces the host's LUKS passphrase in `ansible/inventory/host_vars/<host>.sops.yaml` before it starts, and makes one for a host that has none: commit that file after the install, also when it failed, as git's history then holds the only copy of the passphrase it replaced. An install refuses to start while a passphrase it would replace is not committed, or when the project is not in a git repository: commit what `host add` wrote before you install. `autark8s host passphrase <host>` prints a host's passphrase. `autark8s update` rewrites the secrets rule of your project's `AGENTS.md`, which now lets an agent pipe a secret into the command that needs it but never print it; if you edited that line by hand, change it yourself.
- `autark8s host add` now writes the host's LUKS passphrase too, encrypted to the admins' age keys, and fails without one: add an age key first with `autark8s admin add <name> --age <key>`.
- `autark8s host install` reads the installer's checksums from `install_tree` on the workstation, in the dry run too: the workstation must reach `install_tree`, as the server does.
- `autark8s host update` now also moves Alloy to the version the release names, and restarts it. Before, only `autark8s host configure` did. Alloy's configuration still changes only with `host configure`.
- The scripts that reach a cluster and render its files are now `autark8s cluster` commands, and the scripts are gone. `autark8s update` changes the old names where your project's own starter files use them; rename the rest yourself in scripts, CI and runbooks.

  | Before                                                            | Now                                                                                                      |
  | ----------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
  | `autark8s-kubeconfig <cluster> [--oidc]`                          | `autark8s cluster kubeconfig <cluster> [--oidc]`                                                         |
  | `autark8s-talosconfig <cluster> [--hours N] [--role ROLE]`        | `autark8s cluster talosconfig <cluster> [--hours N] [--role ROLE]`                                       |
  | `autark8s-talosconfig <cluster> --print-client-json`              | none: `autark8s cluster tofu` and `cluster sync` pass the certificate to OpenTofu themselves             |
  | `autark8s-tofu <cluster> <args>`                                  | `autark8s cluster tofu <cluster> -- <args>`, with the `--`                                               |
  | `autark8s-tofu <cluster> init`, `plan`, then `apply`              | `autark8s cluster sync <cluster>`, which shows the plan and asks; outside a terminal, it needs `--apply` |
  | `autark8s-render-cluster-vars`, `autark8s-render-storage`         | `autark8s cluster sync <cluster> --files-only`, which writes the files of both                           |
  | `autark8s-render-cluster-vars --check`, `-render-storage --check` | `autark8s cluster sync <cluster> --check`                                                                |

- A cluster runs TopoLVM exactly while one of its nodes has a data disk, and no command adds it by hand: the component `infra:topolvm` is gone. `autark8s cluster sync` lists TopoLVM, with its storage classes, in the cluster's new `kubernetes/<cluster>/controllers/generated/` folder, and takes it out with the last data disk: make sure no valuable data is left on its volumes before Flux applies that change. `autark8s update` makes the folder for each cluster and moves TopoLVM's entries and files into it; your own patches, such as the default class, stay where they are. It names a cluster whose TopoLVM entries or files you changed and leaves it as it is: remove the entries, then run `autark8s cluster sync <cluster> --files-only`.
- Removing a data disk or a node from the topology now deletes its volumes when `autark8s cluster sync --apply` runs, or on a yes after its dry run. So does renaming one, or moving a node to another host, and the new volume is empty. Changing a disk's storage pool replaces its volume with an empty one too. Before, `prevent_destroy` on the data disks and the control planes' system disks made such a plan fail. The dry run lists each volume first: make sure no valuable data is left on it. `autark8s cluster tofu <cluster> -- apply` gives no such list, so read its plan. `autark8s update` rewrites the `prevent_destroy` rule of your project's `AGENTS.md`: an agent never applies a plan that deletes a volume you haven't confirmed. If you edited that line by hand, the update leaves it and says so: change it yourself.
- The checks `cluster-vars` and `storage-classes` are now one, `cluster-files`. Change a script or CI job that passes either to `autark8s-check --only` or `--skip`.
