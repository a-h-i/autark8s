# Design

Status: approved 2026-12-26

What is wanted and why is in [#1435](https://github.com/a-h-i/autark8s/issues/1435). Why it is built this way is in [decisions.md](decisions.md), and the runs it rests on are in [findings.md](findings.md).

## Goals

- Tab offers the project's own names where a command takes one.
- Tab reads the project's files and does nothing else.
- What a command takes, prints and refuses stays as it is.

## How a command gets its completion

As [the project model](../../the-project-model.md#the-shell-completes-a-projects-names) says. What follows is what the other iterations add to it.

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

`completion.Cluster` lists the topology's clusters. `cluster component add` takes a folder under `kubernetes/` instead, so it has no completion until iteration 4 moves it to the topology's. `cluster add` takes a new name, so nothing is offered.

## Flags stay where they are

Flags work before, between and after the names today, for the commands and for completion. Nothing needs one to move, so no form changes ([the runs](findings.md#flags-work-in-every-position)).

## Iterations

Each ships alone in a patch release, [delivery included](decisions.md#delivery-ships-in-a-patch-release-second). None needs another, so the order can change. Iteration 1, cluster names, is built.

2. **Delivery.** Completion works in an adopter's shell inside a project, through mise. [Its design](#delivery-through-mise).
3. **Host names.** Tab offers hosts, one or several, in the `host` commands and the `hetzner host` commands that take one. It adds the list of a project's hosts, which nothing has today.
4. **`cluster component add`.** Tab offers the topology's clusters, then the component. The command takes only those clusters. Today it takes any folder under `kubernetes/`, and writes into one that is no cluster ([#1439](https://github.com/a-h-i/autark8s/issues/1439)). A release note says that a cluster with no topology file is refused.
5. **Flag values.** Tab offers what `--cluster`, `--host`, `--node`, `--pool`, `--role` and `--only` take.
6. **The other names.** Tab offers vSwitches, admins and OpenTofu roots.
7. **A choice in place of the question.** A forgotten name is picked from the list, several for `host configure`.

### Delivery through mise

mise loads a tool's completion itself when a project's config declares it under `[completions]`. The facts are from [a spike](findings.md#mise-delivers-completion-through-completions).

- **Outcome:** in a project, with `mise activate`, Tab completes `autark8s` in bash, zsh and fish, and the adopter adds nothing to their shell's files.
- **What a project gets:** a new file in `.mise/conf.d/`, which `autark8s init` writes and `autark8s update` [writes whole each time](decisions.md#autark8s-owns-the-completion-file):

  ```toml
  [settings]
  experimental = true

  [completions]
  autark8s = "autark8s completion {shell}"
  ```

- **`min_version` rises** from 2026.12.5 to 2026.12.18. `[completions]` needs 2026.12.9, and the later ones fix it.

What an adopter meets:

- **An older mise is refused** in the project until they upgrade it, so the release note says so and names the version.
- **`experimental = true` turns on every experimental feature of mise in the project.** Tab then also completes other tools that mise's registry has completions for, such as `kubectl` and `helm`.
- **With shims, nothing completes.** There, `mise completion <shell> --tool autark8s --install` does it once by hand.
- **bash needs bash-completion.** Without it, Tab after `autark8s` prints an error. zsh and fish need nothing more, and zsh works without `compinit` in its files.

Watch:

- **Never put these lines in `.mise/autark8s.toml`.** mise rejects `settings` and `completions` in an included file, and the project's whole config then fails to load.
- **`design/mise.md` rules out `conf.d`** for the tools' file, because mise writes a second `mise.lock` beside it. The spike saw none for this file, which pins no tool. The page gets that exception.

Not tried by the spike, and to be settled before or in the build:

- macOS;
- a real `autark8s update` from an older release;
- Tab at the mise versions between 2026.12.5 and 2026.12.18, which `min_version` refuses.

## Calls made without the maintainer

1. `min_version` goes to 2026.12.18, not to 2026.12.9, as the spike advises.
