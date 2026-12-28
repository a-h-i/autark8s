# Iteration 4: the builder's plan

- `cli/internal/upgrade`: `KubeNode.Kubelet` from `nodeInfo`; `State.Lines(wanted)` adds the `runs Kubernetes` lines when `wanted` is set; `State.Behind(wanted)` and `State.Confirmation(wanted)`.
- `cli/autark8s/cmd/cluster/upgrade.go`: after a success, `Run.Check`, then lines, exit 1 when behind, else the confirmation and `upgraded`. Nothing of it when the context is cancelled.
- Tests: one Go test per scenario in `cluster_upgrade_verify_test.go`; the container test expects scenario 1's lines.
- Pages: procedure, design page, `--help` and generated CLI docs, release note `Changed`; scenarios move to the design page.
- Choice: a node that reports no kubelet version is not "behind", and stops the confirmation line.
