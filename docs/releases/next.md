## Breaking

- Some `autark8s` commands have new names, and the old ones are gone. `autark8s update` changes the old command names where your project's own starter files use them: the two admin key check tasks in `mise.toml` and two comments in `autark8s.yaml`. Rename them yourself anywhere else you call `autark8s`, such as scripts, CI and runbooks.

  | Before                                        | Now                                                                           |
  | --------------------------------------------- | ----------------------------------------------------------------------------- |
  | `autark8s add host <name> …`                  | `autark8s host add <name> …`                                                  |
  | `autark8s add vswitch <name> …`               | `autark8s vswitch add <name> …`                                               |
  | `autark8s admin add:ssh <name> <key>`         | `autark8s admin add <name> --ssh <key>`                                       |
  | `autark8s admin add:age <name> <recipient>`   | `autark8s admin add <name> --age <recipient>`                                 |
  | `autark8s admin check:ssh`, `admin check:age` | `autark8s admin check --ssh`, `admin check --age` (`admin check` checks both) |

- `autark8s update --apply` and `autark8s generate --apply` replace `--yes` (`-y`). `update --yes` still works, hidden, as the update of a v0.1.0 project passes it on.
- `admin add`, `admin remove`, `host add` and `vswitch add` ask for a value they lack when run in a terminal; elsewhere they fail naming every value they lack.
