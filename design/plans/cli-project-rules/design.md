# Design

Status: draft

What is wanted and why is in [#1779](https://github.com/a-h-i/autark8s/issues/1779). What was decided, and what was turned down, is in [decisions.md](decisions.md). The places each rule must reach are in [findings.md](findings.md). Line numbers are at `e9b4f879`.

In short:

- `topology` finds problems, and decides from what a command uses whether one blocks it.
- A command checks what it uses, and the bytes it will write, before its first write or secret.
- A repair command reads only what its repair needs. That narrower read lands in the same pull request as the stricter one.

## Goals

- The same name or file gets the same answer from every command.
- A command refuses a problem in what it uses before it writes a file or makes a secret.
- An unrelated mistake never stops someone from working, or from repairing the project.
- What a command writes passes `autark8s check`. A repair command promises that only for what it changes: a fault it did not come to fix stays, and it says so.

## Who reads a project file today

Green checks the whole file against its schema. Orange does not.

```mermaid
flowchart LR
  topo["topology/<br/>hosts, clusters, vSwitches"]
  set["autark8s.yaml"]
  check["autark8s check<br/>topology-schema"]:::checked
  inv["host plays<br/>the inventory"]:::checked
  read["topology's own reads<br/>most cluster and host commands"]:::loose
  hz["hetzner, host remove<br/>their own reads"]:::loose
  proj["project's settings reads"]:::loose
  other["trustroots and the inventory<br/>decode settings again"]:::loose
  shell["shell: host prove mirror,<br/>host capacity, most checks"]:::loose
  tofu["OpenTofu module<br/>rules of its own"]:::loose
  topo --> check & inv & read & hz & shell & tofu
  set --> check & proj & other & shell & tofu
  classDef checked fill:#d5f0dc,stroke:#2b7a43,color:#111
  classDef loose fill:#fde3c8,stroke:#b35c00,color:#111
```

- **Only two callers check a file:** `check` ([topology_schema.go:33](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/check/topology_schema.go#L33)) and the inventory ([inventory.go:99](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/ansible/inventory.go#L99)), which checks topology files only.
- **The common read loses what it does not know.** A role spelt `wroker` reads as a worker, and a missing number as 0 ([topology.go:169](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/topology/topology.go#L169)).
- **A cluster that lists a host with no file passes** `cluster sync --files-only` and the checks `topology-schema`, `host-capacity`, `requirement-data` and `cluster-files`. This was run on a copy of the reference project.
- **One check calls the CLI:** `cluster-files` runs `cluster sync --check` for each cluster ([cluster-files.sh:13](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/check/home/check.d/cluster-files.sh#L13)).

## Who reads it after the plan

```mermaid
flowchart LR
  files["topology files"]
  settings["autark8s.yaml"]
  schemas["schemas<br/>the shape of each file"]
  subgraph cli["the CLI"]
    cmd["commands<br/>state what they use"]
    above["plans above both<br/>signal edits, host remove"]
    project["project<br/>settings, edits of stated files"]
    topology["topology<br/>names, checked and lenient reads,<br/>rules across files"]
    users["entail, hetzner,<br/>inventory, trustroots"]
  end
  used["problem in use:<br/>refused, nothing written"]
  elsewhere["problem elsewhere:<br/>one warning line"]
  all["check:<br/>every finding"]
  apart["shell checks, OpenTofu<br/>their own reads"]
  cmd --> above & project & topology
  above --> project & topology
  files --> topology
  settings --> project
  schemas --> topology
  project -->|"bytes to check,<br/>settings facts"| topology
  project & topology -->|"what was read"| users
  topology -->|findings| used & elsewhere & all
  files & settings --> apart
```

- Hetzner, the inventory and `trustroots` no longer decode a project file. They are given what `topology` or `project` read.
- `host prove mirror` still reads the host's storage in shell, after Go has checked the host's name and identity.

## The owners

| Owner      | Owns                                                                                                              | Gives up                                               |
| ---------- | ----------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------ |
| Schemas    | The shape of each current file                                                                                    |                                                        |
| `topology` | Paths, names and identity, the checked and the lenient read, the rules across files, and whether a finding blocks |                                                        |
| `project`  | Settings, the starters, every edit of a file a person states, and the settings facts a rule needs                 | Its own name pattern, and field checks a schema has    |
| Commands   | Flags, questions, previews, and naming what they use                                                              | Every check of a project, and the plan of signal edits |
| `hetzner`  | Matching a host to a Robot server, what a Robot call needs, and that a file has not changed since the preview     | Decoding host and cluster files                        |

`topology` has three parts, each a file or a few functions: **one file**, **one cluster with what it references**, and **across the project**.

**Settings facts:** `project` imports `topology`, so `topology` can't read `autark8s.yaml`. `project` hands it plain values: the issuers the settings declare, the infra zone, the ingest's cluster, and the findings of each section. `topology` decides with them, and never learns where they came from.

## Names

Iteration 1 covers the names of **clusters, hosts and vSwitches**. They share one grammar, in the schemas and in Go: lower-case letters, digits and dashes, starting with a letter.

- **Out:** admins, Talos patches, node pools, VMs and OpenTofu roots keep their own rules. An admin may be `A.B@example` ([owners.go:13](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/project/owners.go#L13)), so the cluster's rule would refuse people who are there today.
- **What that leaves open in #1779:** it names `admin add` among the commands that must agree, and asks which other kinds are in. Iteration 1 does not give those kinds one owner. Its pull request says so on the issue, and closes it only for the three kinds.
- **Where it must hold:** [findings.md](findings.md#where-a-name-comes-in) lists every entry point, folder read and direct parse.

A lookup is given a name and finds a file. Two things can be wrong, and they are not the same:

| Who asks                          | The name breaks the rule: `Ci`                                          | The file says another name: `ci.yaml` with `name: other`                         |
| --------------------------------- | ----------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| An ordinary command               | Refused before the file is read. The message says what a name may be    | Refused. The message gives both names, and says to correct the one that is wrong |
| `host pull`                       | Refused, as today                                                       | Refused: the address may be another host's, whose hardware it would write        |
| `host remove`, for its host       | Taken when that file exists, as today: removing the host is one way out | Refused: a cluster may list the host under either name                           |
| `host remove`, for other clusters | Read: whether the cluster uses the host can still be told               | Read, as today: the state and the OpenTofu root go by the file's name            |
| A listing, such as `signal list`  | Its row says `broken`, the reason follows, and the other rows are shown | The same                                                                         |
| Tab, and `check`                  | Tab leaves it out. `check` fails, as today                              | Tab offers the file's name, as today. `check` fails, as today                    |

- The listing follows what #1766 does for `hetzner host list`: a broken host is a row, not an error.
- A folder read that needs another fact, such as the next free cluster ID, keeps reading a badly named file. Otherwise one `Ci.yaml` would stop every `cluster add`.

### A cluster that runs under a refused name

`cluster add` makes no such cluster, so its files were written by hand. `autark8s check` refuses the file today, and so does every host play, for the whole project: the inventory checks each cluster file.

From iteration 1, every command that takes the cluster's name refuses it, `cluster sync`, `cluster kubeconfig` and `cluster upgrade` included. The cluster itself keeps running. **No command renames it, and it can't be renamed in place.** Its adopter can:

- **Stay on the release they have.** Its commands keep taking the name. This is for the time until the next step is done, because no later fix reaches them.
- **Move to a new cluster.** On that release, add a cluster with an allowed name, move the workloads and their data to it, then take the old cluster out. Then move to the new release.

On the new release, `autark8s tofu clusters/Ci -- ...` still opens the cluster's OpenTofu root, because roots keep their own rule. It is there to look at the state or take the VMs down, not to run the cluster with.

**The release note says what holds the name:** the file and its `name`, the files that list it, `autark8s.yaml`, the cluster's folders and secrets, the VMs and the OpenTofu state. Renaming by hand is enough only for a cluster or host that was never built. A host that was built can also be taken out with `host remove`, which still takes the name.

## How a command states what it uses

A command names a thing and how far it follows it. It never lists files or passes a flag to skip a check.

| The command says                | In use                                                                    | For example                               |
| ------------------------------- | ------------------------------------------------------------------------- | ----------------------------------------- |
| This cluster                    | The cluster's file                                                        | `cluster patch add`                       |
| This cluster and its references | Its file, the hosts it lists, its vSwitch, the settings sections it needs | `cluster sync --files-only` and `--check` |
| A plan of this cluster          | The same, and whatever the topology module reads                          | `cluster sync`                            |
| These hosts                     | The file of each host named                                               | `host unlock`                             |
| The whole project               | Every topology file, and the settings the inventory takes                 | `host configure`: the inventory holds all |
| The lenient read, by its name   | The name, and only the fields the repair needs                            | `host pull`                               |

- **A question across files uses every file that could change its answer.** The next free cluster ID needs every cluster's ID. Whether a cluster is on a vSwitch needs every vSwitch file. So an unreadable vSwitch file blocks `cluster sync`, and one with a bad subnet that does not name the cluster does not.
- **Only a command that evaluates the topology module uses what the module reads.** Today that is the plan of a full `cluster sync`. The module parses every host, cluster and vSwitch file, and the settings ([main.tf:36](https://github.com/a-h-i/autark8s/blob/e9b4f879/tofu/modules/topology/main.tf#L36)). So an unrelated host file that is not YAML blocks that plan, and only warns elsewhere.
  - `--files-only`, `--check`, `tofu <root>`, `cluster tofu` and the state reads of `host remove` don't use it. Someone who types `cluster tofu ci -- plan` gets OpenTofu's own refusal.
- **Lenient is not silent.** It names what it left broken, and still refuses what it can't know.

### Before the first write

A command checks everything it uses, and the bytes it is about to write, before its first write or secret. Undoing a write is for a failure while writing, not for an input that could have been read first. Three writers mix the two today:

| Writer         | Today                                                                                                                                                                                                                                                                                                                                              | Separated in             |
| -------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ |
| `cluster add`  | Makes the secrets ([clusteradd.go:96](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/project/clusteradd.go#L96)), writes files and settings, and only then plans the derived files ([clusteradd.go:359](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/project/clusteradd.go#L359)). A refusal there undoes the writes | Iteration 2              |
| `cluster sync` | `tofu init` may change the provider lock file ([sync.go:227](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/autark8s/cmd/cluster/sync.go#L227)) before the module refuses a file                                                                                                                                                              | Iteration 4, last slice  |
| `host remove`  | Runs `tofu init` and reads the state of one cluster before it has read the next ([look.go:70](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/hostremoval/look.go#L70)), and reads the host's address last. It puts the lock file back                                                                                                | Iteration 4, first slice |

`host add` makes a passphrase before it writes its file ([host.go:128](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/project/host.go#L128)). Iteration 2 checks the bytes before that.

### Repairs land with the refusal

Each pull request that makes a shared read stricter brings the narrower read for the repair commands that share it, with two scenarios: the repair that still works, and the refusal that stays.

| Lands with             | Still works                                                                                 | Still refused                                                                               |
| ---------------------- | ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| 1: names               | `host pull` on a host with a misspelt `region`; `host remove` beside a badly named cluster  | `host pull` on a file with another name; `host remove` when a cluster's hosts can't be read |
| 3: names in settings   | `observability set` and `unset` on a file that holds `1ci`                                  | `set` to a new bad name; `unset` while a cluster still runs Alloy or LGTM                   |
| 4: the cluster's shape | `host remove` when a cluster has a misspelt field it does not need                          | `host remove` when a cluster's hosts or VMs can't be read                                   |
| 4: the host's shape    | `host pull` and `host remove` on a host with a misspelt `region`                            | `host pull` without a usable address                                                        |
| 4: settings            | `admin remove`, `repo set`, `observability set` and `unset` with a fault in another section | `admin remove` for the last admin with an age key, or when the admins can't be read         |
| 4: references          | `host remove` while another cluster lists a host with no file                               | `host remove` for a host with no file                                                       |
| 4: conflicts           | The refresh in `hetzner vswitch sync` while two clusters share an ID                        | The same refresh when its own ID or VLAN is another vSwitch's                               |

`observability set` and `unset` both read the old ingest first ([observability.go:103](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/autark8s/cmd/observability/observability.go#L103)). So the narrower read takes the old value as it stands, only to show it. The new value, the DNS settings and the plan of every cluster are checked in full.

## A finding

A finding says what is wrong, its kind, and **every place it concerns**: a file and a field in each. A conflict carries both sides.

| Kind       | Means                                                                                                 |
| ---------- | ----------------------------------------------------------------------------------------------------- |
| Unreadable | The file is there and can't be read: no permission, a dangling link, not YAML, more than one document |
| Shape      | The schema refuses a field                                                                            |
| Name       | The name breaks the rule, or is not the file's                                                        |
| Reference  | It names something the project does not have                                                          |
| Conflict   | Two files claim the same thing, such as an ID or a VLAN                                               |

- **It does not say whether it blocks.** `topology` decides that from the places and from what the command uses, and knows no command by name. Two clusters with one ID block both, whichever file was read first. A bad subnet blocks only who uses that vSwitch.
- **An unreadable file could hold anything,** so it blocks every question it could change the answer of. The message gives the system's reason. A file that is not there is a reference, not unreadable.
- **An unknown field belongs to the section it is in.** An unknown section of `autark8s.yaml` belongs to the whole file: it blocks every command that reads settings, except the repairs. It has [its decision](decisions.md#a-misspelt-section-of-autark8syaml-blocks).
- **Settings are judged by section.** Today one wrong type under `admins` stops `cluster sync`, because every section is decoded at once ([project.go:53](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/project/project.go#L53)).
- **It quotes no value except a name.** A settings file can hold what must not reach a log, and today's messages keep to that ([validation_test.go:14](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/topology/validation_test.go#L14)).
- **It gives the field, not the line.** #1511 asks for the line "as `check` does", but `check` gives one only for a YAML error. The line is [waived](decisions.md#a-finding-gives-the-field-not-the-line).

## What it prints

**Proposed, not built.** The names are the reference project's. Warnings go to stderr, so a command whose output is read by a shell stays usable.

A broken host the command does not use. Today the command says nothing about it:

```console
$ autark8s cluster sync ci --files-only
warning: topology/hosts/epyc-7502.yaml has 2 problems, and this command does not use it: `autark8s check` lists them
ci's files match its topology
```

Several such files stay on one line, and each is named. `check` looks only at files Git does not ignore, so the line never sends anyone there for one it skips:

```console
warning: this command does not use 2 files that have problems: topology/hosts/epyc-7502.yaml (`autark8s check` lists them), topology/hosts/old.yaml (ignored by Git, so `check` skips it: missing property 'address')
```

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

`check` shows a problem once. `topology-schema` lists it, and `cluster-files` says only that it could not compare. Today both print it, each in its own words:

```console
$ autark8s check --only topology-schema --only cluster-files
FAIL cluster-files
FAIL topology-schema
cluster-files:
  ci: not compared, because its topology is refused: see topology-schema
topology-schema:
  topology/clusters/ci.yaml:
    - at '': additional properties 'api_hostnam' not allowed
    - at '': missing property 'api_hostname'
```

`cluster-files` also drops the warning lines, which would come once per cluster.

## What stays separate on purpose

- **The shell checks and `host capacity`** read with `yq`. They judge what fits on a host, not whether a file is valid.
- **The OpenTofu module** has its own rules across files ([outputs.tf:39](https://github.com/a-h-i/autark8s/blob/e9b4f879/tofu/modules/topology/outputs.tf#L39)). It runs inside `tofu`, which can't call the CLI's Go.
- **Editors that keep comments** work on the YAML nodes, not on a checked value.
- **`update`** reads old layouts with the grammar they had. Today's schemas would refuse them.
- **Which files are looked at.** `check` takes what Git tracks or would track. The inventory and the module take every `.yaml` file.
- **Adding a VLAN, refreshing one and reading its state** need different facts. Only the decision that two vSwitches conflict is shared.
- **What Tab offers** is about what a shell would evaluate, so its filter stays its own ([completion.go:35](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/autark8s/cmd/completion/completion.go#L35)).
- **How many nodes a component needs** belongs to the component. [#1242](https://github.com/a-h-i/autark8s/issues/1242) is a fix of its own: `topology` says which nodes have data disks, and `component` how many OpenBao needs.

## The iterations

Each is proven with the built CLI on a throwaway copy of the reference project, before and after. No cluster is needed unless a pull request says so.

| #   | Iteration                        | What an adopter sees                                                                                                                                                                                     | Depends on             |
| --- | -------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------- |
| 1   | One name and identity rule       | Every command refuses the same cluster, host and vSwitch names, with one message. A file whose `name` is not its own is refused where it is looked up. A release note says what to do about one          | #1756, #1766           |
| 2   | Starters write valid files       | `vswitch add true` writes a file that passes `check`. A file that would fail is never written, and no secret is made for it. `host add` refuses `all`, `hosts` and `localhost`                           | 1                      |
| 3   | Cluster names in `autark8s.yaml` | `observability set --cluster 1ci` is refused instead of advising a `cluster add` that fails. An old setting gets a message with the way out, and `check` refuses it                                      | 1                      |
| 4   | Checked reads                    | The refusals above, and the warning line on stderr. `check` also lists references and conflicts, so it can fail where it passed. A project with such a problem stops syncing, and a release note says so | 1, 3                   |
| 5   | Merges that keep behaviour       | Nothing                                                                                                                                                                                                  | 1, and 4 for its reads |
| 6   | Settings readers                 | Nothing                                                                                                                                                                                                  | 4                      |

1. **One name and identity rule** is #1779, for [three kinds of name](#names). The rule sits in `topology`, where a cluster, host or vSwitch is looked up, and the commands that make a name use it too. A test runs names through the Go rule and the schemas, so they can't drift.
   - `host prove mirror` checks the name and identity in Go before its shell runs. Today its own pattern takes `1bad` ([mirror.sh:50](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/prove/mirror.sh#L50)).
   - **Watch:** a new check in the lookup alone misses the places that read a folder or parse bytes. [findings.md](findings.md#where-a-name-comes-in) says what each does.
2. **Starters write valid files.** Every string is written as a YAML string, map keys and references too. The new bytes are checked before any write or secret.
   - `host add` refuses `all`, `hosts` and `localhost`, from one list the inventory shares.
   - `cluster add` also plans its derived files from the proposed files before it makes a secret.
   - **Watch:** the age key in `autark8s.yaml` is known only once the secret is made. It is made in memory, and checked before the first write.
3. **Cluster names in `autark8s.yaml`.** The ingest's cluster and the keys of `clusters` follow the rule of iteration 1. Naming a cluster that does not exist yet still works.
   - **Watch:** a cluster called `1ci` may exist and run: only `check` refuses its file today. No message says that it can't.
4. **Checked reads,** one rule per pull request. Each brings its refusal in every command that uses the rule, its line in `check`, and its row of [the repairs](#repairs-land-with-the-refusal):
   1. **The shape of a cluster file.** It also brings the warning line, `cluster-files` saying a refusal once, and `host remove` reading every cluster before it runs `tofu`.
   2. **The shape of a host file.**
   3. **The settings sections a command uses.** This closes [#1511](https://github.com/a-h-i/autark8s/issues/1511).
   4. **References:** a listed host with no file, a VM on a host the cluster does not list, an issuer the settings do not declare.
   5. **Conflicts:** an ID or a VLAN used twice, a cluster on two vSwitches.
   6. **What a plan reads.** A full `cluster sync` refuses a file the module can't parse, before `tofu init`.
5. **Merges that keep behaviour,** one pull request each:
   - **The Hetzner decoding.** #1766 already moves the host's identity into `topology`. What is left is the cluster read in `vswitch sync` ([vswitch_sync.go:59](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/hetzner/vswitch_sync.go#L59)).
   - **One decision for vSwitch conflicts.** It has four owners in Go today: `vswitch add` ([vswitch.go:69](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/project/vswitch.go#L69)), the refresh ([switch_refresh.go:136](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/project/switch_refresh.go#L136)), the inventory ([inventory.go:246](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/ansible/inventory.go#L246)) and the address blocks ([topology.go:370](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/topology/topology.go#L370)). Keeping behaviour keeps each wording.
   - **One decision for a missing host file,** which `entail`, `cluster add` and the inventory each make ([findings.md](findings.md#rules-with-more-than-one-owner)).
   - **The signal plan** out of the command.
   - **The edits of `host remove`** into `project`: taking the host out of a cluster's file, and deleting the host's files. The order of the steps stays in `hostremoval`.
   - [#1764](https://github.com/a-h-i/autark8s/issues/1764) uses the rule of iteration 1. If it is built before this, it brings the shared conflict decision with it rather than one more copy.
6. **Settings readers** merge section by section, when a change touches one. There is no pull request that rewrites them all. `trustroots` is given the listed roots, because it can't import `project`.
   - **Finished when** no production code outside `project` opens or decodes `autark8s.yaml`, except `update`, the shell and OpenTofu. [findings.md](findings.md#settings-readers-left-to-move) lists the readers left. Each merge takes its row out, and the plan's folder stays until the list is empty or the maintainer drops the rest.

## Calls made without the maintainer

The first six answer the independent review of this plan.

1. **Iteration 1 covers three kinds of name.** Clusters, hosts and vSwitches share a grammar. The other kinds have their own, and one rule for all would refuse names in use. One command still takes a bad name: `host remove`, for a host file that exists. #1779 read strictly would refuse it, but removing the host is one way out.
2. **The narrower read lands with the stricter one,** in the same pull request. In a later one, a release between the two would lock out the person repairing a project.
3. **Everything is checked before the first write or secret,** proposed bytes included. Undoing covers a failure while writing, but leaves a promise that nothing was written untrue.
4. **A finding carries every place it concerns, and `project` hands over settings facts.** Otherwise `topology` would have to know commands, or each caller would decide again whether a finding blocks.
5. **Only an evaluation of the module uses what the module reads, and iteration 4 is cut by rule.** Reading a state must work while an unrelated file is broken. A cut by command would put settings, references, conflicts and the plan into the first pull request.
6. **Every edit of a stated file is in `project`, and coordination stays above.** `entail` imports `project`, so a plan that also writes derived files can't sit in `project`. `hostremoval` and `update` stay for the same reason, and the signal plan joins them. The issuer rule can move to `topology`, because the declared issuers are passed in.
7. **The lenient read is a narrowed schema,** as #1766 builds for a host's identity: the rules for the fields the command names, and no others. `host remove` needs more than that: that no cluster is left unknown.
8. **A host play keeps using the whole project,** because the inventory it builds holds every host, cluster and vSwitch, and the settings ([inventory.go:26](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/ansible/inventory.go#L26)). A smaller inventory would be a change of its own.
9. **Tab and `check` print no warning line.** Tab offers nothing it can't read, and `check` lists the findings themselves.
10. **The grammar of a name stays as it is.** The topology schemas allow a name that ends in a dash or is longer than 63 characters, and a cluster may have one. The ingest's cluster must also be a DNS label, as today, because it becomes a host name.
11. **An old refused name in `autark8s.yaml` is corrected by a person, not by `update`.** The message gives the key, the rule and the way out: `autark8s observability set --cluster <name>` or `observability unset` for the ingest, a hand edit for `clusters.<name>`. This holds only because iteration 3 lets both commands past the old name.

## Left to the builder

- The names of the types and functions, and how the three parts are split into files.
- Whether checking and projecting parse the bytes once or twice.
- How `cluster add` plans derived files from files not yet written: from bytes in memory, or in a scratch copy.
- How `cluster-files` learns that a refusal came from the topology, such as an exit code of its own.
