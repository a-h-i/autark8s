# Setting up a workstation for autark8s itself

What a machine needs to work on this repo, beyond what an adopter's needs. It needs mise 2026.12.18 or later, which `min_version` in [mise.toml](../../mise.toml) asks for. Do steps 3 and 6 of [setting up a workstation](../runbooks/set-up-a-workstation.md) first, from this repo's root.

- **podman or Docker,** for the `talos-validate` check, which runs kube-apiserver in a container. On Linux, the tests that call `needs_podman` (such as `completion-container` and `reboot-container`) need podman itself, rootless, and skip without it. The doctor doesn't check for either.
- **A C compiler,** such as `gcc`, for the tests that run under Go's race detector: `unit:cli-race` and the tests of `scripts/go-coverage`.
- **`mise run setup`** installs what is not a tool: the Ansible collections, and the npm package the diagrams take their colours from. `mise install` runs it, and so does entering the repo in a shell with `mise activate`.
- **Put a worktree beside the checkout, not inside it,** or its tasks run again instead of being replayed ([mise.md](../../design/mise.md#3-working-with-it)).
- **The hooks** are installed by entering the repo in a shell with `mise activate`. A different existing hook is moved to `<hook>.old`. The headers of [scripts/pre-commit](../../scripts/pre-commit) and [scripts/pre-push](../../scripts/pre-push) say what each does.
  - Never skip one with `--no-verify`. If it fails, fix the cause.
  - Give SSH a keep-alive for GitHub: `ServerAliveInterval 30` under `Host github.com` in `~/.ssh/config`. The push connection waits while the pre-push hook runs, and GitHub closes an idle one after about six minutes: the push then fails although every check passed.
  - A shared machine that relies on CI turns the pre-push hook off with `git config autark8s.prePush off` (`--global` for a user, `--system` for the machine). Then run the check that covers the change, push, and read the pull request's checks.

## What to run

| Command                | Runs                                                                                                                                                                                                                                                                                                        |
| ---------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `mise run check`       | Every task tagged `check`: `autark8s check` on the platform and on the fixture projects, the checks of this repo and the linters                                                                                                                                                                            |
| `mise run test`        | The script tests, the unit tests (including `unit:cli-race`, which needs a C compiler) and the integration tests                                                                                                                                                                                            |
| `mise run unit:<area>` | One area's unit tests, held to its minimum coverage (`mise tasks` lists the areas)                                                                                                                                                                                                                          |
| `mise run pre-push`    | The first two in parallel, including `unit:cli-race` and the container tests. The pre-push hook (`scripts/pre-push`) and CI's `check` parts skip `unit:cli-race` (run at night and on a manual start of `check.yaml`) and the tests CI runs in other jobs, and replay what passed before on the same inputs |
| `mise run format`      | The formatters. The pre-commit hook and the `format` check refuse what it would change                                                                                                                                                                                                                      |

`mise tasks` lists the rest, each with what it does. [testing.md](testing.md#2-where-they-run) says where each runs.

No hook runs the scans. CI does: `mise run scan-go` and `mise run scan-images` each day and on a pull request that changes what they scan, `mise run scan-cluster-images` each day. A CodeQL finding shows on the pull request and fails no check.

## The tests' slice

[scripts/test-slice](../../scripts/test-slice) puts each test run into the systemd user slice `autark8s_tests.slice`, without root. Its CPU weight is 20, where other work has 100. Past half of the machine's memory, its processes are slowed and their memory is reclaimed.

- **To see what runs in it:** `systemctl --user status autark8s_tests.slice`.
- **To change a limit for good:** `systemctl --user set-property autark8s_tests.slice CPUWeight=50`. The script then sets none, so name each limit you want.
- **To stop every run:** `systemctl --user stop autark8s_tests.slice`.
- **Stopping what a run leaves is best effort.** If the slice takes over a run late, on a machine that is slow to answer, its leftovers run until they end by themselves. After a hard kill, podman may still list a stopped container: `podman rm` removes it.
- **The memory limit slows a run and never kills it.** `systemd-oomd` may still end one, where it watches the whole user session.
- **podman's containers** that a test starts are in it. **Docker's are not:** they belong to its daemon, and only root can limit them.
- **macOS, a container and a session without a user systemd** run the tests without it.

## Adding a dependency that is not a tool

Give it a task file in `mise-tasks/`, like [ansible-deps](../../mise-tasks/ansible-deps) or [diagrams-deps](../../mise-tasks/diagrams-deps). It sets `#MISE sources` to its lockfile, `#MISE outputs` to the folder it fills, and `#MISE cache={enabled=true}`. Add it to `depends` in each task that reads it, and in `setup` ([tasks.toml](../../tasks.toml)) unless only a check (and its tests) needs it, like [ansible-sanity-deps](../../mise-tasks/ansible-sanity-deps).
