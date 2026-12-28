Status: draft

# Flag values: scenarios

Iteration 5 of [the plan](../design.md#iterations). Two choices are open in [the decisions](../decisions.md#flag-values).

## What Tab gives today

Every flag of the command tree that takes a value, on `main` at `7d80b0d9`: 45, of which `init --checkout` exists only in a development build. Three are completed, ten are missing, and 32 stay as they are.

| Flag                                                       | Takes                                    | Tab today  | This iteration  |
| ---------------------------------------------------------- | ---------------------------------------- | ---------- | --------------- |
| `observability set --cluster`                              | a cluster                                | clusters   | –               |
| `host remove --destroy`                                    | a VM of the host                         | VMs        | –               |
| `host remove --move`                                       | a VM of the host, then another host      | both       | –               |
| `vswitch add --cluster`, repeated                          | a cluster                                | file names | clusters        |
| `cluster add --host`, repeated                             | a host                                   | file names | hosts           |
| `cluster patch add --pool`                                 | a node pool of the cluster               | file names | its node pools  |
| `cluster patch add --node`                                 | a VM of the cluster                      | file names | its VMs         |
| `cluster patch add --role`                                 | `controlplane`, `worker`                 | file names | the words       |
| `cluster add --data`                                       | `internal`, `customer`                   | file names | the words       |
| `cluster bootstrap --only`                                 | `cni`, `security`, `flux`                | file names | the words       |
| `cluster talosconfig --role`                               | a Talos role, of nine                    | file names | the roles       |
| `check --only`, repeated                                   | a check                                  | file names | built-in checks |
| `check --skip`, repeated                                   | a check                                  | file names | built-in checks |
| `host prove mirror --degraded`                             | a drive of the host's system array       | file names | nothing new     |
| `cluster add --storage-pool`                               | a volume group of the first `--host`     | file names | nothing new     |
| [7 that take a path](#the-flags-that-stay-as-they-are)     | a file or a folder                       | file names | nothing new     |
| [17 that take free text](#the-flags-that-stay-as-they-are) | an address, a version, a key, a new name | file names | nothing new     |
| [6 that take a number](#the-flags-that-stay-as-they-are)   | a number                                 | file names | nothing new     |

Of the ten, `check --only` is the one the runbooks and procedures use most.

## Scenarios

**Tab offers the project's names for a flag**

- **Given** a project with the clusters `ci` and `production` and the hosts `atlas` and `borealis`
- **When** I press Tab after `autark8s vswitch add ingress --cluster`, or after `autark8s cluster add mon --host`
- **Then** I am offered the two clusters, or the two hosts
- **Proof:** one line each in the existing test of the built command

**Tab offers no name twice for a flag that repeats**

- **Given** the same project, and `autark8s cluster add mon --host atlas` typed
- **When** I press Tab after another `--host`
- **Then** I am offered `borealis`, and not `atlas`
- **Proof:** a unit test in the completion package
- **Open:** [the first question](../decisions.md#does-a-repeated-flag-offer-a-name-again)

**Tab offers the node pools and the VMs of the cluster I typed**

- **Given** a project where `ci` has the node pools `controlplane` and `runners`, and another cluster has others
- **When** I press Tab after `autark8s cluster patch add ci --pool`, or `--node`
- **Then** I am offered the node pools of `ci`, or its VMs, and none of the other cluster's. Before a cluster is typed I am offered nothing.
- **Proof:** a unit test in the completion package

**Tab offers the words a flag takes**

- **Given** a flag that takes one of a fixed set: a role, a phase, a kind of data, a built-in check
- **When** I press Tab for its value
- **Then** I am offered exactly the words the command accepts
- **Proof:** the test below. The completion and the command's own check read one list, so no test compares them.

## A flag without completion fails the test

A new unit test finds the flags itself, as the test of the built command finds the commands.

- **It walks the whole command tree** and presses Tab on every flag that takes a value, with a first argument typed where the command takes one. Yes-or-no flags and numbers are left out by their type.
- **It fails when Tab falls back to file names,** unless the test names the flag as an exception, with the reason.
- **It names 26 exceptions:** the seven paths, the 17 free texts, `--degraded` and `--storage-pool`.
- **What it costs:** a new flag that takes free text needs one more line in that list.
- **What it does not show:** that a flag offers the right kind of name. The scenarios above do.

## For the builder

- **`completion.Names(completion.Cluster)` does not fit a flag of a command that takes an argument.** It counts the command's arguments, so after `vswitch add ingress` it offers file names. `observability set --cluster` uses it safely, since that command takes none. The test above catches this, because it types an argument first.
- **`--node` and `--pool` read the one cluster's file,** as `host remove --move` and `--destroy` do. A file that can't be read offers nothing.
- **Words of the CLI's own are offered outside a project too.** They are the same everywhere.
- **No flag moves or is renamed.**

## How it is shown

By the unit tests and two lines above. No stub, fixture, container or live run: nothing here reaches a host or a cluster.

A throwaway build with the ten flags showed that it can be done: the names of `fixture-projects/forgejo` were offered in every form above, also as `--cluster=`, and nothing after `--`. The walk listed the exceptions above and no other flag. Cobra's bash script completed `os:r` to `os:reader`. zsh and fish were not tried.

## Out of scope

- **`--degraded` and `--storage-pool`:** [the second question](../decisions.md#are---degraded-and---storage-pool-completed).
- **Several values with commas,** such as `--host atlas,borealis` or `--role os:reader,os:operator`. Tab offers the first only.
- **The checks of a `--checks` folder.** `--only` and `--skip` offer the built-in ones.
- **`host remove --move` and `--destroy`** stay as they are, and offer a VM again.
- **Arguments,** such as the signals of `cluster signal add <cluster> <signal>`, for which Tab offers file names today.

## The flags that stay as they are

- **A path, where file names are right:** `--project`, `admin add --ssh`, `check --checks`, `check --root`, `cluster add --modules`, `hetzner auction --config`, `init --checkout`.
- **Free text:**
  - `admin add --age`;
  - `cluster add`: `--api-hostname`, `--artifact`, `--digest`, `--kubernetes-version`, `--state-s3-bucket`, `--state-s3-endpoint`, `--state-s3-region`, `--tag`, `--talos-version`;
  - `hetzner auction watch --open-order`;
  - `host add`: `--address`, `--region`;
  - `observability set --url`;
  - `secret new`: `--k8s-secret`, `--type`;
  - `update --to`, whose releases only the network knows.
- **A number:** `cluster add --id`, `cluster talosconfig --hours`, `hetzner auction watch --threshold`, `host add --cpus`, `host add --memory-mib`, `vswitch add --vlan`.
