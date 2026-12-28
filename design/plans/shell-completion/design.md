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

| Need                                                        | How it fits                                                                                     |
| ----------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| A name that depends on an earlier one (a node of a cluster) | The lister also receives the arguments typed so far, which Cobra already gives                  |
| A flag's value (`vswitch add --cluster`)                    | The same kinds, through Cobra's `RegisterFlagCompletionFunc`, whatever arguments are typed      |
| A choice from the list for a forgotten name                 | A value that says which kind an argument is, since other code can't read that from the function |

## Flags stay where they are

Flags work before, between and after the names today, for the commands and for completion. Nothing needs one to move, so no form changes ([the runs](findings.md#flags-work-in-every-position)).

## Iterations

Each ships alone in a patch release. None needs another, so the order can change. Iterations 1, cluster names, 2, [delivery through mise](../../the-project-model.md#mise-delivers-it), 3, [host names](../../the-project-model.md#the-shell-completes-a-projects-names), and 4, [`cluster component add`](../../the-project-model.md#the-shell-completes-a-projects-names), are built.

5. **Flag values.** Tab offers what `--cluster`, `--host`, `--node`, `--pool`, `--role`, `--data`, `--only` and `--skip` take ([scenarios](iterations/5-flag-values-scenarios.md)).
6. **The other names.** Tab offers vSwitches, admins and OpenTofu roots.
7. **A choice in place of the question.** A forgotten name is picked from the list, several for `host configure`.
