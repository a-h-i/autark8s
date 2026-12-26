# Design

Status: draft

What is wanted and why is in [#1435](https://github.com/a-h-i/autark8s/issues/1435). Why it is built this way is in [decisions.md](decisions.md), and the runs it rests on are in [findings.md](findings.md).

## Goals

- Tab offers the project's own names where a command takes one.
- Tab reads the project's files and does nothing else.
- What a command takes, prints and refuses stays as it is.

## How a command gets its completion

A new package, `cli/autark8s/cmd/completion/`, beside `flags/`, `interact/` and `report/`. `cli/README.md` gets its line in the layout and under "Where code goes". It holds:

- **A kind:** a typed value that lists the names of one sort. Iteration 1 has one, `completion.Cluster`, whose lister is `topology.Clusters`.
- **`completion.Names(kind)`:** returns the function Cobra calls on Tab, which offers that kind's names for the command's first argument.

A command sets it as its `ValidArgsFunction`, and nothing else in the command changes:

```go
// cluster sync
Use:               "sync <cluster>",
Args:              cobra.MaximumNArgs(1),
ValidArgsFunction: completion.Names(completion.Cluster),

// cluster patch add, which has a second argument of its own
Use:               "add <cluster> [<name>]",
Args:              cobra.RangeArgs(1, 2),
ValidArgsFunction: completion.Names(completion.Cluster),
```

`Use`, `Args`, `clusterName` and the check that the cluster exists stay as they are. A misspelled kind does not compile. A command that lacks the line fails the test of iteration 1, which goes through all eight.

### What Tab does

1. It finds the project with `flags.ProjectRoot`, the function the command uses: `--project` when it is on the line, else the working folder, upwards. `AUTARK8S_PROJECT` is not read, because the command does not read it.
2. It lists the kind's names. For clusters that lists one folder and opens no file.
3. It offers them, and tells the shell not to add file names.

- **Outside a project,** or when the names can't be listed, it offers nothing and prints no error.
- **After the cluster,** Tab does what it does today: file names, which `cluster tofu <cluster> -- plan -out ...` needs.
- **It never calls `clusterName`, `open` or `tool.For`.** So it reaches no prompt, `mise env`, decryption, network, runtime folder or RAM disk.

One thing an adopter sees change: where a cluster belongs, Tab no longer offers file names.

### What a later iteration adds

None of this is built before the iteration that uses it, and the lines that commands already have stay valid.

| Need                                                        | How it fits                                                                                                                          |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Several names (`host configure`)                            | `completion.Repeated(completion.Host)`, which offers no name twice                                                                   |
| Kinds by position (`component add`)                         | `completion.Names(completion.Cluster, completion.Component)`                                                                         |
| A name that depends on an earlier one (a node of a cluster) | The lister also receives the arguments typed so far, which Cobra already gives                                                       |
| A flag's value (`vswitch add --cluster`)                    | The same kinds, through Cobra's `RegisterFlagCompletionFunc`                                                                         |
| Pass-through after `--`                                     | No names are offered there. With several names [one case](findings.md#cobra-does-not-tell-a-completion-that----was-typed) needs care |
| A choice from the list for a forgotten name                 | A value that says which kind an argument is, since other code can't read that from the function                                      |

## Which cluster

Four places in a project name clusters, and they can differ while a cluster is being added or removed.

| Set                                            | Who means it                                                                                                          | In iteration 1                 |
| ---------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- | ------------------------------ |
| `topology/clusters/<cluster>.yaml`             | `cluster talosconfig`, `runtime-folder`, `kubeconfig`, `tofu`, `sync`, `bootstrap`, `patch add`, `prove public-reply` | Yes: `completion.Cluster`      |
| `kubernetes/<cluster>/`                        | `cluster component add`                                                                                               | No: [question 1](questions.md) |
| `kubernetes/<cluster>/<cluster>.autark8s.yaml` | checks and `update`, never an argument                                                                                | No                             |
| `clusters.<cluster>` in `autark8s.yaml`        | settings, never an argument                                                                                           | No                             |

- **One kind is enough for iteration 1:** its eight commands all mean the topology file.
- **`cluster add` takes a new name,** so nothing is offered.

## Flags stay where they are

Flags work before, between and after the names today, for the commands and for completion. Nothing needs one to move, so no form changes ([the runs](findings.md#flags-work-in-every-position)).

## Iterations

Each ships alone in a patch release. After the first, none needs another, so the order can change.

1. **Cluster names.** Tab offers the project's clusters in the eight commands above, for whoever loads `autark8s completion <shell>`. It holds the package with the cluster kind, and one line on each command. [Scenarios](iterations/1-cluster-names-scenarios.md).
2. **Delivery.** Completion works in an adopter's shell with nothing to set up. Its design is [open](#delivery-is-open).
3. **Host names.** Tab offers hosts, one or several, in the `host` commands and the `hetzner host` commands that take one. It adds the list of a project's hosts, which nothing has today.
4. **`cluster component add`.** Tab offers the cluster, then the component.
5. **Flag values.** Tab offers what `--cluster`, `--host`, `--node`, `--pool`, `--role` and `--only` take.
6. **The other names.** Tab offers vSwitches, admins and OpenTofu roots.
7. **A choice in place of the question.** A forgotten name is picked from the list, several for `host configure`.

### Watch, in iteration 1

- **It builds on `main` after [#1394](https://github.com/a-h-i/autark8s/pull/1394) merges,** which changes `kubeconfig` and `talosconfig` in `access.go`.
- **`docs/cli/autark8s.md` must not change.** `mise run check:cli-docs` shows it.
- **A release note** says what Tab offers, and that `autark8s completion <shell>` loads it until delivery ships.

### Delivery is open

It goes through mise. A spike found three routes, and the maintainer chooses ([question 2](questions.md)):

| Route                                                | What it needs                                                                        |
| ---------------------------------------------------- | ------------------------------------------------------------------------------------ |
| An enter hook in the project's `.mise/autark8s.toml` | No step by the adopter, at the mise version a project already requires               |
| mise's `[completions]`                               | mise 2026.12.9 or later, and `experimental = true`. A new project requires 2026.12.5 |
| mise's `packslip:` backend                           | Signed release manifests, and another backend for the CLI than `github:`             |

## Calls made without the maintainer

1. The package is named `completion`, for what it does.
2. Delivery is second, because each later iteration then reaches every adopter. If its route is not chosen when iteration 1 merges, host names go first.

## Left to the builder

The names inside the package, and how the test's cases are laid out.
