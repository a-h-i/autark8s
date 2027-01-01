# Design

Status: approved 2027-01-01

Why it is so, and what was rejected, is in [decisions.md](decisions.md).

## Goals

- `PASS` means that the check looked at everything it should.
- A slow or dead network holds up only the checks that need it, and ends in a message that says what to do.

## The parts

| Part                                                 | Does                                                                                                   |
| ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| The runner, `cli/internal/check`                     | Prepares what the chosen checks read, runs them within a limit, and hands each result to one collector |
| The collector, in `cli/autark8s/cmd/check.go`        | Is the only one that prints                                                                            |
| The downloads, in `release`, `platform` and `lib.sh` | Each have a time limit and one owner of the retry                                                      |

## The runner

Built: [project-checks.md](../../project-checks.md) says how it works.

## The downloads

Built: [project-checks.md](../../project-checks.md#downloads) says how they end.

## Iterations

Each is one pull request, and 3 builds on 2.

1. **Topology rules through the facade.** Built, as [topology.md](../../../docs/project/topology.md#rules-on-where-the-vms-are) says.
2. **The runner.** Built, as [project-checks.md](../../project-checks.md) says.
3. **The downloads.** Built, as [project-checks.md](../../project-checks.md#downloads) says.

## Calls made without the maintainer

1. Three more faults stay with OpenTofu: a cluster on a vSwitch without a `vlan`, more than 32 MACs on a vSwitch port, and more than nine hosts. Each would be one more rule of the same kind, added when someone meets it.
2. The download of a new CLI by `autark8s update` has no time limit either. It is not a check, so it is left out here.
