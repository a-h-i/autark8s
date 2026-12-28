# Design

Status: draft

What is wanted and why is in [#1779](https://github.com/a-h-i/autark8s/issues/1779). What was decided, and what was turned down, is in [decisions.md](decisions.md). Line numbers are at `f73f9e49`.

## Goals

- The same name or file gets the same answer from every command.
- A command refuses a problem in what it uses before it writes anything.
- An unrelated mistake never stops someone from working, or from repairing the project.
- What a command writes passes `autark8s check`.

## Who reads a project file today

Green checks the whole file against its schema. Orange does not.

```mermaid
flowchart LR
  topo["topology/<br/>hosts, clusters, vSwitches"]
  set["autark8s.yaml"]
  check["autark8s check<br/>topology-schema"]:::checked
  inv["host plays<br/>the inventory"]:::checked
  read["topology's own reads<br/>most cluster and host commands"]:::loose
  hz["hetzner<br/>its own decoding"]:::loose
  proj["project's settings reads"]:::loose
  other["trustroots and the inventory<br/>decode settings again"]:::loose
  shell["shell checks, host capacity<br/>yq"]:::loose
  tofu["OpenTofu module<br/>rules of its own"]:::loose
  topo --> check & inv & read & hz & shell & tofu
  set --> check & proj & other & shell & tofu
  classDef checked fill:#d5f0dc,stroke:#2b7a43,color:#111
  classDef loose fill:#fde3c8,stroke:#b35c00,color:#111
```

- **Only two callers check a file:** `check` ([topology_schema.go:33](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/check/topology_schema.go#L33)) and the inventory ([inventory.go:99](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/ansible/inventory.go#L99)), which checks topology files only.
- **The common read loses what it does not know.** A role spelt `wroker` reads as a worker, and a missing number as 0 ([topology.go:169](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/topology/topology.go#L169)).
- **A cluster that lists a host with no file passes** `cluster sync --files-only` and the checks `topology-schema`, `host-capacity`, `requirement-data` and `cluster-files`. This was run on a copy of the reference project.

## Who reads it after the plan

```mermaid
flowchart LR
  files["project files"]
  schemas["schemas<br/>the shape of each file"]
  subgraph cli["the CLI"]
    cmd["commands<br/>state what they use"]
    project["project<br/>settings, mutations"]
    topology["topology<br/>names, checked reads,<br/>rules across files"]
  end
  used["problem in use:<br/>refused, nothing written"]
  elsewhere["problem elsewhere:<br/>one warning line"]
  all["check:<br/>every finding"]
  apart["shell checks, OpenTofu<br/>their own reads"]
  cmd --> project & topology
  project -->|"checks its bytes with"| topology
  schemas --> topology
  files --> topology & project
  files --> apart
  topology -->|findings| used & elsewhere & all
```

Hetzner, the inventory and `trustroots` no longer decode a project file. They are given what `topology` or `project` read.

## The owners

| Owner      | Owns                                                                                                          | Gives up                                               |
| ---------- | ------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------ |
| Schemas    | The shape of each current file                                                                                |                                                        |
| `topology` | Paths, names and identity, the checked read, the rules across topology files, and whether a finding blocks    |                                                        |
| `project`  | Settings, the starters, and every edit of a file a person states                                              | Its own name pattern, and field checks a schema has    |
| Commands   | Flags, questions, previews, and naming what they use                                                          | Every check of a project, and the plan of signal edits |
| `hetzner`  | Matching a host to a Robot server, what a Robot call needs, and that a file has not changed since the preview | Decoding host and cluster files                        |

`topology` has three parts, each a file or a few functions: **one file**, **one cluster with what it references**, and **across the project**.

## How a command states what it uses

A command names a thing and how far it follows it. It never lists files or passes a flag to skip a check.

| The command says                | In use                                                                    | For example                               |
| ------------------------------- | ------------------------------------------------------------------------- | ----------------------------------------- |
| This cluster                    | The cluster's file                                                        | `cluster patch add`                       |
| This cluster and its references | Its file, the hosts it lists, its vSwitch, the settings sections it needs | `cluster sync --files-only`               |
| This host                       | The host's file                                                           | `host unlock`                             |
| The whole project               | Every topology file                                                       | `host configure`: the inventory holds all |
| The lenient read, by its name   | The name, and only the fields the command needs                           | `host pull`                               |

- **A question across files uses every file that could change its answer.** The next free cluster ID needs every cluster's ID. Whether a cluster is on a vSwitch needs every vSwitch file. So an unreadable vSwitch file blocks `cluster sync`, and one with a bad subnet that does not name the cluster does not.
- **A command that runs OpenTofu uses what the module reads:** it parses every host and cluster file ([main.tf:36](https://github.com/a-h-i/autark8s/blob/f73f9e49/tofu/modules/topology/main.tf#L36)). An unrelated host file that is not YAML blocks a plan, and only warns under `--files-only`.
- **Lenient is not silent.** `host remove` still refuses when it can't tell whether a cluster uses the host, and `admin remove` still keeps the last admin with an age key.

## A finding

A finding says four things: **the file**, **the field** in it, **what is wrong**, and **its kind**.

| Kind       | Means                                                   |
| ---------- | ------------------------------------------------------- |
| Unreadable | Not YAML, or more than one document                     |
| Shape      | The schema refuses a field                              |
| Name       | The name breaks the rule, or is not the file's          |
| Reference  | It names something the project does not have            |
| Conflict   | Two files claim the same thing, such as an ID or a VLAN |

- **It does not say whether it blocks.** That depends on the command, so `topology` decides it from what the command uses.
- **It quotes no value except a name.** A settings file can hold what must not reach a log, and today's messages keep to that ([validation_test.go:14](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/topology/validation_test.go#L14)).
- **It gives the field, not the line.** #1511 asks for the line "as `check` does", but `check` gives one only for a YAML error.

## What it prints

**Proposed, not built.** The names are the reference project's. Warnings go to stderr, so a command whose output is read by a shell stays usable.

A broken host the command does not use. Today the command says nothing about it:

```console
$ autark8s cluster sync ci --files-only
warning: topology/hosts/epyc-7502.yaml has 2 problems, and this command does not use it: `autark8s check` lists them
ci's files match its topology
```

With several such files it stays one line: `warning: 3 files this command does not use have problems: ...`.

A broken cluster in use. Today the first line would say that `api_hostname` is empty and not below the infra zone:

```console
$ autark8s cluster sync ci --files-only
autark8s: topology/clusters/ci.yaml:
  - at '': additional properties 'api_hostnam' not allowed
  - at '': missing property 'api_hostname'
nothing was written
```

A cluster that names a host that does not exist. Today this passes:

```console
$ autark8s cluster sync ci --files-only
autark8s: topology/clusters/ci.yaml:
  - at '/hosts/2': no host file for xeon-w2146: topology/hosts/xeon-w2146.yaml
nothing was written
```

A repair command, on a host file whose `region` is misspelt:

```console
$ autark8s host pull epyc-7502
warning: topology/hosts/epyc-7502.yaml has 2 problems this command does not repair: `autark8s check` lists them
changed topology/hosts/epyc-7502.yaml
-   memory_mib: 257600
+   memory_mib: 257654
```

## What stays separate on purpose

- **The shell checks and `host capacity`** read with `yq`. They judge what fits on a host, not whether a file is valid.
- **The OpenTofu module** has its own rules across files ([outputs.tf:39](https://github.com/a-h-i/autark8s/blob/f73f9e49/tofu/modules/topology/outputs.tf#L39)). It runs inside `tofu`, which can't call the CLI's Go.
- **Editors that keep comments** work on the YAML nodes, not on a checked value.
- **`update`** reads old layouts with the grammar they had. Today's schemas would refuse them.
- **Which files are looked at.** `check` takes what Git tracks or would track, and the inventory every `.yaml` file. So the warning names its file: `check` leaves out one that Git ignores.
- **Adding a VLAN, refreshing one and reading its state** need different facts. Only the decision that two vSwitches conflict is shared.
- **How many nodes a component needs** belongs to the component. [#1242](https://github.com/a-h-i/autark8s/issues/1242) is a fix of its own: `topology` says which nodes have data disks, and `component` how many OpenBao needs.

## The iterations

Each is proven with the built CLI on a throwaway copy of the reference project, before and after. No cluster is needed unless a pull request says so.

| #   | Iteration                        | What an adopter sees                                                                                                                         | Depends on             |
| --- | -------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------- |
| 1   | One name and identity rule       | Every command refuses the same cluster and host names, with one message. A file whose `name` is not its own is refused where it is looked up | #1756, #1766           |
| 2   | Starters write valid files       | `vswitch add true` writes a file that passes `check`. A file that would fail is never written, and no secret is made for it                  | 1                      |
| 3   | Cluster names in `autark8s.yaml` | `observability set --cluster 1ci` is refused instead of advising a `cluster add` that fails. An old setting gets a message with the way out  | 1                      |
| 4   | Checked reads                    | The refusals and the warning line above. `check` also lists references and conflicts, so it can fail where it passed                         | 1, 3                   |
| 5   | Merges that keep behaviour       | Nothing                                                                                                                                      | 1, and 4 for its reads |
| 6   | Settings readers                 | Nothing                                                                                                                                      | 4                      |

1. **One name and identity rule** closes #1779. The rule sits in `topology`, where a cluster or host is looked up, and the commands that make a name use it too. A test runs names through the Go rule and the schemas, so they can't drift.
   - **Watch:** `host pull` and `host remove` go through the same lookups, and must still reach a file that needs repair.
2. **Starters write valid files.** Every string is written as a YAML string, map keys and references too. The new bytes are checked before any write, so before `host add` makes a passphrase ([host.go:128](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/project/host.go#L128)).
3. **Cluster names in `autark8s.yaml`.** The ingest's cluster and the keys of `clusters` follow the rule of iteration 1. Naming a cluster that does not exist yet still works.
4. **Checked reads,** one consumer per pull request:
   - `cluster sync` first, with the settings sections it uses. That closes [#1511](https://github.com/a-h-i/autark8s/issues/1511).
   - Then the other commands that write, those that only read, and `check` with the rules across files.
   - **Watch:** the lenient read lands before the strict one reaches a function a repair command shares.
5. **Merges that keep behaviour,** one pull request each: the Hetzner decoding, one decision for vSwitch conflicts, and the signal plan out of the command.
   - #1766 already moves the host's identity into `topology`. What is left is the cluster read in `vswitch sync` ([vswitch_sync.go:53](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/hetzner/vswitch_sync.go#L53)).
   - The two conflict decisions word their refusals differently today ([vswitch.go:73](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/project/vswitch.go#L73), [switch_refresh.go:136](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/project/switch_refresh.go#L136)). Keeping behaviour keeps both wordings.
   - [#1764](https://github.com/a-h-i/autark8s/issues/1764) uses the rule of iteration 1. If it is built before this, it brings the shared conflict decision with it rather than a third copy.
6. **Settings readers** merge section by section, when a change touches one. There is no pull request that rewrites them all.

## Calls made without the maintainer

1. **"Every mutation" means every edit of a file a person states.** `entail` imports `project`, so a plan that also writes derived files can't sit in `project`. The signal plan goes above both, as `hostremoval` and `update` already are, and those two stay.
2. **A rule between a cluster and the settings stays where it is,** in `entail` and `project`, such as an issuer the settings must declare. `project` imports `topology`, so `topology` can't read settings.
3. **The lenient read is a narrowed schema,** as #1766 builds for a host's identity: the rules for the fields the command names, and no others.
4. **A host play keeps using the whole project.** The inventory holds every host, and a play on one host names the others' addresses.
5. **Tab and `check` print no warning line.** Tab offers nothing it can't read, and `check` lists the findings themselves.

## Left to the builder

- The names of the types and functions, and how the three parts are split into files.
- Whether checking and projecting parse the bytes once or twice.
- The order of consumers in iteration 4 after `cluster sync`.
