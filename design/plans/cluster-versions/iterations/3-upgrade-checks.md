# Iteration 3: the builder's plan

Builds [the scenarios](3-upgrade-checks-scenarios.md). Removed before the merge.

## Files

- `cli/internal/upgrade/health.go`: the two reads, `Etcd` (each control plane's services) and `Nodes` (Kubernetes' nodes).
- `cli/autark8s/cmd/cluster/health.go`: the findings as lines, named from the cluster's file.
- `cli/autark8s/cmd/cluster/upgrade.go`: when the check runs, the halfway line, the carry-on line.
- `cli/autark8s/cmd/cluster_upgrade_health_test.go`, and the reads added to the fake `talosctl`.

## Steps

1. Go tests of the scenarios, seen failing, then the reads and the lines.
2. The container test's two fault cases.
3. The pages and the release note.
4. The live run of scenario 7.

## What could bite

- A failed `kubectl` prints an empty list and exits 1: the exit status comes first.
- A tool's error text reaching a line: the reasons are our own words.
- A read that hangs: one limit for each, ended at once by Ctrl-C.

## Choices

- A reason is one of: no answer within the limit, the tool failed, no kubeconfig, an answer that is not understood.
- One 20 s limit covers the kubeconfig and `kubectl get nodes` together.
- Only a finding of a fault changes the carry-on line, never a `could not read` one.
