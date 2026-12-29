# Findings

What the plan rests on, read from the code at `b255d1f3`. Paths are below `cli/internal/`, and `cmd/` is `cli/autark8s/cmd/`.

## Where a name comes in

Every place iteration 1 must reach, for the names of clusters, hosts and vSwitches.

**The rule today** is `checkName` (`project/host.go:84`), and the same pattern in three schemas. `topology.IsName` (`topology/topology.go:51`) is weaker: it only refuses a path.

### Names a person gives

| Entry                                                             | Checked today                                                                                                                             | After                                                                 |
| ----------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| A cluster, through `ReadCluster`                                  | `IsName` (`topology/topology.go:164`)                                                                                                     | The rule and the identity, in the lookup                              |
| A host, through `ReadHost` and `ReadHostAddress`                  | `IsName` (`topology/topology.go:320`)                                                                                                     | The same                                                              |
| A vSwitch, through `ReadSwitch`                                   | `checkName`, and the file's `name` (`project/switch_refresh.go:70`)                                                                       | The same rule, from `topology`                                        |
| `hetzner vswitch`                                                 | `CheckSwitchName` (`hetzner/vswitch.go:182`, `:224`)                                                                                      | The same rule, from `topology`                                        |
| The host plays, `host unlock`, `host passphrase`                  | `CheckHostName` (`cmd/host/play.go:129`), `checkName` (`project/passphrase.go:65`, `:114`)                                                | The same rule, from `topology`                                        |
| `host pull`                                                       | `checkName` (`project/hostpull.go:34`)                                                                                                    | The lenient read, which holds the rule and the identity               |
| `host remove`, its host                                           | `IsName`, and that the file is in the folder (`hostremoval/look.go:32`, `:35`). With no VMs the file is never read                        | The rule and the identity, before any state is read                   |
| `host remove --move <cluster>/<vm>=<host>`, the destination       | That the file is in the folder (`hostremoval/decide.go:157`), for a flag and for an answer at the prompt (`cmd/host/remove.go:141`)       | The same: a flag before any state is read, an answer when it is typed |
| `host remove --move` and `--destroy`, the cluster                 | That the file is in the folder (`hostremoval/decide.go:149`)                                                                              | The same, with the clusters of the folder                             |
| `hetzner host status`                                             | `IsName` (`hetzner/host.go:151`), and the identity (`:154`)                                                                               | The rule                                                              |
| `host prove mirror`                                               | `CheckHostName`, and that the file exists (`cmd/host/prove.go:46`)                                                                        | The lookup, with the identity, before the shell runs                  |
| `cluster add`, `host add`, `vswitch add` and the parts they write | `checkName` (`project/cluster.go:55`, `:75`, `clusteradd.go:118`, `host.go:56`, `vswitch.go:40`, `:48`, `tofu.go:49`, `kubernetes.go:47`) | The same rule, from `topology`                                        |

`ReadCluster` serves the most commands: `cmd/cluster/access.go:42` and `:215`, `upgrade.go:59`, `gap.go:28`, `signal.go:232`; `access/access.go:113` and `oidc.go:45`; `bootstrap/build.go:71`; `component/openbao.go:36`; `dns/cluster.go:35`; `entail/entail.go:153`; `project/component.go:53`, `patch.go:35`, `vswitch.go:65`. `ReadHost` and `ReadHostAddress` serve `cmd/host/unlock.go:58`, `dns/cluster.go:51`, `entail/storage.go:86`, `project/cluster.go:92`, `hostpull.go:38` and `hostremoval/look.go:53`.

### Places that read a folder

A wrong name is one that breaks the rule, or that is not the file's. Listing file names goes on past it. Taking a fact from the file does not.

| Place                                                         | What it needs                                         | A file with a wrong name, after iteration 1                                                                                                                                                                                                                                                                                                                            |
| ------------------------------------------------------------- | ----------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `topology/topology.go:254` (`ClusterIDs`)                     | The ID of every cluster                               | Refused: the ID is a fact from the file                                                                                                                                                                                                                                                                                                                                |
| `topology/topology.go:386` (`VSwitches`)                      | IDs, VLANs, clusters                                  | Refused, for the same reason. The refresh refuses another name already (`project/switch_refresh.go:142`)                                                                                                                                                                                                                                                               |
| `ansible/inventory.go:77`                                     | Everything                                            | Refused, as today                                                                                                                                                                                                                                                                                                                                                      |
| `hetzner/identity.go:64`                                      | The identity of every host                            | As today: a `broken` row in the list, a refusal before a write                                                                                                                                                                                                                                                                                                         |
| `cmd/cluster/signal.go:226`                                   | A row per cluster                                     | A `broken` row                                                                                                                                                                                                                                                                                                                                                         |
| `project/component.go:65`                                     | Every cluster's name, written for LGTM                | Refused when the component takes the names: it writes them into a file                                                                                                                                                                                                                                                                                                 |
| `cmd/observability/observability.go:162`                      | Every cluster on Flux, whose files it writes          | Refused with the other reasons, which it already collects                                                                                                                                                                                                                                                                                                              |
| `cmd/observability/observability.go:233`                      | File names for a printed next step                    | Still printed                                                                                                                                                                                                                                                                                                                                                          |
| `hostremoval/room.go:48`                                      | The memory, CPUs and pools of each host a VM moves to | Only the files of the destinations, already looked up, go into the calculation, with every cluster for what its VMs take. Today every host but the removed one goes in, and the figures are kept by the `name` inside each file (`capacity/capacity.sh:18`). So a second file that claims a destination's name can replace its figures, and a move without room passes |
| `hostremoval/look.go:27`                                      | The hosts there are                                   | Listed. The host and the destinations are looked up                                                                                                                                                                                                                                                                                                                    |
| `hostremoval/look.go:38`, `hostremoval/room.go:52`            | Which clusters use the host, and the room             | Refused, before any state is read                                                                                                                                                                                                                                                                                                                                      |
| `tofu/tofu.go:54`                                             | Whether a root is a cluster's: the file name only     | Still opened: `tofu <root>` keeps its own rule                                                                                                                                                                                                                                                                                                                         |
| `cmd/completion/completion.go:172`                            | The VMs of every cluster                              | The file is skipped. Today one failed read (`:178`) empties the whole list, so the strict lookup alone would take away the other clusters' VMs                                                                                                                                                                                                                         |
| `update/host_setting.go:24`, `update/cluster_resolvers.go:29` | Old layouts                                           | As today                                                                                                                                                                                                                                                                                                                                                               |

### Places that parse bytes or test for a file themselves

| Place                                                       | After iteration 1                                                                                                  |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `cmd/cluster/signal.go:117`, `:151`, `entail/entail.go:166` | The identity of the bytes is checked, and in `signal.go`, which opens the file with no lookup before, the name too |
| `project/clusteradd.go:204`, `hostremoval/edit.go:52`       | Nothing: they read back what the command itself made                                                               |
| `hostremoval/look.go:67`                                    | The identity of the bytes, before `tofu` runs. The shape waits for iteration 4                                     |
| `hetzner/vswitch_sync.go:66`, `:74`                         | The rule from `topology`. It refuses another `name` already                                                        |
| `project/secret.go:90`                                      | The lookup, for the cluster in the path of `secret new`                                                            |
| `entail/alloy.go:116`                                       | Nothing until iteration 3, which holds the ingest's cluster to the rule                                            |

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
