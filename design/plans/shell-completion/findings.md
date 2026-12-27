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

For several names, a completion function on `host configure` got `host-1` for `host-1 [Tab]`, `host-1 --apply [Tab]` and `--apply host-1 [Tab]`, and both hosts for `host-1 --apply host-2 [Tab]`.
