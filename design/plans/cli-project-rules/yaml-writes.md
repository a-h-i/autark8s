# The YAML layer and the project facade

Status: approved 2026-12-30 (the maintainer decided the shape; two design reviews)

Iteration 7 of [the plan](design.md#the-iterations), for [#1834](https://github.com/a-h-i/autark8s/issues/1834). It also carries iterations 4 to 6. What the maintainer decided, in his words, is in [decisions.md](decisions.md#the-yaml-layer-and-the-facade). Every pull request of [the order](#3-the-order) is built.

```mermaid
flowchart TB
  cmd["commands<br/>flags, questions, output"]
  work["hetzner, dns, entail, ansible, hostremoval, bootstrap"]
  model["model: the facade<br/>Project, Settings, Cluster, Host, VSwitch"]
  project["project<br/>settings' meaning, starters, secrets, SSH"]
  parts["component, kustomization<br/>the catalogue, lists of manifests"]
  topology["topology<br/>paths, names, checked reads, the rules"]
  yamledit["yamledit<br/>read, hold, change, write YAML"]
  cmd --> work & model
  work --> model
  model --> project & topology & yamledit
  project --> parts & topology & yamledit
  parts --> topology & yamledit
  topology --> yamledit
```

## 1. The base layer: `cli/internal/yamledit`

Built: `cli/internal/yamledit/file.go`.

It reads YAML, holds it, changes it and writes it, on `go.yaml.in/yaml/v4`, with one set of load and dump options in one place. Nothing of autark8s is in it.

- `Parse(text) (*File, error)`, `File.Docs()`, `File.Bytes()`
- On a node: `Get(keys...)`, `Items()`, `Decode(v)`, `Set(value, keys...)`, `Append(value, keys...)`, `Remove()`
- `Marshal(value)`, and `Quoted`, a string that is always written in quotes

It also keeps a few node functions, on the same options: `Decode`, `DecodeNode`, `Read`, `Edit`, `Encode`, and small lookups in a node. `update`'s steps, `kustomization`, `component` and `storepatch` use them, for two things a `File` does not give:

- **Moving a value with its comments, or finding where it stands in the text.** A `File` holds data, and its interface gives no comments and no positions.
- **Reading an old project.** `Parse` refuses a key that a map has twice, and `kustomize` accepts one, so a project can have it. `update` still has to read that project.

Nothing is added to them. A new caller uses `File`.

A `File` promises nothing about spacing, blank lines or comments, and checks nothing about them. Its first caller is `admin remove`, which also settles [#1938](https://github.com/a-h-i/autark8s/issues/1938).

It uses v4 as [strategy 3 of the migration guide](https://github.com/yaml/go-yaml/blob/main/docs/v3-to-v4-migration.md) says: `Load` and `Dump`, functional options, and the line of an error from `*yaml.LoadErrors`.

## 2. The facade: `cli/internal/model`

A command opens the project, takes a thing from it, changes it in memory and saves it. For these files it never sees YAML, a path or a check. The name is that of the page on these files, [the project model](../../the-project-model.md); `project` is taken.

| Type       | Taken with                                | Reads                                                           | Changes                                                                                 |
| ---------- | ----------------------------------------- | --------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| `Project`  | `model.Open(root)`                        | The names of its clusters, hosts and vSwitches, and `Elsewhere` | `AddCluster`, `AddHost`, `AddVSwitch`, `SyncSecrets`                                    |
| `Settings` | `p.Settings()`                            | Admins, repo, DNS, ingest, certificates, state                  | `AddAdmin`, `RemoveAdmin`, `SetRepo`, `SetIngest`, `UnsetIngest`                        |
| `Cluster`  | `p.Cluster(name)`, `p.WholeCluster(name)` | What `topology.Cluster` holds                                   | `AddSignals`, `RemoveSignals`, `AddRetention`, `RemoveHost`, `AddComponent`, `AddPatch` |
| `Resolved` | `c.Resolve()`                             | The cluster with its hosts, its vSwitch and the settings used   | None: `cluster sync` and what it calls read from it                                     |
| `Host`     | `p.Host(name)`                            | What `topology.Host` holds                                      | `SetHardware`, `Check`, `Delete`                                                        |
| `VSwitch`  | `p.VSwitch(name)`                         | ID, VLAN, subnets, clusters and their addresses                 | `AddClusters`, `RemoveClusters`, `SetNetwork`, `SetID`, `Check`, `Delete`               |

`Settings`, `Cluster`, `Host` and `VSwitch` each have `Save()`. With nothing changed it writes nothing. `Settings` also has `SaveWithSecrets()`: it saves, and then brings the secrets in line, or skips that in a project with no age key. `admin add` and `admin remove` use it. The rule stays in `project`.

`Cluster` stands for the whole cluster: its topology file, and its folders under `kubernetes/` and `talos/`. `AddComponent(name)` takes any component, and `AddPatch(patch)` one for every node, a role, a pool or a node. The work stays in `project`, `component` and `kustomization`, which give the facade texts and write nothing. `Save` prepares every text before it writes the first, so a file that can't take its change leaves nothing behind. A second change before one `Save` starts from the text the first one prepared. A write that the disk refuses can still stop halfway.

`Resolved` also gives the names, IDs and telemetry of the other clusters. It sees changes to `Settings` and to the cluster that are not saved yet, which `observability set` and `cluster signal add` plan with.

### Where the rules run

The facade has no rule of its own. It calls `topology`, and `project` for what a setting means, such as the last admin with an age key. The vSwitch's rules outside the schema are in `topology`: `CheckSubnets` and the refusal of aliases and nulls. `CheckAddresses` runs when the subnets change, so `vswitch cluster add` and `remove` don't run it.

- **Reading:** opening a file checks its name, and that it is one YAML document. A method checks the parts it reads. `Resolve` checks each file it follows against its schema, and by the other rules for the parts it uses, and refuses a listed host with no file, or an ID used twice. A command that needs one whole file, such as `cluster patch add`, opens it with `p.WholeCluster`.
- **A rule across files runs in the change that needs it.** `AddClusters` refuses a cluster the project lacks or one on another vSwitch. `RemoveClusters` opens no other file, as today.
- **A change refuses a fault in the part as it was read,** before the change. A removal does not judge what it removes: `RemoveClusters` judges the clusters it leaves. `SetIngest` and `UnsetIngest` don't judge the old cluster name, and `SetRepo` the old URL, which they replace. A bad name under `clusters` stops no change ([the project model](../../the-project-model.md#where-autark8syaml-names-a-cluster)).
- **`Cluster.RemoveHost` judges the hosts and VMs of the whole cluster,** before the change and after it, not only the host's: a VM with a misspelt field could be one on it. A fault in another field warns.
- **`Save` runs every rule that involves a changed part** on the text it is about to write, not only the schema of that part. New subnets are checked against the addresses of the unchanged clusters.
- **An unknown field at the top of a file refuses every `Save` of that file,** since it could be any part, misspelt. In a cluster or vSwitch file the command only reads for another cluster's sake, it gives the warning line. At the top of `autark8s.yaml` it also refuses every read of a setting. Only [the repairs the decision names](decisions.md#a-command-is-refused-for-what-it-uses-and-warned-about-the-rest) go past it. In `autark8s.yaml` they are `admin remove` and `repo set`; under `topology/`, `host pull`, `host remove` and the refresh in `hetzner vswitch sync`. In `admin remove`, `SaveWithSecrets` saves the removal, and then refuses the secrets step before it writes `.sops.yaml`, naming the field. That is the one refusal after a first write.
- **A fault inside another known part warns and does not stop.** `p.Elsewhere()` gives the warning line, for what the command already opened and no more, and a command prints it on stderr after its reads and before its first write.
- **Nothing new is refused after the first write.** `Check` is what `Save` checks, without writing. `hetzner vswitch sync` calls it before it creates anything at Robot. `cluster add` resolves the files it will use before its first secret.
- **`VSwitch.Check` and `Save` also refuse when a file read for the change has changed since.** For the cluster and host files, which say what servers belong on the vSwitch, only `Check` does. Nothing in the vSwitch's file comes from them, and a vSwitch that Robot has just made must get its ID saved whatever happened to them. `hetzner vswitch sync` calls `Check` again before it adds and removes servers, and stops there.

`topology` gets one function for all of this: check these parts of this file.

### Three commands

Error handling is left out.

```go
// vswitch cluster add ingress staging
p := flags.Project(cmd)
v := p.VSwitch("ingress")
change := v.AddClusters("staging") // refused here: no such cluster, or on another vSwitch
warn(p.Elsewhere())
v.Save()                           // refused here: the new text breaks a rule
report(change)
```

```go
// admin remove bob
s := p.Settings()
removed := s.RemoveAdmin("bob") // refused here: the last admin with an age key
secrets := s.SaveWithSecrets(ctx, env) // also when bob was gone already: it finishes an interrupted run
report(removed, secrets)
```

```go
// cluster sync ci
used := p.Cluster("ci").Resolve() // refused here: every fault in a file it uses
zones := dns.For(used)
files := entail.For(used, zones.Bridge())
```

### What happens to `project`

It stays under the facade and shrinks.

- **It gives up** every edit of `autark8s.yaml`, the vSwitch files and the host files: `Declaration`, `switch_clusters.go`, `switch_keeps.go`, and the readers that each open the settings again.
- **It keeps** what a component or a Talos patch changes, as texts for the facade to write. It also keeps what each settings section means, the starters, `.sops.yaml` and the re-encryption, the passphrases, and reading hardware over SSH.
- **Why under:** `entail`, `dns`, `hetzner`, `ansible`, `hostremoval` and `bootstrap` import `project` today. They move to the facade one at a time, and nothing in `project` has to import what is above it.
- **The alternative** is that `project` becomes the facade: no new package, and the better name. It would put the simple front in the same package as 5,000 lines of SSH, `sops` and templates.
- **What keeps commands on the facade:** each pull request deletes the old exported function with its last caller.

## 3. The order

Each row is one pull request, with its release note where an adopter sees a refusal. The numbers of the last column are those of [the plan](design.md#the-iterations).

| PR  | Brings                                                                                                                                                                                                                    | After | Settles                                  |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----- | ---------------------------------------- |
| 1   | The base layer, with `admin remove`                                                                                                                                                                                       |       | #1938                                    |
| 2   | Built: the facade, with `VSwitch`, `vswitch cluster add` and `remove`, and the warning line                                                                                                                               | 1     | The rules on a vSwitch's clusters        |
| 3   | Built: the rest of `VSwitch`: `vswitch add`, `hetzner vswitch status`, `sync` and `delete`. How `sync` reads clusters and hosts, and its guard on them, came with 6                                                       | 2     | 4.3, 4.6 for vSwitches, 5 (conflicts)    |
| 4   | Built: `Settings`, with `admin`, `repo`, `observability` and `secret`. `cluster signal` and `component add` of LGTM came with 5, `cluster sync` and `cluster add` with 7                                                  | 2     | 4.4 for its commands                     |
| 5   | Built: `Cluster` and `WholeCluster`, with `cluster signal`, `component`, `patch`, `upgrade`, `bootstrap`, `kubeconfig` and `talosconfig`                                                                                  | 2     | 4.1, 5 (the signal plan)                 |
| 6   | Built: `Host`, and `RemoveHost` of `Cluster`: `host add`, `pull`, `remove`, `unlock`, `passphrase`, `prove`, `replace-drive`, and `hetzner host`, with the clusters and hosts `hetzner vswitch sync` reads                | 3, 5  | 4.2, 5 (`host remove`, Hetzner decoding) |
| 7   | Built: `Resolve`: `cluster sync` and `cluster add`, with `dns` and `entail`                                                                                                                                               | 4, 6  | 4.4 with #1511, 4.5, 4.6 for cluster IDs |
| 8   | Built: the whole project: the host plays with their inventory, `check` and Tab                                                                                                                                            | 7     | 5 (missing host file), 6                 |
| 9   | Built: what no command holds: `update`'s steps, `kustomization`, `genflows`, the test tools and the tests. The node functions of `yamledit` with no caller go, and [the rest stay](#1-the-base-layer-cliinternalyamledit) | 8     | The last `gopkg.in/yaml.v3`              |

Known limit: a cluster, host or vSwitch file with a key at its top level that is anchored or not a string is refused whole, by every command that reads it, since the YAML layer reads no name from such a map.

Known limit: `vswitch add` does not see a vSwitch or cluster file edited between its read and its write, as in [#1899](https://github.com/a-h-i/autark8s/issues/1899).

Known limit: where two files that one change would write link to the same file, `Save` refuses and names both. `host remove` refuses the same of every cluster file and the files it deletes.

Known limit: `host remove` does not see a destination's host file, or a cluster file it does not change, edited by hand between its check and its changes. The maintainer accepted such edits during a command as a limit.

Known limit: the refusal of a tag is for a scalar value, such as `!!binary` on a signal's name. A custom tag on a list or a mapping, such as `signals: !own [logs]`, is not examined.

Pull request 7 was a stack of three:

- **Derived files, built:** `entail` makes every text of a plan in memory, on the cluster's changes that are not saved yet, and writes none when a file it read has changed. `model.Files` holds the texts for both `Cluster` and `entail`. `entail` no longer uses `gopkg.in/yaml.v3`. `yamledit` writes double quotes where a text needs quotes, as the generated files have had them, so no project's generated files change.
- **`Resolve`, built:** `dns` and `entail` read from it, with `cluster sync`, `cluster signal`, `component add` of LGTM and `observability` ([the project model](../../the-project-model.md#how-a-clusters-commands-read-and-write-its-files)). It takes a cluster with no host and no VM, which the schema refuses, as `cluster sync` did.
- **`cluster add`, built:** `p.AddCluster` plans the cluster in memory and resolves it before an artifact is verified or a secret is made, and `Save` writes all of it or nothing. `Settings` has `SetClusterKey`, `DefaultState` and `SetDefaultState` for it. `project` no longer uses `gopkg.in/yaml.v3`.

Known limit: `cluster add` and `update` write derived files after other changes of theirs, so a derived file that can't be made stops them with those changes made. `cluster add` undoes its files then, and stays that way ([decisions.md](decisions.md#the-derived-files-are-planned-after-the-secrets-and-the-writes)). `update` saves topology and tenant files as it goes, and pull request 9 left that as it is.

`observability set` and `unset` read each settings and topology file once for planning, for all clusters: the clusters taken from one `Project` share what was read. Before a write, the files are read again and compared, and one that changed is refused. They resolve every cluster before they ask a DNS driver, in the order of `cluster sync`.

Pull request 8 is a stack of three:

- **The host plays, built:** the inventory comes from `Project.Topology` and `Settings.ForHosts`, and `topology.CheckAcross` holds the rules between files. `mirror.sh` takes the host's drives from the CLI. The files `trust.roots` and an issuer's `ca_roots` name are read once with the cluster's other files, and guarded with them.
- **The writes, built:** `repo set`, `repo host-keys`, `host add`, `host configure` and `host install` check every text before the first write. A host's passphrase is one of the secrets of an `entail` plan, so every passphrase and the hosts' password are encrypted before the first is written.
- **`check` and Tab, built:** `topology-schema` takes its files from `Project.Faults`, which adds the faults between the files that `topology.CheckAcross` finds. The lines about retention and every name Tab offers come from the facade. Tab still reads no file that is a link, and still offers the VMs of a cluster file that is half written.

Known limit: a host play does not catch an edit of `group_vars` or `host_vars` made after its comparison, while it runs. It does not see an edit of `ansible.cfg` or of the collections between its dry run and its real run, nor of an inventory of the person's own. `host replace-drive` compares before its first write, and not between the rounds that fill a drive ([the project model](../../the-project-model.md)).

Known limit: the secrets of a plan are written together, just before its other files. When `component add` of LGTM can't write them, it writes the rest and names the command that makes them.

3, 4 and 5 can be built side by side. [The list of 72 functions](yaml-writes-findings.md) says which pull request moves each.

- **#1903 added YAML code that moves too:** `update/yaml_nodes.go` and `update/tenant_lists.go` in 9, built, with `kustomization`, whose nodes they share; its changes to `project/component.go` in 5, and to `entail` in 7. The facade gets no type for its tenant lists under `kubernetes/<ingest>/apps/lgtm/generated/`: they are derived files, which `entail` writes and no command changes.
- **The update step that states a cluster's periods is on the facade already:** `update/retention.go` calls `AddRetention`. An unknown field at the top of that topology file stops the update, which names the field and the periods to state. What the step reads under `kubernetes/` goes through the node functions.
- **Iterations 4 to 6 are no longer work of their own.** A refusal of iteration 4 needs a place where every command reads, and the facade is that place. Built first, each would change the readers that the adoption then deletes. What a command prints, the repairs and the decisions stay as [design.md](design.md) has them.
- **A command gets a checked read** from `p.WholeCluster(name)`, or from `p.Cluster(name)` for the parts it reads. So the scenarios of 4.1 ([#1943](https://github.com/a-h-i/autark8s/pull/1943)) hold for pull request 5: what is printed and refused stays, and their interface section gives way to this page.
- **No import of `gopkg.in/yaml.v3`** is left in `cli/`, and no line in `cli/go.mod`. The tests and the update journey's tool read with `go.yaml.in/yaml/v4` itself, so what they compare does not depend on the layer they test. `adi/bridge`, `scripts/diagrams` and `scripts/playbook-docs` are modules of their own, and are not part of this.

**Watch:**

- v4 loses the error an `UnmarshalYAML` hook returns: decode to plain data, and check that.
- An error of the library can quote a value, and in v4 its words differ. A message takes its line, and what is wrong only when that is one of the fixed messages `yamledit` lists.
- `component` and `kustomization` are imported by `project`, so they can't import the facade. `component` is given the cluster it asks about.

## Calls made without the maintainer

1. **A fault inside another known part only warns.** `vswitch cluster add` refuses one anywhere in its file today, such as a bad `vlan`, and would warn. One rule for every file then covers the repairs.
2. **The facade is a package of its own,** called `model`.
3. **What a plan reads (4.7 of the approved plan) is dropped.** OpenTofu refuses such a file itself, before it changes a VM. What is lost: `tofu init` may have changed the provider lock file by then, which `cluster sync` names. [#1943](https://github.com/a-h-i/autark8s/pull/1943) proposes the same.
