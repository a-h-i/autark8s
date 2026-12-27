# Iteration 2: builder's plan

Scenarios: [2-sync-guards-the-gap-scenarios.md](2-sync-guards-the-gap-scenarios.md).

## Files

- `cli/internal/tofu/machines.go`: from a plan, the nodes it adds, those it changes beyond the version, and whether the cluster is new.
- `cli/internal/upgrade/running.go`: the Kubernetes versions each node's machine config names, asked at once with a limit.
- `cli/autark8s/cmd/cluster/gap.go`: the rule and the three texts. `sync.go` calls it after the DNS refusal and prints the line.

## Steps

1. Tests for the scenarios in `cli/autark8s/cmd/cluster_sync_gap_test.go`, seen failing, then the code.
2. `tests/e2e/upgrade.sh`: `sync` extended; `config`, `node`, `after` added.
3. Pages, `--help`, release note.
4. Live proof on `barn`.

## Choices

- Nodes the plan only creates are not asked: they don't exist yet. A replaced node is asked at the file's address.
- With no control plane answering, the line is printed where the line of the bump is, also when the plan makes every control plane and none is asked.
