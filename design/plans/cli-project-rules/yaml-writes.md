# The YAML layer and the project facade

Status: draft

Iteration 7 of [the plan](design.md#the-iterations), for [#1834](https://github.com/a-h-i/autark8s/issues/1834). It also carries iterations 4 to 6. What the maintainer decided, in his words, is in [decisions.md](decisions.md#the-yaml-layer-and-the-facade). Nothing here is built.

```mermaid
flowchart TB
  cmd["commands<br/>flags, questions, output"]
  work["hetzner, dns, entail, ansible, hostremoval, bootstrap"]
  model["model: the facade<br/>Project, Settings, Cluster, Host, VSwitch"]
  project["project<br/>settings' meaning, starters, secrets, SSH"]
  topology["topology<br/>paths, names, checked reads, the rules"]
  yamledit["yamledit<br/>read, hold, change, write YAML"]
  cmd --> work & model
  work --> model
  model --> project & topology & yamledit
  project --> topology & yamledit
  topology --> yamledit
```

## 1. The base layer: `cli/internal/yamledit`

It reads YAML, holds it, changes it and writes it, on `go.yaml.in/yaml/v4`, with one set of load and dump options in one place. Nothing of autark8s is in it.

- `Parse(text) (*File, error)`, `File.Docs()`, `File.Bytes()`
- On a node: `Get(keys...)`, `Items()`, `Decode(v)`, `Set(value, keys...)`, `Append(value, keys...)`, `Remove()`

It promises nothing about spacing, blank lines or comments, and checks nothing about them. Its first caller is `admin remove`, which also settles [#1938](https://github.com/a-h-i/autark8s/issues/1938).

It uses v4 as [strategy 3 of the migration guide](https://github.com/yaml/go-yaml/blob/main/docs/v3-to-v4-migration.md) says: `Load` and `Dump`, functional options, and the line of an error from `*yaml.LoadErrors`.

## 2. The facade: `cli/internal/model`

A command opens the project, takes a thing from it, changes it in memory and saves it. It never sees YAML, a path or a check. The name is that of the page on these files, [the project model](../../the-project-model.md); `project` is taken.

| Type       | Taken with         | Holds                                                         | Changes                                                                   |
| ---------- | ------------------ | ------------------------------------------------------------- | ------------------------------------------------------------------------- |
| `Project`  | `model.Open(root)` | The names of its clusters, hosts and vSwitches                | `AddCluster`, `AddHost`, `AddVSwitch`, `SyncSecrets`                      |
| `Settings` | `p.Settings()`     | Admins, repo, DNS, ingest, certificates, state                | `AddAdmin`, `RemoveAdmin`, `SetRepo`, `SetIngest`, `UnsetIngest`          |
| `Cluster`  | `p.Cluster(name)`  | What `topology.Cluster` holds                                 | `AddSignals`, `RemoveSignals`, `RemoveHost`, `AddComponent`, `AddPatch`   |
| `Resolved` | `c.Resolve()`      | The cluster with its hosts, its vSwitch and the settings used | None: `cluster sync` and what it calls read from it                       |
| `Host`     | `p.Host(name)`     | What `topology.Host` holds                                    | `SetHardware`, `Delete`                                                   |
| `VSwitch`  | `p.VSwitch(name)`  | ID, VLAN, subnets, clusters and their addresses               | `AddClusters`, `RemoveClusters`, `SetNetwork`, `SetID`, `Check`, `Delete` |

`Settings`, `Cluster`, `Host` and `VSwitch` each have `Save()`. With nothing changed it writes nothing.

### Where the rules run

The facade has no rule of its own. It calls `topology`, and `project` for what a setting means, such as the last admin with an age key.

- **A read is checked when its value is used.** `p.Cluster("ci")` gives values only from a file its schema takes. `Resolve` does the same for the hosts, the vSwitch and the settings it follows, and refuses a listed host with no file, or an ID used twice. So how far a command goes is how much is checked, and no command lists files.
- **A rule across files runs in the change that needs it.** `AddClusters` refuses a cluster the project lacks or one on another vSwitch. `RemoveClusters` opens no other file, as today.
- **`Save` checks the text it is about to write, in the parts that changed.** A fault in another part warns and does not stop, so `admin remove` works with a fault under `dns`, and `host pull` with a misspelt `region`. `topology` gets one function for this: check these parts of this file. The narrow read of `host remove` is the same function.
- **Nothing new is refused after the first write.** `Check` is what `Save` checks, without writing. `hetzner vswitch sync` calls it before it creates anything at Robot. `cluster add` resolves the files it will use before its first secret.
- **The warning line** about files not used is printed by `flags.Project`, once, on stderr.

### Three commands

Error handling is left out.

```go
// vswitch cluster add ingress staging
p := flags.Project(cmd)
v := p.VSwitch("ingress")
change := v.AddClusters("staging") // refused here: no such cluster, or on another vSwitch
v.Save()                           // refused here: the new text breaks the schema
report(change)
```

```go
// admin remove bob
s := p.Settings()
removed := s.RemoveAdmin("bob") // refused here: the last admin with an age key
s.Save()
secrets := p.SyncSecrets(ctx, env) // also when bob was gone already: it finishes an interrupted run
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

- **It gives up** every edit of `autark8s.yaml`, the vSwitch files and the host files: `editProject`, `Declaration`, `switch_clusters.go`, `switch_keeps.go`, and the readers that each open the settings again.
- **It keeps** what is not a file held in memory: what each settings section means, the starters, `.sops.yaml` and the re-encryption, the passphrases, and reading hardware over SSH.
- **Why under:** `entail`, `dns`, `hetzner`, `ansible`, `hostremoval` and `bootstrap` import `project` today. They move to the facade one at a time, and nothing in `project` has to import what is above it.
- **The alternative** is that `project` becomes the facade: no new package, and the better name. It would put the simple front in the same package as 5,000 lines of SSH, `sops` and templates, where nothing stops a command from reaching past it.

## 3. The order

Each row is one pull request, with its release note where an adopter sees a refusal. The numbers of the last column are those of [the plan](design.md#the-iterations).

| PR  | Brings                                                                                                                                                                                                  | After   | Settles                                  |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- | ---------------------------------------- |
| 1   | The base layer, with `admin remove`                                                                                                                                                                     |         | #1938                                    |
| 2   | The facade, with `VSwitch` and `vswitch cluster add` and `remove`                                                                                                                                       | 1       | The rules on a vSwitch's clusters        |
| 3   | The rest of `VSwitch`: `vswitch add`, `hetzner vswitch status`, `sync` and `delete`                                                                                                                     | 2       | 4.3, 4.6 for vSwitches, 5 (conflicts)    |
| 4   | `Settings`: `admin`, `repo`, `observability`, `secret`                                                                                                                                                  | 2       | 4.4 with #1511, 6 inside `project`       |
| 5   | `Cluster`: `cluster signal`, `component`, `patch`, `upgrade`, `bootstrap`, `kubeconfig`, `talosconfig`, and the warning line. A pull request of tests only goes first: it completes their cluster files | 2       | 4.1, 5 (the signal plan)                 |
| 6   | `Resolve`: `cluster sync` and `cluster add`, with `dns` and `entail`                                                                                                                                    | 3, 4, 5 | 4.5, 4.6 for cluster IDs                 |
| 7   | `Host`: `host add`, `pull`, `remove`, `unlock`, `passphrase`, `prove`, `replace-drive`, and `hetzner host`                                                                                              | 5       | 4.2, 5 (`host remove`, Hetzner decoding) |
| 8   | The whole project: the host plays with their inventory, `check` and Tab                                                                                                                                 | 6, 7    | 5 (missing host file), 6                 |
| 9   | What no command holds: `update`'s steps, `genflows`, the test tools. The old functions of `yamledit` go                                                                                                 | 8       | The last `gopkg.in/yaml.v3`              |

3, 4 and 5 can be built side by side. [The list of 72 functions](yaml-writes-findings.md) says which pull request moves each.

- **[#1903](https://github.com/a-h-i/autark8s/pull/1903) adds YAML code that moves too, once it is merged:** `update/yaml_nodes.go` and `update/tenant_lists.go` in 9, its changes to `kustomization` and `project/component.go` in 5, and to `entail` in 6. The facade gets no type for its tenant lists under `kubernetes/<ingest>/apps/lgtm/generated/`: they are derived files, which `entail` writes and no command changes.
- **Iterations 4 to 6 are no longer work of their own.** A refusal of iteration 4 needs a place where every command reads, and the facade is that place. Built first, each would change the readers that the adoption then deletes. What a command prints, the repairs and the decisions stay as [design.md](design.md) has them.
- **A command gets a checked read** from `p.Cluster(name)`. So the scenarios of 4.1 ([#1943](https://github.com/a-h-i/autark8s/pull/1943)) hold for pull request 5: what is printed and refused stays, and their interface section gives way to this page.
- **What a plan reads (4.7) has no row.** #1943 proposes to drop it, because OpenTofu refuses such a file itself before it changes a VM. This page agrees.
- **The last import of `gopkg.in/yaml.v3`** in `cli/` goes with pull request 9, and with it the line in `cli/go.mod`. Until then `yamledit` has both sets of functions. `adi/bridge`, `scripts/diagrams` and `scripts/playbook-docs` are modules of their own, and are not part of this.

**Watch:**

- v4 refuses a type whose `UnmarshalYAML` takes a v3 node. The four hooks, three in `project` and one in `secrets`, move in 4 with their readers.
- An error of the library can quote a value, and in v4 its words differ. A message takes only its line, as `topology.NearLine` does.
- `component` is imported by `project`, so it is given the cluster it asks about, and does not import the facade.

## Calls made without the maintainer

1. **`Save` judges the parts that changed.** `vswitch cluster add` refuses a fault anywhere in its file today, and would warn about one outside `clusters`. One rule for every file then covers all the repairs.
2. **The facade is a package of its own,** called `model`.
3. **The vSwitch keeps its guard against an edit between preview and save** (`switch_file.go`), because a call to Robot lies between. No other file gets one.
