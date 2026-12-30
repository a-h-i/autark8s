# Findings

What the plan rests on, read from the code at `b255d1f3`. Paths are below `cli/internal/`, and `cmd/` is `cli/autark8s/cmd/`.

## Where a name comes in

Built: every entry takes the rule from `topology` ([the project model](../../the-project-model.md#names-of-clusters-hosts-and-vswitches)).

## What a plan of the module reads

`tofu/modules/topology/main.tf` reads the cluster (`:11`), the settings (`:15`), every host file (`:36`), every other cluster (`:72`) and every vSwitch file (`:78`, `:183`). It refuses in `outputs.tf`: an ID used twice (`:39`), a cluster on two vSwitches (`:43`), a VLAN used twice (`:51`), a VM on a host that is not listed (`:90`), a host with no file (`:94`).

`cluster sync` returns before its plan for `--check` and `--files-only` (`cmd/cluster/sync.go:77`).

## Rules with more than one owner

| Rule                                     | Owners                                                                                                                                                                              |
| ---------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Two vSwitches, or one cluster on two     | `project/vswitch.go:69`, `project/switch_refresh.go:136`, `ansible/inventory.go:246`, `topology/topology.go:378`, the module                                                        |
| A host has no file                       | `ansible/inventory.go:286` and the module, for every listed host; `entail/storage.go:86`, only for the host of a data disk; `project/cluster.go:92`, for the hosts of a new cluster |
| A VM on a host the cluster does not list | `ansible/inventory.go:300`, the module                                                                                                                                              |
| An issuer the settings do not declare    | `entail/dns.go:347`. It needs only the declared names, so they can be passed to `topology`                                                                                          |

## Settings readers left to move

Production code outside `project` that decodes `autark8s.yaml` itself. Iteration 6 is finished when this table is empty.

| Reader                        | Reads                                        |
| ----------------------------- | -------------------------------------------- |
| `trustroots/trustroots.go:33` | `trust.roots`                                |
| `ansible/inventory.go:164`    | The settings the hosts' group variables take |

Inside `project`, the ingest (`project/ingest.go:92`) and the certificates (`project/certificates.go:88`) open the file again beside `ReadSettings`. They join it when their section moves.

These stay: `update`'s readers of old layouts, `check.d/trust-roots.sh`, and the module.

## Faults found and not fixed

Found while writing the scenarios of iteration 2, at `c4763043`. Neither is part of an iteration, and each needs a fix of its own.

- **A backslash breaks the OpenTofu starters.** `--modules` and `--state-s3-endpoint` go as they are into quoted HCL text (`project/tofu/main.tf.tmpl:21`, `:29`, `project/tofu/versions.tf.tmpl:11`), and their checks let a backslash through (`project/tofu.go:53`, `project/state.go:46`). `cluster add` succeeds, and `autark8s check --only tofu-fmt` then fails with `Invalid escape sequence`.
- **An admin called `123`.** `autark8s admin add 123 --age <key>` leaves an `autark8s.yaml` that fails `topology-schema`, because the key is written without quotes (`project/admin.go:389`, `yamledit/yamledit.go:144`).
