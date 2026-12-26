Status: approved 2026-12-25

# A failed command leaves no other cluster in the shell: scenarios

Iteration 3 of [the plan](../design.md#3-a-failed-command-leaves-no-other-cluster-in-the-shell).

## Scenarios

**The kubeconfig comes from whichever control plane answers**

- **Given** a cluster with three control planes, the first by name lost
- **When** I run `eval "$(autark8s cluster kubeconfig <cluster>)"`
- **Then** `kubectl` reaches that cluster
- **Level:** live, one command added to the `lost3` stage between the loss and the replacement, since only a real control plane shows that it answers for itself at `127.0.0.1`

**A failed command leaves the shell on no cluster**

- **Given** a shell set up for another cluster
- **When** `cluster kubeconfig`, with or without `--oidc`, or `cluster talosconfig` fails
- **Then** it prints its usual line with `/dev/null` as the path, and still exits with an error and says why
- **Level:** a Go test of the built command (`cli/autark8s/main_test.go`), with a cluster the project does not have and with a mistyped flag. Neither needs a stub, a key or a cluster

## How they are shown

Each outcome fits in a line, so no separate acceptance test is written. The builder's test and the live run state it, and review reads them against the scenarios.

## Not covered

- **What `kubectl` and `talosctl` do with `/dev/null`:** that is theirs, not ours. Both were run for the plan, `kubectl` 1.37.3 and `talosctl` 1.14.7, and neither reached the config in the home folder.
- **That the request names `127.0.0.1`:** a test of the argument would repeat the code. The live run shows what it is for.
- **Ctrl-C, and an `autark8s` that is not on `PATH`:** the command can't print for either ([the plan](../design.md#a-failed-command-print-a-config-that-reaches-nothing)).
- **What success prints:** it does not change.
