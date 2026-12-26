# Design

Status: draft

What is wanted and why is in [#1435](https://github.com/a-h-i/autark8s/issues/1435). Why it is built this way is in [decisions.md](decisions.md), and the runs it rests on are in [findings.md](findings.md).

## Goals

- Tab offers the project's own names where a command takes one.
- A command declares once what an argument names. Its usage text, its check and its completion follow.
- Tab reads files of the project and does nothing else.
- Everything an adopter types today keeps working, with the same output.

## The declaration

A new package, `cli/autark8s/cmd/argument/`, beside `flags/`, `interact/` and `report/`. `cli/README.md` gets its line in the layout and under "Where code goes".

It holds a **kind**: a sort of thing a project has by name. Iteration 1 has one, `argument.Cluster`.

| A kind holds                    | For a cluster                                                 |
| ------------------------------- | ------------------------------------------------------------- |
| Its name and its prompt         | `cluster`, `the cluster`                                      |
| Its lister                      | `topology.Clusters`                                           |
| Why an unlisted name is refused | the error of `topology.ReadCluster`, so the text has one home |

| A command calls     | To get                                                                         |
| ------------------- | ------------------------------------------------------------------------------ |
| `Usage()`           | `<cluster>`, for its `Use`                                                     |
| `Complete`          | the names, as its `ValidArgsFunction`                                          |
| `Name(cmd, args)`   | the name that was given, or asked for in a terminal. It replaces `clusterName` |
| `Check(root, name)` | nothing when the lister has the name, else the refusal                         |

These are plain Cobra fields and calls. Nothing rewrites a command after it is made.

### Two commands, before and after

`cluster sync`, which asks for a forgotten name:

```go
// before
Use:  "sync <cluster>",
Args: cobra.MaximumNArgs(1),
RunE: func(cmd *cobra.Command, args []string) error {
    cluster, err := clusterName(cmd, args)
    // ...
    env, err := open(cmd, cluster) // topology.ReadCluster, then tool.For

// after
Use:               "sync " + argument.Cluster.Usage(),
Args:              cobra.MaximumNArgs(1),
ValidArgsFunction: argument.Cluster.Complete,
RunE: func(cmd *cobra.Command, args []string) error {
    cluster, err := argument.Cluster.Name(cmd, args)
    // ...
    env, err := open(cmd, cluster) // argument.Cluster.Check, topology.ReadCluster, then tool.For
```

`cluster patch add`, which has a second argument of its own and does not ask:

```go
// before
Use:  "add <cluster> [<name>]",
Args: cobra.RangeArgs(1, 2),
    p.Cluster = args[0]

// after
Use:               "add " + argument.Cluster.Usage() + " [<name>]",
Args:              cobra.RangeArgs(1, 2),
ValidArgsFunction: argument.Cluster.Complete,
    p.Cluster = args[0]
    if err := argument.Cluster.Check(root, p.Cluster); err != nil {
        return err
    }
```

**Turned down:** one call that takes the finished command and sets its usage, completion and check. It can't be half used, but it edits `Use` as text and hides three Cobra fields from whoever reads the command. The test of iteration 1 goes through every command, so one that lacks its completion fails there.

### What a later iteration adds

None of this is built before the iteration that uses it. Commands that already use a kind do not change.

| Need                                                        | How it fits                                                                                                                                                       |
| ----------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| One or more names (`host configure`)                        | A wrapper, `argument.Several(argument.Host)`: `<host>...` in the usage, `Names` in place of `Name`, and no name offered twice                                     |
| A second declared argument (`component add`)                | A function that takes the kinds in order and completes the one at the cursor's position                                                                           |
| A name that depends on an earlier one (a node of a cluster) | That kind's lister also gets the arguments before it. The lister is private to the package                                                                        |
| A flag's value (`vswitch add --cluster`)                    | The same kind, registered with Cobra's `RegisterFlagCompletionFunc`                                                                                               |
| Pass-through after `--`                                     | Stays the command's own text in `Use`, and gets no names. [One case](findings.md#cobra-does-not-tell-a-completion-that---was-typed) needs care with several names |
| Choosing from a list when the name is forgotten             | Inside `Name`, which already has the lister                                                                                                                       |

## Which cluster

Four places in a project name clusters, and they can differ while a cluster is being added or removed.

| Set                                            | Who means it                                                                                                          | In iteration 1          |
| ---------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `topology/clusters/<cluster>.yaml`             | `cluster talosconfig`, `runtime-folder`, `kubeconfig`, `tofu`, `sync`, `bootstrap`, `patch add`, `prove public-reply` | Yes: `argument.Cluster` |
| `kubernetes/<cluster>/`                        | `cluster component add`                                                                                               | No, see below           |
| `kubernetes/<cluster>/<cluster>.autark8s.yaml` | checks and `update`, never an argument                                                                                | No                      |
| `clusters.<cluster>` in `autark8s.yaml`        | settings, never an argument                                                                                           | No                      |

- **One kind is enough for iteration 1:** its eight commands all mean the topology file.
- **`cluster component add` waits for its own iteration.** It accepts any folder under `kubernetes/`, `settings` included, and a cluster with no topology file. Giving it this kind would refuse names it takes today ([question 1](questions.md)).
- **`cluster add` takes a new name,** so nothing is offered.

## What Tab does

1. It finds the project with `flags.ProjectRoot`, the function the command uses: `--project` when it is on the line, else the working folder, upwards. `AUTARK8S_PROJECT` is not read, because the command does not read it.
2. It lists the kind's names, one listing of a folder, and opens no file.
3. It offers them, and tells the shell not to add file names.

- **Outside a project,** or when the folder can't be read, it offers nothing and prints no error.
- **After the cluster,** Tab does what it does today: file names, which `cluster tofu <cluster> -- plan -out ...` needs.
- **`Complete` never calls `Name`, `open` or `tool.For`.** So it reaches no prompt, `mise env`, decryption, network, runtime folder or RAM disk.

## Flags stay where they are

Flags work before, between and after the names today, for the commands and for completion. Nothing in the declaration needs one to move, so no form changes ([the runs](findings.md#flags-work-in-every-position)).

## What could stop working, and how it stays

| Today                                                                          | What could change it                          | How it stays                                                                                                                    |
| ------------------------------------------------------------------------------ | --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| How many arguments a command takes, and Cobra's text for a wrong count         | A count made from the declaration             | Each command keeps its `Args` line                                                                                              |
| `missing <cluster>` outside a terminal, the prompt in one                      | A new way to ask                              | `Name` asks through `interact`, with the same words                                                                             |
| `the project has no cluster gone (<path>)`, `"../dns" is not a cluster's name` | A message of the declaration's own            | The refusal is `topology.ReadCluster`'s                                                                                         |
| A cluster file that is not valid YAML is named at once                         | Taking the lister's yes as enough             | `open` and `cluster tofu` still read the file after the check                                                                   |
| Which error comes first, such as `--hours` before the name                     | A check in Cobra's `Args`, which runs earlier | The check stays inside `RunE`, where it is now                                                                                  |
| `CI` for `ci` on a Mac whose disk ignores case                                 | Refusing what the lister does not have        | An unlisted name is refused by reading its file, so a file that opens passes. From how such disks work, not from a run on a Mac |

A spike with this shape gave the same output and exit code as `main` in [250 of 250 runs](findings.md#the-declaration-changes-no-command), and the CLI's reference page came out the same.

One thing an adopter sees change: where a cluster belongs, Tab no longer offers file names.

## Iterations

Each ships alone in a patch release. After the first, none needs another, so the order can change.

1. **Cluster names.** Tab offers the project's clusters in the eight commands above, for whoever loads `autark8s completion <shell>`. [Scenarios](iterations/1-cluster-names-scenarios.md).
2. **Delivery.** Completion works in an adopter's shell with nothing to set up. Its design is [open](#delivery-is-open).
3. **Host names.** Tab offers hosts, one or several, in the `host` commands and the `hetzner host` commands that take one. It adds the list of a project's hosts, which nothing has today.
4. **`cluster component add`.** Tab offers the cluster, then the component.
5. **Flag values.** Tab offers what `--cluster`, `--host`, `--node`, `--pool`, `--role` and `--only` take.
6. **The other names.** Tab offers vSwitches, admins and OpenTofu roots.
7. **A choice in place of the question.** A forgotten name is picked from the list, several for `host configure`.

### Watch, in iteration 1

- **It builds on `main` after [#1394](https://github.com/a-h-i/autark8s/pull/1394) merges,** which changes `kubeconfig` and `talosconfig` in `access.go`, and `main.go`.
- **`docs/cli/autark8s.md` must not change.** `mise run check:cli-docs` shows it.
- **A release note** says what Tab offers, and that `autark8s completion <shell>` loads it until delivery ships.

### Delivery is open

It goes through mise's own completion support, and a separate spike is finding out how. The design is written from its answers:

- **Which way fits a `github:` tool,** and whether it is still experimental, so that a setting has to be on.
- **Who can turn that on:** the project's `mise.toml`, or only the adopter's own config. "Without setup" depends on it.
- **Which shells it covers,** on Linux and on macOS.
- **What the release must carry:** a file in the archive, a manifest, or only the `autark8s completion` command it has.
- **What an existing project needs,** such as a step of `autark8s update`, and what `mise trust` then asks.
- **Whether it works with shims,** and with a global install outside a project.

## Calls made without the maintainer

1. The package is `cmd/argument/`, not part of `cmd/flags/`, which is for flags.
2. `cluster component add` is not in iteration 1.
3. The number of names is not in the declaration until host names need it: iteration 1 takes one everywhere.
4. Delivery is second, because each later iteration then reaches every adopter ([question 2](questions.md)).

## Left to the builder

The names inside the package, and how the test's cases are laid out.
