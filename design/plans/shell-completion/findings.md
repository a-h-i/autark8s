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

## Cobra does not tell a completion that `--` was typed

In a completion function, `ArgsLenAtDash()` gives the number of names also when no `--` is on the line: Cobra parses the line once with a `--` of its own added, and the value stays (`getCompletions` in its `completions.go`). For `host configure host-1 [Tab]` and `host configure host-1 -- [Tab]`, the function got the same arguments and the same 1.

- **One name is decided by its position,** except on one invalid line: `cluster tofu -- [Tab]` offers the clusters, and the command refuses a name after `--` (`cli/autark8s/cmd/tofu/tofu.go:39`).
- **Several names are not:** right after `--`, the function would offer hosts where Ansible's arguments begin. From the second word after it on, the two cases differ.
- **The process's own arguments tell them apart.** The shell runs `autark8s __complete host configure host-1 -- ""`, so `os.Args` before its last word holds the `--`. Tried on 2026-12-26 in a throwaway build of `main` at `c36262c3`: `host configure epyc-7502 [Tab]` offered the other three hosts, `host configure epyc-7502 -- [Tab]` and `host configure -- [Tab]` offered none, and Cobra's bash script passed the `--` on. A test inside the process does not see this, only one of the built command.
- **Not told apart:** a flag whose value is itself `--`, such as `--project --`.

## A host is a file in `topology/hosts/`

Read on 2026-12-26, in `main` at `c36262c3`. Paths are under `cli/`.

| Command                                                 | Hosts                   | After `--`                     | Where                                                   |
| ------------------------------------------------------- | ----------------------- | ------------------------------ | ------------------------------------------------------- |
| `host install`, `configure`, `update`, `reboot`, `wipe` | one or more             | `ansible-playbook`'s arguments | `autark8s/cmd/host/play.go:81`                          |
| `host unlock`                                           | one or more             | `ssh`'s options                | `autark8s/cmd/host/unlock.go:29`                        |
| `host passphrase`                                       | one                     | nothing of its own             | `autark8s/cmd/host/passphrase.go:25`                    |
| `host pull`                                             | one                     | nothing of its own             | `autark8s/cmd/host/pull.go:28`                          |
| `host prove mirror`                                     | one                     | nothing of its own             | `autark8s/cmd/host/prove.go:39`                         |
| `hetzner host status`                                   | one                     | nothing of its own             | `autark8s/cmd/hetzner/host/status.go:22`                |
| `hetzner host rescue`, `reset`                          | one, or an IPv4 address | nothing of its own             | `autark8s/cmd/hetzner/host/rescue.go:23`, `reset.go:21` |

`host add` takes a new name. `host capacity`, `hetzner host list` and `hetzner host name` take none.

- **Every command means the same set:** the files `topology/hosts/<host>.yaml`, by their file names.
  - The `host` commands look for the file (`autark8s/cmd/host/play.go:123`, `internal/project/hostpull.go:37`), and `hetzner host status` reads it (`internal/hetzner/host.go:152`).
  - `hetzner host rescue` and `reset` compare the `name` inside the file, and refuse a project where it differs from the file name (`internal/hetzner/name.go:60`).
  - Ansible's inventory is made from the same files at each run (`internal/ansible/inventory.go:27`), so it holds no other host.
- **Some commands refuse some of them.** `hetzner host rescue` and `reset` refuse a host whose region is not `.hetzner` (`internal/hetzner/rescue.go:47`). The `host` commands that run Ansible refuse a project with a host named `all`, `hosts` or `localhost` (`internal/ansible/inventory.go:31`).
- **`hetzner host rescue` and `reset` also reach servers that are not hosts,** by IPv4 address (`internal/hetzner/rescue.go:27`). That list comes from Robot, with the account's secret (`internal/hetzner/robot.go:55`).
- **Listing hosts opens no file.** The names are the folder's file names, as `topology.Clusters` has it for clusters (`internal/topology/topology.go:199`). A host's secrets are elsewhere, in `ansible/inventory/host_vars/`.
- **After `--`, the commands that take one name still take it there:** `host passphrase -- <host>` works, since there `--` only ends the flags.
- **The command tree gives the twelve.** Run on 2026-12-27 on `main` at `cea2ea45`: of the commands under `host` and `hetzner host` that run and accept one argument (Cobra's `ValidateArgs`), all but `host add` take an existing host. A made-up `host future <name>` was found too. One that needs two arguments is found only by trying two.
