# Iteration 4, the builder's plan

The [scenarios](4-passwords-scenarios.md) say what is wanted. This is how it is built, and it is removed before the merge.

## Files

- `cli/internal/entail/passwords.go`: who writes to the project's own ingest, which of them lack a password, and the ingest's list. Part of `entail.Plan`, as the TSIG keys are.
- `cli/internal/entail/alloy.go`: a writer without a password gets the remote writer where a password will be made; the address the settings file had is compared.
- `cli/internal/secrets`: a random password, and a whole file opened.
- `cli/internal/ansible/ansible.go`: a variables folder that `BeforeRun` makes reaches the play.
- `cli/autark8s/cmd/report/passwords.go`: what a person is told. The commands `cluster sync`, `signal add`, `add`, `component add`, `observability set`, `host add`, `install` and `configure` call the two.

## Steps

1. The derivation without a key: `cluster sync --check` fails on a writer without a password.
2. The list, from a sync of the writer and of the ingest's cluster (1, 6, 7, 9), and LGTM added (2).
3. `observability set` and the named credentials (2, 5, 11, 12).
4. The hosts (3, 8), and the name `hosts` (10).
5. Pages, release note, plan.

## What could bite

- A Secret written with `data` instead of `stringData`: read as empty, its password would be overwritten.
- No key: every comparison is skipped in silence unless a password was made.
- A run that stops between the two files: the next sync brings the list in line, since the list follows the writer.
- A list that is missing although LGTM runs: made whole or not at all.
- A cluster that is named `hosts` already.

## Choices

- A new list has every writer, also from a sync of one cluster.
- The tenant runbook is named only once the ingest has a receiver: before that, adding LGTM writes the cluster's Alertmanager config itself.
