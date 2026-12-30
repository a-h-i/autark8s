Status: draft

# A cluster's file is checked before it is used: scenarios

Part 4.1 of [iteration 4](../design.md#the-iterations), for [#1779](https://github.com/a-h-i/autark8s/issues/1779). A command that reads a cluster's topology file refuses what the schema refuses, before it writes. Lines are at `16e0d6c3`, and paths are below `cli/internal/`, with `cmd/` for `cli/autark8s/cmd/`.

To decide: [the cut](#the-cut) and [one question](#the-question).

## The cut

Iteration 4 is seven parts in the plan, and each is a pull request. I keep the cut by kind of file, change the order, and propose to drop the last part and two pieces of the first.

| Part | Checks                                                            | Why there                                                                                                                                                                                                      |
| ---- | ----------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 4.1  | A cluster's file, with the warning line. **This page**            | A misspelt field takes TopoLVM out of a cluster's files today. It brings the read that the next parts repeat                                                                                                   |
| 4.2  | The sections of `autark8s.yaml` a command uses                    | Was fourth. It closes [#1511](https://github.com/a-h-i/autark8s/issues/1511): with `certificate:` for `certificates:`, `cluster sync ci --files-only` succeeds and rewrites `cluster-vars.yaml`                |
| 4.3  | A vSwitch's file                                                  | With `adresses:` for `addresses:`, `cluster sync production --files-only` succeeds and takes the cluster's public address out of `lb-pools.yaml`                                                               |
| 4.4  | A host's file                                                     | With `encryptd:` for `encrypted:`, `cluster sync ci --files-only` succeeds and changes the storage classes                                                                                                     |
| 4.5  | References, such as a listed host with no file                    | With a host that has no file in `hosts`, `--files-only` succeeds. OpenTofu refuses it in a full sync                                                                                                           |
| 4.6  | Conflicts: an ID or a VLAN used twice, a cluster on two vSwitches | With the ID of `observability` in `ci.yaml`, `--files-only` succeeds and writes it. The first finding with two places                                                                                          |
| Drop | What a plan reads (the plan's 4.7)                                | OpenTofu refuses such a file itself, before any change to a VM. The gain is a provider lock file that `tofu init` may have changed, which sync names                                                           |
| Drop | `cluster-files` giving a refusal once (in the plan's 4.1)         | With this part, `check` prints the same words under two checks. To join them, the runner would have to learn the findings of a command it runs in a shell                                                      |
| Drop | `host remove` reading every cluster before `tofu` as a promise    | It puts the lock file back already, so nothing is lost by a late refusal. The read [moves up all the same](#the-entry-points), because its message comes out wrong where it is. It gets no scenario of its own |

Every "succeeds" was run with the built CLI on a throwaway copy of `examples/reference`.

**One pull request goes first, tests only.** In a trial build, 200 Go tests failed. The lines they print are mostly fields that the cluster files in the tests lack, such as `cpu_shares` and `talos_version`. I did not look at each test. Completing those files changes no behaviour and passes on `main`, so it is a change of its own, and 4.1 stays small enough to read.

## What is wrong today

Each row but the last two was run on `main` with the built CLI, on a throwaway copy of `examples/reference`. `ci` has two nodes with a data disk.

| `topology/clusters/ci.yaml` has           | Command                                | What happens                                                                                                                                               |
| ----------------------------------------- | -------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `data_disk:` for `data_disks:`            | `cluster sync ci --files-only`         | Succeeds. It removes `storage-classes.yaml` and `topolvm-nodes-patch.yaml`: `this removes TopoLVM from ci: its storage classes and its node pods`          |
| the same                                  | `cluster signal add ci traces --apply` | Succeeds. It adds the signal, and takes TopoLVM out as well                                                                                                |
| the same                                  | `check --only cluster-files`           | Fails with ``ci's files don't match its topology: run `autark8s cluster sync ci` ``, which is the command that removes them                                |
| `certificate:` for `certificates:`        | `cluster sync ci --files-only`         | Succeeds and removes `clusterissuers.yaml`                                                                                                                 |
| `role: wroker`, or no `ip_last_octet`     | `cluster sync ci --files-only`         | Succeeds: `ci's files match its topology`                                                                                                                  |
| `api_hostnam:` for `api_hostname:`        | `cluster sync ci --files-only`         | Refused for the wrong reason: `api_hostname  is not below the cluster's infra zone ci.infra.example.com`                                                   |
| `data_disk:`                              | `cluster sync production --files-only` | Succeeds, and says nothing of `ci.yaml`                                                                                                                    |
| `idd: 2` for `id: 2`                      | `cluster add`                          | Not run, because it makes secrets. The function it asks, `ClusterIDs`, was run: it gives `ci` the ID 0, so the lowest free ID is 2, the one `ci` runs with |
| `hst:` for `host:` in the VM `ci-runners` | `host remove xeon-w2145`               | Not run, because it needs the clusters' state. The read it uses was run: it gives the VM no host, so the file no longer says that the host has one         |

## What it prints

The trial build, which is not in the pull request, printed these lines.

**A problem in what the command uses.** It is the whole output:

```console
$ autark8s cluster sync ci --files-only
autark8s: topology/clusters/ci.yaml:
  - at '/node_pools/runners/nodes/ci-runners': additional properties 'data_disk' not allowed
  - at '/node_pools/services/nodes/ci-services': additional properties 'data_disk' not allowed
```

**A problem elsewhere.** One line on stderr, and the command goes on:

```console
$ autark8s cluster sync production --files-only
warning: topology/clusters/ci.yaml has 2 problems in what this command does not use: `autark8s check` lists them
production's files match its topology
```

With one problem, and with two files:

```text
warning: topology/clusters/ci.yaml has a problem in what this command does not use: `autark8s check` shows it
warning: topology/clusters/ci.yaml and topology/clusters/observability.yaml have problems in what this command does not use: `autark8s check` lists them
```

## Scenarios

**1. A command refuses a cluster's file that it would misread**

- **Resolves:** a misspelt field no longer takes storage or issuers out of my cluster's files, for Flux to take out of the cluster. I am told the field.
- **Given** a `ci.yaml` with `data_disk:` for `data_disks:`
- **When** I run `autark8s cluster sync ci`, or another command that works from the whole file, such as `cluster signal add ci traces`
- **Then** it is refused with [the first text above](#what-it-prints), and nothing is written
- **Test:** unit, in `topology`, pure: `ParseCluster` on a text, comparing the whole error. The cases are `data_disk:`, `certificate:`, `role: wroker`, and a VM's name in two pools. Red today: each is read without an error.

**2. A problem elsewhere is one line, and the command goes on**

- **Resolves:** someone else's half-finished edit of `ci` does not stop my work on `production`, and I hear of it.
- **Given** the same `ci.yaml`
- **When** I run `autark8s cluster sync production`
- **Then** it does what it does today, after [the warning line](#what-it-prints) on stderr
- **Test:** unit, in `topology`: `Elsewhere` on a temporary folder with cluster files, comparing the whole line for no broken file, one with one problem, one with two, and two files. Red today: there is no such function.

**3. `host remove` gets past a fault it does not need, and not past one it does**

- **Resolves:** I can take a dead host out of the project without first correcting an unrelated field, and a VM on that host is not missed.
- **Given** a dead host `xeon-w2145`, which `ci.yaml` lists
- **When** `ci.yaml` has `certificate:` for `certificates:`, and I run `autark8s host remove xeon-w2145`
- **Then** it goes on as today, after the warning line
- **And** with `hst:` for `host:` in the VM `ci-runners`, it is refused before it reads any state:

  ```text
  autark8s: topology/clusters/ci.yaml:
    - at '/node_pools/runners/nodes/ci-runners': additional properties 'hst' not allowed
    - at '/node_pools/runners/nodes/ci-runners': missing property 'host'
  ```

- **Test:** unit, in `topology`, pure: `ParseCluster` with the fields `ListedHosts` and `NodePools`. With `certificate:` it gives the hosts and the nodes; green today, and red when a build has only scenario 1. With `hst:` it gives the whole error above; red today. A third case, `Telemetry` on a file with `telemetri:`, is [the rule for a field that may be absent](#the-interface).

What stays as it is has no scenario: what a valid file does, a bad name, a cluster with no file, and the host plays, which check the whole project already.

## The interface

`topology` keeps the two functions it has, and gets one more:

```go
// ReadCluster reads the cluster's topology file, and refuses it with every problem it has.
// A caller that names fields is refused only for those and the name, and gets only those.
func ReadCluster(root, cluster string, fields ...Field) (Cluster, error)

// ParseCluster is ReadCluster for a text that is not the file's yet, or was read already.
func ParseCluster(cluster string, raw []byte, fields ...Field) (Cluster, error)

// Elsewhere is the line that warns of files with problems, or "".
// A command prints it once its own reads have passed, so what is left is in what it does not use.
func Elsewhere(root string) string
```

Three commands against it:

```go
// cluster patch add: the whole file.
c, err := topology.ReadCluster(root, p.Cluster)

// cluster add, for the next free ID: one field of every cluster.
c, err := topology.ReadCluster(root, name, topology.ID)

// host remove: what says which VMs are on the host.
c, err := topology.ParseCluster(name, raw, topology.ListedHosts, topology.NodePools)
```

- **The names are the builder's.** `topology.Hosts` is taken: it lists the host files.
- **The short call is the strict one.** Most callers change nothing and get the refusal. Reading less has to be asked for, by the field's name.
- **What was not judged can't be used by mistake:** a field that was not named is empty in the result.
- **No command learns how a problem was found.** It gets an error to return, or a line to print. The schema, its narrowing, the name, the duplicate VM and the order of the lines stay inside.
- **`Elsewhere` takes no list of what was used.** The reads have passed, so every problem left is outside them. That also holds for a file of which the command used a part. In 4.2 to 4.4 it covers more files, and no caller changes.
- **A field that is named, may be absent and is absent,** such as `telemetry`: an unknown field at the top of the file could be it, misspelt. So that blocks too, inside `topology`. Without it, a sync of the ingest's cluster would take `telemetri:` for a cluster that sends nothing.
- **Considered and turned down:** a handle on the project that records what each command asked, and warns of the rest. It needs no fields, but every function that takes the project's folder would have to take the handle.

## The entry points

| #   | Place                                                                                                                                                   | What changes                                                                                                                                                                                                                | Scenario |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| E1  | `topology/topology.go:154`, `:166`                                                                                                                      | The two reads ask `Validate`, or the schema narrowed to the fields (`topology/validation.go:37`, which `ParseHostIdentity` uses). The path in a message is the project's, not the machine's                                 | 1, 3     |
| E2  | `topology`, new                                                                                                                                         | `Elsewhere`                                                                                                                                                                                                                 | 2        |
| E3  | `cmd/cluster/sync.go:79`, `cmd/cluster/signal.go:135`, and `cluster add`, `patch add`, `component add`, `bootstrap`, `upgrade`; `cmd/host/remove.go:89` | Print the warning after the last read of a cluster's file, before the first other line, question or write. One helper prints it                                                                                             | 2, 3     |
| E4  | `hostremoval/look.go:77`, `hostremoval/edit.go:52`                                                                                                      | `ListedHosts` and `NodePools`. The clusters are parsed before the loop that runs `tofu` (`look.go:49`): in the loop, a refusal gets the advice `if ci was never built, move ... out of that folder`, which is not its fault | 3        |
| E5  | `topology/topology.go:249` `ClusterIDs`                                                                                                                 | `ID`                                                                                                                                                                                                                        |          |
| E6  | `entail/passwords.go:256`, `:458`, `:515`; `cmd/cluster/signal.go:236`                                                                                  | `Telemetry`. `signal list` gives a refused cluster its `broken` row, as it does for a wrong name                                                                                                                            |          |
| E7  | `project/vswitch.go:66`, `cmd/cluster/access.go:42`, `:215`                                                                                             | `Name`: they ask only whether the cluster exists. `access.go:42` is `open`, which every `cluster` command calls first                                                                                                       |          |
| E8  | `access/access.go:113`, `access/oidc.go:45`                                                                                                             | [The question](#the-question)                                                                                                                                                                                               |          |
| E9  | `update/cluster_certificate_issuers.go:213`, `:249`                                                                                                     | `Certificates`, the only field the step reads                                                                                                                                                                               |          |
| E10 | `cmd/completion/completion.go:329`                                                                                                                      | `NodePools`, for the VMs and pools that Tab offers                                                                                                                                                                          |          |
| E11 | `docs/project/topology.md:219`                                                                                                                          | One sentence: the commands refuse what `topology-schema` refuses                                                                                                                                                            |          |

**Get scenario 1 with no change of their own:** `dns/cluster.go:35`, `entail/entail.go:162`, `project/patch.go:35`, `project/component.go:52`, `component/openbao.go:36`, `bootstrap/build.go:71`, `cmd/cluster/upgrade.go:59`, and `cmd/cluster/sync.go:333`. `observability set` and `unset` get it too: they write the files of every cluster, so each cluster's file is in use.

## The release note

Under `Changed`, kind `cli`. **An adopter need not act** when `autark8s check` passes: every file this refuses fails `topology-schema` today. When it fails, the commands now stop at a field that `check` already names. So it is not breaking.

> **A command no longer works from a cluster file that `autark8s check` refuses.** A misspelt field was read as absent: with `data_disk` for `data_disks`, `autark8s cluster sync` took TopoLVM out of the cluster's files. The command now names the field and writes nothing. A problem in the file of another cluster, or in a field the command does not use, gives one warning line and does not stop it.

## The question

**What stops `cluster kubeconfig` and `cluster talosconfig`?** The plan says that a command which names a cluster uses its file, and does not list these two among the repairs. They are what someone reaches for when a cluster is down, and they write nothing in the project. `cluster prove public-reply` reads the same.

- **A. The fields they use (recommended):** `id`, `api_hostname` and `node_pools`, or `api_hostname` alone for `kubeconfig --oidc`. A stray `certificate:` gives the warning line and a kubeconfig. Today a misspelt `api_hostname` gives one for `https://:6443`, by the code (`access/oidc.go:55`), and that would be refused. A fault in any VM still stops them.
- **B. The whole file,** as the plan reads. One rule for every `cluster` command. A field that has nothing to do with reaching the cluster then stands between a person and a cluster that is down.

The evidence is from the code. Neither command was run, because both open the cluster's secrets.

## Settled by the specifier

- **No line `nothing was written` after a refusal,** which the plan's example has. `topology` can't know it, each command would have to add it, and the refusal is the whole output.
- **One wording for the warning,** where the plan has three: a file that is not used, a file used in part, and a repair. It is true of all three.
- **The warning does not ask Git which files `check` skips.** A cluster file that Git ignores is rare, and the answer would cost every command a run of `git`. For such a file, the line points at a `check` that shows nothing.
- **`cluster sync --check` prints no warning.** `cluster-files` runs it once per cluster, and the plan says that `check` prints none.
- **`cluster tofu` reads the name only, and prints no warning.** What follows `--` is OpenTofu's, as the plan has it.
- **A fault in any VM stops `host remove`,** also a misspelt `vcpu`. The command lists the disks that are lost with the host, and `data_disk:` would hide one. The way on is to correct the field it names.
- **Findings get their kind and places inside `topology` when a part needs them,** which is 4.6. In this part each has one place, and no caller would read them.
- **`update` stops at a file that states no `certificates` and has an unknown field at the top,** since the step writes the block that field may be. It goes past a fault in any other field the schema knows.
- **No live run on a cluster.** Everything new is computed by our own code. The build runs scenarios 1 and 2 with the built CLI on a copy of the reference project. `host remove` needs the clusters' state, so its new read is shown by the tests alone.

## Found, not in this iteration

- **The refusal of an empty `api_hostname`** has two spaces where the value would be (`api_hostname  is not below ...`). With this part, nobody meets it for a misspelt field.
