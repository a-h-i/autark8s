# Design

Status: draft

The problem is in [#1061](https://github.com/a-h-i/autark8s/issues/1061). Why it is built this way is in [decisions.md](decisions.md).

## Goals

- A command that fails leaves no other cluster in the shell.
- Losing one control plane does not take `cluster kubeconfig` away.

## Iterations

### 3. A failed command leaves no other cluster in the shell

[#1061](https://github.com/a-h-i/autark8s/issues/1061). Its scenarios are in [3-failed-command-scenarios.md](iterations/3-failed-command-scenarios.md), and what the maintainer has to decide is in [questions.md](questions.md).

- **Outcome:** `cluster kubeconfig` works while any control plane answers, and after a failed `kubeconfig` or `talosconfig` command, `kubectl` or `talosctl` reaches no cluster.
- **Holds:** one argument in the kubeconfig request, one line printed on failure, and pages without their workaround.

#### The two faults

- **`cluster kubeconfig` fails while the first control plane by name is down.** `Certificate.Talosconfig` (`cli/internal/access/access.go`) names that one as the only node, and `access.Kubeconfig` runs `talosctl kubeconfig` without naming another. Seen in [a run](https://github.com/a-h-i/autark8s/issues/1061#issuecomment-7980746903), where the same request to a control plane that runs worked at once.
- **A failed command leaves the shell on another cluster.** Both commands (`cli/autark8s/cmd/cluster/access.go`) return an error before they print anything. Seen with the built command and a cluster the project does not have: `KUBECONFIG` stays as it was, and `TALOSCONFIG` becomes empty, so `talosctl` uses `~/.talos/config`.

#### The kubeconfig request: ask the control plane that answers

`access.Kubeconfig` adds `--nodes 127.0.0.1` to its `talosctl kubeconfig`. The API proxy passes the connection to a control plane that is up. That one takes `127.0.0.1` as itself, so no other node has to be up.

- **From Talos's source at v1.14.7, not from a run:** a control plane forwards the request to the address it is given (`apid`'s `director.go`), its certificate names `127.0.0.1` (`api_cert_sans.go`), and its firewall accepts the loopback before any other rule (`nftables_chain_config.go`).
- **`cluster bootstrap`, `cluster prove` and the volumes warning of `cluster sync`** use the same function, so they get the fix too.
- **The talosconfig that `cluster talosconfig` makes keeps the first control plane as its node.** With `127.0.0.1` there, a `talosctl reboot` without `-n` would reboot whichever control plane took the connection.

Alternatives:

- **Ask each control plane in turn:** rests on nothing new, but needs a loop and a time limit for each try, since a dead address can hang. It is the fallback if the live run refuses `127.0.0.1`.
- **Sign the kubeconfig on the workstation, from the Kubernetes CA in the secrets file:** needs no node at all. But the CLI would decrypt that CA's key, which it never does today, and `cluster bootstrap` would need a wait of its own. It would help only when no control plane answers, and then `kubectl` has nothing to reach.

#### A failed command: print a config that reaches nothing

When it fails, each command prints the same shape as when it works, with `/dev/null` as the path. The error on stderr and the exit code stay as they are.

| The adopter types                                                        | On failure, stdout is         | The shell is left with  | The next command says                                                |
| ------------------------------------------------------------------------ | ----------------------------- | ----------------------- | -------------------------------------------------------------------- |
| `eval "$(autark8s cluster kubeconfig <cluster>)"`                        | `export KUBECONFIG=/dev/null` | `KUBECONFIG=/dev/null`  | `kubectl`: `The connection to the server localhost:8080 was refused` |
| the same with `--oidc`                                                   | the same                      | the same                | the same                                                             |
| `export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"`         | `/dev/null`                   | `TALOSCONFIG=/dev/null` | `talosctl`: `failed to open config file "": EOF`                     |
| `talosctl --talosconfig "$(autark8s cluster talosconfig <cluster>)" ...` | `/dev/null`                   | no change               | the same                                                             |

- **It holds for every failure of the command,** a mistyped flag too. That one is refused before the command's own code runs, so the line is printed where the CLI handles a command's error (`cli/autark8s/main.go`), not in each `return`.
- **To get the shell back,** the adopter fixes what the error names and runs the same line again.
- **A failed command still does not touch the files in the cluster's folder.**

Alternatives:

- **Print the path in the cluster's own folder:** a config fetched earlier would go on working. But when there is none, `talosctl` skips a `TALOSCONFIG` that does not exist and uses `~/.talos/config`, which may be another cluster's.
- **Leave the commands, and put `export KUBECONFIG=/dev/null` on every page:** it protects only who copies the whole block, and the pages use the command in some 40 places.

What it does not cover: Ctrl-C, where an interactive bash drops the whole line and the shell keeps its config, and an `autark8s` that is not on `PATH`.

#### The pages

- **The workaround goes,** if the maintainer agrees ([questions.md](questions.md)). The `/dev/null` lines and the guarded `config="$(...)" && export TALOSCONFIG="$config"` become the two plain lines of the table, in:
  - `docs/runbooks/`: `move-a-control-plane.md`, `replace-a-control-plane-while-etcd-has-quorum.md`, `restore-etcd-after-quorum-is-lost.md`, `recover-every-control-plane-with-a-snapshot.md` and `recover-every-control-plane-without-a-snapshot.md`;
  - `docs/procedures/`: `take-an-etcd-snapshot.md`, `start-etcd-from-a-snapshot.md` and `remove-a-worker.md`;
  - `docs/troubleshooting/control-plane-failed.md` and `docs/concepts/etcd-and-quorum.md`.
- **The end-to-end stages that run those blocks** change with them: `cluster`, `lost`, `lost3`, `rebuild`, `restore` and `worker`.
- **The help of both commands,** and `docs/cli/autark8s.md` made from it, says what a failure prints. A release note says it too.

#### Watch

- **The guarded form is unsafe without the `/dev/null` line above it:** on failure it skips the `export`, and the shell stays on the old cluster. Both go in one edit, or neither.
- **`move-a-control-plane.md` fetches the kubeconfig with `talosctl -n <old ip>`,** a workaround for the first fault. It becomes the plain `eval`.
- **Where a page sets `KUBECONFIG=/dev/null` early and fetches a kubeconfig much later,** check that no `kubectl` runs in between.
