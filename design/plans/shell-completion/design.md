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

| Set                                            | Who means it                                                                                                          | In iteration 1                             |
| ---------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- | ------------------------------------------ |
| `topology/clusters/<cluster>.yaml`             | `cluster talosconfig`, `runtime-folder`, `kubeconfig`, `tofu`, `sync`, `bootstrap`, `patch add`, `prove public-reply` | Yes: `completion.Cluster`                  |
| `kubernetes/<cluster>/`                        | `cluster component add`                                                                                               | No: iteration 4 moves it to the topology's |
| `kubernetes/<cluster>/<cluster>.autark8s.yaml` | checks and `update`, never an argument                                                                                | No                                         |
| `clusters.<cluster>` in `autark8s.yaml`        | settings, never an argument                                                                                           | No                                         |

- **One kind is enough for iteration 1:** its eight commands all mean the topology file.
- **`cluster add` takes a new name,** so nothing is offered.

## Flags stay where they are

Flags work before, between and after the names today, for the commands and for completion. Nothing needs one to move, so no form changes ([the runs](findings.md#flags-work-in-every-position)).

## Iterations

Each ships alone in a patch release, except perhaps delivery ([question 1](questions.md)). After the first, none needs another, so the order can change.

1. **Cluster names.** Tab offers the project's clusters in the eight commands above, for whoever loads `autark8s completion <shell>`. It holds the package with the cluster kind, and one line on each command. [Scenarios](iterations/1-cluster-names-scenarios.md).
2. **Delivery.** Completion works in an adopter's shell inside a project, through mise. [Its design](#delivery-through-mise).
3. **Host names.** Tab offers hosts, one or several, in the `host` commands and the `hetzner host` commands that take one. It adds the list of a project's hosts, which nothing has today.
4. **`cluster component add`.** Tab offers the topology's clusters, then the component. The command takes only those clusters. Today it takes any folder under `kubernetes/`, and writes into one that is no cluster ([#1439](https://github.com/a-h-i/autark8s/issues/1439)). A release note says that a cluster with no topology file is refused.
5. **Flag values.** Tab offers what `--cluster`, `--host`, `--node`, `--pool`, `--role` and `--only` take.
6. **The other names.** Tab offers vSwitches, admins and OpenTofu roots.
7. **A choice in place of the question.** A forgotten name is picked from the list, several for `host configure`.

### Watch, in iteration 1

- **It builds on `main` after [#1394](https://github.com/a-h-i/autark8s/pull/1394) merges,** which changes `kubeconfig` and `talosconfig` in `access.go`.
- **`docs/cli/autark8s.md` must not change.** `mise run check:cli-docs` shows it.
- **A release note** says what Tab offers, and that `autark8s completion <shell>` loads it until delivery ships.

### Delivery through mise

mise loads a tool's completion itself when a project's config declares it under `[completions]`. The facts are from [a spike](findings.md#mise-delivers-completion-through-completions).

- **Outcome:** in a project, with `mise activate`, Tab completes `autark8s` in bash, zsh and fish, and the adopter adds nothing to their shell's files.
- **What a project gets:** a new file in `.mise/conf.d/`, which `autark8s init` writes and `autark8s update` adds:

  ```toml
  [settings]
  experimental = true

  [completions]
  autark8s = "autark8s completion {shell}"
  ```

- **`min_version` rises** from 2026.12.5 to 2026.12.18. `[completions]` needs 2026.12.9, and the later ones fix it.

What an adopter meets:

- **An older mise is refused** in the project until they upgrade it, so the release note says so. [Question 1](questions.md) is which release may carry that.
- **`experimental = true` turns on every experimental feature of mise in the project.** Tab then also completes other tools that mise's registry has completions for, such as `kubectl` and `helm`.
- **With shims, nothing completes.** There, `mise completion <shell> --tool autark8s --install` does it once by hand.
- **The shell needs its own completion set up:** bash needs bash-completion. That zsh needs `compinit` was seen with the enter hook only. The set-up page says what holds.

Watch:

- **Never put these lines in `.mise/autark8s.toml`.** mise rejects `settings` and `completions` in an included file, and the project's whole config then fails to load.
- **`design/mise.md` rules out `conf.d`** for the tools' file, because mise writes a second `mise.lock` beside it. The spike saw none for this file, which pins no tool. The page gets that exception.

Not tried by the spike, and to be settled before or in the build:

- macOS;
- a real `autark8s update` from an older release;
- the mise versions between 2026.12.5 and 2026.12.18.

## Calls made without the maintainer

1. The package is named `completion`, for what it does.
2. `min_version` goes to 2026.12.18, not to 2026.12.9, as the spike advises.

## Left to the builder

The names inside the package, and how the test's cases are laid out.
