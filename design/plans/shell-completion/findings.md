# Findings

Run on 2026-12-26, on Linux, with the CLI built from `main` at `3b1e6675` and Cobra 1.10.2, in a copy of `fixture-projects/forgejo` with two hosts added. `ansible-playbook` was a stub that prints its arguments. `mise`, `sops`, `ssh`, `tofu`, `talosctl`, `kubectl` and `curl` were stubs that note a call and fail.

## Flags work in every position

**The commands, on `main`:**

| `autark8s host configure ...`     | `ansible-playbook` got                                                                          |
| --------------------------------- | ----------------------------------------------------------------------------------------------- |
| `host-1 host-2 --apply`           | `--limit host-1,host-2`                                                                         |
| `--apply host-1 host-2`           | the same                                                                                        |
| `host-1 --apply host-2`           | the same                                                                                        |
| `host-1 host-2`                   | `--limit host-1,host-2 --check`: the dry run                                                    |
| `host-1 host-2 --apply -- --diff` | `--limit host-1,host-2 --diff`                                                                  |
| `host-1 host-2 -- --diff --apply` | `--limit host-1,host-2 --check --diff --apply`: a dry run, since what follows `--` is Ansible's |

- **`cluster sync ci --apply` works too.** Both flags are seen on either side of the name: `ci --apply --check`, `--apply ci --check` and `--apply --check ci` each fail with `[apply check] were all set`. That `ci --apply` applies is held by an existing test (`cli/internal/dns/takeover_test.go`).
- **`cluster tofu` takes one name before `--`.** `cluster tofu ci plan` and `cluster tofu -- ci plan` are refused with its usage, as they are today.

**Completion, in the spike,** through `autark8s __complete`:

| The line, with `[Tab]` where it is pressed                                 | Offered                      |
| -------------------------------------------------------------------------- | ---------------------------- |
| `cluster sync [Tab]`                                                       | the clusters                 |
| `cluster sync --apply [Tab]`                                               | the clusters                 |
| `--project <dir> cluster sync [Tab]`, `cluster sync --project <dir> [Tab]` | the clusters of that project |
| `cluster sync ci --ap[Tab]`                                                | `--apply`                    |
| `cluster sync ci [Tab]`, `cluster sync ci --apply [Tab]`                   | file names, as today         |
| `cluster tofu ci -- [Tab]`, `cluster tofu ci -- plan -var[Tab]`            | file names, as today         |
| `cluster patch add ci --role worker [Tab]`                                 | file names, as today         |

For several names, a completion function on `host configure` got `host-1` for `host-1 [Tab]`, `host-1 --apply [Tab]` and `--apply host-1 [Tab]`, and both hosts for `host-1 --apply host-2 [Tab]`.

Tab called none of the stubs and made nothing in the runtime folder. Outside a project it offered nothing.

## The declaration changes no command

The spike had the shape in [design.md](design.md#the-declaration). It and `main` were run with the same arguments, 125 lines each inside the project and outside any: the eight commands with a cluster that exists, a missing one, an empty name, none, two, a path, and a file that is not valid YAML.

- **250 of 250 gave the same output and exit code.** Without the read after the check, 8 of the runs on the invalid file differed.
- **The CLI's own tests passed unchanged** (`./autark8s`, `./autark8s/cmd`, `./gendocs`), and the generated reference page was the same.

## Cobra does not tell a completion that `--` was typed

In a completion function, `ArgsLenAtDash()` gives the number of names also when no `--` is on the line: Cobra parses the line once with a `--` of its own added, and the value stays (`getCompletions` in its `completions.go`). For `host configure host-1 [Tab]` and `host configure host-1 -- [Tab]`, the function got the same arguments and the same 1.

- **One name is not affected:** the position alone decides.
- **Several names are:** right after `--`, the function would offer hosts where Ansible's arguments begin. From the second word after it on, the two cases differ. The iteration for host names settles it.

## Not checked

- **A real shell:** the scripts that call `__complete` are Cobra's. They were read, not run.
- **zsh, fish and macOS.**
