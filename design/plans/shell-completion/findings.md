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

**Completion, in a throwaway spike of [the design](design.md#how-a-command-gets-its-completion),** through `autark8s __complete`:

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

Each of the eight commands of iteration 1 offered the clusters. Tab called none of the stubs and made nothing in the runtime folder. Outside a project it offered nothing. The CLI's generated reference page was unchanged.

## Cobra does not tell a completion that `--` was typed

In a completion function, `ArgsLenAtDash()` gives the number of names also when no `--` is on the line: Cobra parses the line once with a `--` of its own added, and the value stays (`getCompletions` in its `completions.go`). For `host configure host-1 [Tab]` and `host configure host-1 -- [Tab]`, the function got the same arguments and the same 1.

- **One name is not affected:** the position alone decides.
- **Several names are:** right after `--`, the function would offer hosts where Ansible's arguments begin. From the second word after it on, the two cases differ. The iteration for host names settles it.

## mise delivers completion through `[completions]`

From a separate spike on 2026-12-26, on Linux x86_64, with real Tab presses in bash, zsh and fish.

- **Today, no completion** in any of the three, after the quickstart, at mise 2026.12.5 and 2026.12.18.
- **`[completions]` with `experimental = true` worked at 2026.12.18,** in a project's `mise.toml`, in the global config and in `.mise/conf.d/<name>.toml`. At 2026.12.5 it is ignored with a warning.
- **In `.mise/conf.d/`** it worked in a project that was trusted before the file was added, with no new `mise trust`, and `mise lock` wrote no second lock file.
- **In `.mise/autark8s.toml`,** which `mise.toml` includes, mise rejects both tables at 2026.12.5 and 2026.12.18, and the project's config fails to load.
- **It follows the project:** Tab runs the version the project pins, and leaving the project removes the completion.
- **From mise's changelog:** added in 2026.12.9, with fixes up to 2026.12.18.
- **From mise's registry, not tried:** with `experimental` it also completes `uv`, `talosctl`, `sops`, `yq`, `gitleaks`, `cosign`, `flux2`, `kubectl`, `helm` and `kustomize`.
- **bash needs bash-completion,** whichever way the script is delivered. Without it Cobra's script fails on Tab.

## Not checked

- **Cluster names in a real shell, by this plan:** Cobra's scripts were read, not run. The mise spike pressed Tab for real, with a scratch completion of cluster names.
- **macOS.**
