## Breaking

- Four `autark8s` commands have new names, and the old ones are gone. `autark8s update` rewrites your `mise.toml` tasks and the header comment of `autark8s.yaml`; change any script or note of your own:

  | Before                                        | Now                                                                           |
  | --------------------------------------------- | ----------------------------------------------------------------------------- |
  | `autark8s add host <name> …`                  | `autark8s host add <name> …`                                                  |
  | `autark8s add vswitch <name> …`               | `autark8s vswitch add <name> …`                                               |
  | `autark8s admin add:ssh <name> <key>`         | `autark8s admin add <name> --ssh <key>`                                       |
  | `autark8s admin add:age <name> <recipient>`   | `autark8s admin add <name> --age <recipient>`                                 |
  | `autark8s admin check:ssh`, `admin check:age` | `autark8s admin check --ssh`, `admin check --age` (`admin check` checks both) |

- `autark8s update --yes` and `autark8s generate --yes` (`-y`) are now `--apply`. To update a project that is on v0.1.0, run `autark8s update` with no flag: the v0.1.0 command passes `--yes` on to this release's, which does not take it.
- `admin add`, `admin remove`, `host add` and `vswitch add` fail outside a terminal, naming every value they lack, instead of one at a time; in a terminal they ask for what is missing.
