Status: approved 2026-12-29 (the maintainer)

# `vswitch cluster add` and `remove`: scenarios

For [#1764](https://github.com/a-h-i/autark8s/issues/1764):

```text
autark8s vswitch cluster add <vswitch> <cluster>...
autark8s vswitch cluster remove <vswitch> <cluster>...
```

Both edit `topology/vswitches/<vswitch>.yaml` and nothing else. They reach no server and no provider. What the maintainer answered is under [Decided](#decided). Read scenarios 5 and 6 with most care: the next sync acts on what they leave.

## The project in the scenarios

The clusters `ci`, `observability`, `production`, `sandbox` and `staging`, and two vSwitches. `sandbox` and `staging` are on none.

```yaml
# topology/vswitches/ingress.yaml
name: ingress
provider_id: 42
vlan: 4000
# Keep the order of subnets: the position of a subnet sets its routing table on the nodes.
subnets:
  - { ip: "198.51.100.0", mask: 29, gateway: "198.51.100.1" }
  - { ip: "192.0.2.0", mask: 29, gateway: "192.0.2.1" }
clusters:
  ci: { addresses: [] } # runs our jobs
  production: { addresses: [{ ip: "192.0.2.3", prefix: 32 }] }
```

```yaml
# topology/vswitches/storage.yaml
name: storage
vlan: 4001
clusters:
  observability: { addresses: [] }
```

## What it prints

Each command starts from the project above, not from what the one before it left. `ingress` has a `provider_id`, and `storage` has none.

```console
$ autark8s vswitch cluster add ingress production staging
ingress lists production already
changed topology/vswitches/ingress.yaml
next: `autark8s hetzner vswitch sync ingress`

$ autark8s vswitch cluster remove ingress production observability
ingress does not list observability
changed topology/vswitches/ingress.yaml
production had the public addresses 192.0.2.3/32: run `autark8s cluster sync production --files-only` to take them out of its files
next: `autark8s hetzner vswitch sync ingress`

$ autark8s vswitch cluster remove ingress observability
ingress does not list observability
nothing changed

$ autark8s vswitch cluster add storage staging sandbox
changed topology/vswitches/storage.yaml
next: connect the hosts of staging, sandbox at your provider, or at Hetzner run `autark8s hetzner vswitch sync storage`

$ autark8s vswitch cluster remove storage observability
changed topology/vswitches/storage.yaml
next: disconnect at your provider the hosts no cluster on storage uses, or at Hetzner run `autark8s hetzner vswitch sync storage`
```

- **The order:** the clusters that change nothing, the changed file, a line for each cluster that had addresses, and one next step at the end.
- **Several names** stand on one line with commas, in the order they were typed. The next step after `add` names only the clusters it added.
- **A refusal** prints the refusal and none of these lines.

## Scenarios

**1. `add` puts clusters on the vSwitch**

- **Given** the project above
- **When** I run `autark8s vswitch cluster add ingress staging`
- **Then** `ingress.yaml` lists `staging` with `addresses: []`
- **And** its other clusters, its comments and the order of its subnets are as they were. The spacing may change ([how the file is written](#how-the-file-is-written))
- **And** the same works on a vSwitch whose file says `clusters: {}`, and with several clusters at once
- **Test:** unit, on the edit as a pure function: the file's bytes and the clusters in, the new bytes out. It compares the whole text, and the result passes the vSwitch schema. One case for the file above, one for `clusters: {}` with two clusters.

**2. `add` leaves a cluster that is on the vSwitch already**

- **Given** `production` on `ingress` with `192.0.2.3/32`
- **When** I run `autark8s vswitch cluster add ingress production staging`
- **Then** `staging` is added, `production` keeps its address, and a line says that it is on `ingress` already
- **And** with `production` alone, the command says so and `nothing changed`, succeeds, writes nothing and gives no next step
- **Test:** unit, the same function: the whole text, which clusters were added and which were on it already. One case for each line above. Red when the entry is written again with `addresses: []`.

**3. `add` refuses what `vswitch add --cluster` refuses**

- **Given** the project above
- **When** I name a cluster that can't be added, whatever the others are
- **Then** the command is refused with the words `vswitch add` uses today, writes nothing and prints nothing else
- **And** the whole request is checked before a cluster counts as on the vSwitch already, in the order `vswitch add` has. First the names, one after the other: each for its grammar, then for being named before. Then that the project has each cluster. Then that none is on another vSwitch

  | I run `autark8s vswitch cluster add`                                     | Refused with                                          |
  | ------------------------------------------------------------------------ | ----------------------------------------------------- |
  | `ingress staging observability`                                          | `cluster observability is on vSwitch storage already` |
  | `ingress observability nope`                                             | `the project has no cluster nope (<its file>)`        |
  | `ingress nope nope`                                                      | `cluster nope is named twice`                         |
  | `ingress production`, with `production` in `storage.yaml` too            | `cluster production is on vSwitch storage already`    |
  | `ingress production`, when the project no longer has that cluster's file | `the project has no cluster production (<its file>)`  |

- **Test:** unit, in `project`, one row each, through the function the command calls: the message, and the file's bytes unchanged. The decision that a cluster is on another vSwitch is [the shared one](#the-decision-that-a-cluster-is-on-one-vswitch).

**4. `remove` takes off the clusters that are listed, and names the others**

- **Given** the project above
- **When** I run `autark8s vswitch cluster remove ingress production observability`
- **Then** `ingress.yaml` no longer lists `production`, and a line says that `ingress` does not list `observability`
- **And** both subnets stay, in their order, and so does `ci`
- **And** every comment stays, also one below `production`, the last entry. Only a comment beside or directly above the removed entry goes with it
- **And** with `observability` alone, the command says so and `nothing changed`, succeeds, writes nothing and gives no next step
- **And** a cluster named twice counts once, as in `cluster signal remove`. `add` refuses it
- **And** when one name breaks the grammar, as in `remove ingress production Ci`, the command is refused and `production` stays
- **Test:** unit, on the edit as a pure function: the whole text, which clusters were not listed, and that the text passes the schema. One case for the command above with a comment below the last entry, one with nothing to take off, one with `production` named twice. The refusal of `production Ci` is a case in `project`: the message, and the bytes unchanged.

**5. Removing the last cluster leaves an explicit empty map**

- **Given** `storage`, with `observability` alone on it
- **When** I run `autark8s vswitch cluster remove storage observability`
- **Then** the file says `clusters: {}`, not `clusters:` with nothing after it, which the schema and `hetzner vswitch sync` refuse
- **And** nothing more is printed than for any other cluster
- **Test:** unit, the same function: the whole text, and it passes the schema.

**6. `remove` repairs a cluster that is on two vSwitches**

- **Given** `production` listed in `storage.yaml` too, by hand, with the address `203.0.113.7/32`. `cluster sync production` refuses that
- **When** I run `autark8s vswitch cluster remove storage production`
- **Then** it is taken off `storage` and stays on `ingress`
- **And** `ingress.yaml` is as it was, byte for byte
- **And** another vSwitch file that can't be read does not stop the command: which clusters come off is decided from the file it edits alone
- **And** a cluster that the project no longer has is taken off too
- **Test:** unit, in `project`, on a project with all three faults: the text of the edited file, the bytes of `ingress.yaml`, and that the result says that the project has no file for `production`, which scenario 9 prints from. It is red once a copy that checks the other vSwitches, or refuses a missing cluster, as `add` does, has failed it.

**7. A file that would fail its schema is not written**

- **Given** `production` on `ingress` with an address the vSwitch schema refuses, such as `{ ip: "192.0.2.3" }` with no prefix. The read that `hetzner vswitch` uses takes it
- **When** I run `autark8s vswitch cluster remove ingress ci`
- **Then** it is refused with what the schema says of the file as it would be written: the path, and `at '/clusters/production/addresses/0': missing property 'prefix'`
- **And** `autark8s vswitch cluster remove ingress production` is refused before anything is saved, although the file would then pass. An address it has to print must be an IPv4 address with a prefix from 0 to 32, as in the schema: `production has an address in topology/vswitches/ingress.yaml that is not an IPv4 address with a prefix from 0 to 32: correct it first`. The bad value is not printed. The address is checked as it is written in the file, before it is converted: the read turns a prefix of `32.5` into 32
- **What this stops:** a schema fault that the edit leaves in the file stops `add` and `remove` from saving until it is corrected, also one in an entry nobody named, and also while `remove` repairs a cluster on two vSwitches. It does not stop:
  - `remove`, when the fault is in another file;
  - a request that changes nothing, because nothing is written;
  - a `remove` that takes the fault out, but for an address it has to print.
- **Test:** unit, in `project`: the first refusal once, on the file above. Then removing `production`, one row for each address. Each refusal leaves the bytes unchanged:

  | The address of `production`                | `remove ingress production` |
  | ------------------------------------------ | --------------------------- |
  | `{ prefix: 32 }`                           | refused                     |
  | `{ ip: "192.0.2.3" }`                      | refused                     |
  | `{ ip: "192.0.2.3\nnext: x", prefix: 32 }` | refused                     |
  | `{ ip: "192.0.2.3", prefix: 33 }`          | refused                     |
  | `{ ip: "192.0.2.3", prefix: 32.5 }`        | refused                     |
  | `{ ip: "0.0.0.0", prefix: 0 }`             | taken off                   |

**8. Each command says what comes next**

- **Given** a change was written
- **When** the command ends
- **Then** it prints the changed-file line, and after it one next-step line:
  - with a `provider_id` in the file: the sync command alone
  - without one: to connect the hosts at the provider after `add`, or to disconnect them after `remove`, or at Hetzner to run the sync
- **Test:** unit, on the output as a pure function of what the command did. It compares all the lines together: `add` and `remove`, each with a `provider_id` and without. The `add` without one has a cluster that was on it already and two that are new, and names only those two.

**9. `remove` names the public addresses that were assigned**

- **Given** `production` on `ingress` with `192.0.2.3/32`, and `ci` with none
- **When** I remove both
- **Then** one line names `production`, `192.0.2.3/32` and the command that takes them out of its files, and no line speaks of addresses for `ci`
- **And** for a cluster the project no longer has, the line ends after the addresses, because that command would refuse
- **How it knows:** before it writes, it looks whether the topology file is there, and does not open it. It looks only for a cluster that comes off and had addresses. The answer changes this line and never whether the cluster comes off. When the lookup fails for another reason, such as a folder it may not read, the line names the command, which then gives the reason
- **Test:** unit, two more cases of the same function: a removal of a cluster with two blocks, one with none and one the project no longer has, and a removal of two clusters with addresses. That a missing file is noticed is in the test of scenario 6. What the lookup's answer means is a pure function with one row here: `fs.ErrPermission` counts as a file that is there.

**10. Tab after `add` offers only what fits**

- **Given** a third vSwitch, `spare`, with `clusters: {}`
- **When** I press Tab after `autark8s vswitch cluster add`
- **Then** I am offered every vSwitch whose file is valid
- **And** then the clusters that are on no vSwitch and not typed yet
- **And** when any vSwitch file can't be read, or is a link, no cluster is offered: that file could list any of them, and Tab follows no link
- **Test:** unit, in the completion package. The vSwitches are what `hetzner vswitch status` offers, which has its test.

  | Typed after `add` | Offered                                        |
  | ----------------- | ---------------------------------------------- |
  | `ingress`         | `sandbox`, `staging`                           |
  | `ingress staging` | `sandbox`                                      |
  | `ingress`         | none, with another vSwitch file that is broken |

  One assertion goes into the test that Tab reads no linked file: with a linked vSwitch file, `add blue` offers no cluster. The check for plain files that `hetzner vswitch delete` has is shared for it. A completion that reads the folder without it follows the link (tried).

**11. Tab after `remove` offers only what fits**

- **Given** the same three vSwitches, and no topology file for `production`
- **When** I press Tab after `autark8s vswitch cluster remove`
- **Then** I am offered the valid vSwitches that list a cluster
- **And** then the clusters on that vSwitch and not typed yet, also one the project no longer has
- **And** another vSwitch file that can't be read changes nothing
- **Test:** unit, in the completion package, with a fourth vSwitch file that is broken:

  | Typed after `remove` | Offered              |
  | -------------------- | -------------------- |
  | nothing              | `ingress`, `storage` |
  | `ingress`            | `ci`, `production`   |
  | `ingress ci`         | `production`         |

## What fits, for Tab

The rule is written for the other vSwitch and signal commands: offer what the project's files show the command can act on ([the project model](../../../the-project-model.md)). Here that is:

| Argument                  | Fits                                                      | Read from               |
| ------------------------- | --------------------------------------------------------- | ----------------------- |
| `add <vswitch>`           | every vSwitch whose file is valid                         | that file               |
| `add ... <cluster>...`    | a cluster with a topology file, that no vSwitch lists     | every vSwitch file      |
| `remove <vswitch>`        | a valid vSwitch that lists a cluster                      | that file               |
| `remove ... <cluster>...` | a cluster this vSwitch lists, with a topology file or not | the vSwitch's file only |

A cluster already on the vSwitch typed is left out of `add`, although the command takes it: it would change nothing.

## Decided

By the maintainer, 2026-12-29. For the last three he took the recommendation without objection.

- **Without a `provider_id`, the next-step line names both ways:** connect or disconnect at the provider, or at Hetzner run the sync. This replaces the line on the issue, which named the provider only.
  - **Why:** a new vSwitch at Hetzner has no `provider_id` until its first `sync --apply`, which makes it in Robot ([the guide](../../../../docs/procedures/hetzner-vswitch.md#declare-or-import)). Someone told only to connect the hosts at the provider makes it in Robot by hand. `sync` then refuses, because Robot has that name or VLAN (`cli/internal/hetzner/vswitch_sync.go:253`). `vswitch add --hetzner` can't import it either, because the file is there (`cli/internal/project/vswitch.go:76`). What is left is to write the `provider_id` by hand, or to remove the file, import, and give the clusters and their addresses again.
  - **Rejected:** the line on the issue alone, and working out from the hosts' files whether they are at Hetzner, which reads every host of the clusters for one line.
- **Removing the last cluster is allowed, and nothing more is said.** The next `hetzner vswitch sync --apply` then disconnects every server. Its preview and the Hetzner guide warn of it.
  - **Rejected:** a line of warning from `remove`, and a refusal without a flag, which would stand in the way of `hetzner vswitch delete`.
- **`remove` names a cluster that is not on the vSwitch, and succeeds,** as `cluster signal remove` does. The others named are taken off.
  - **Rejected:** a refusal of the whole command. The cost accepted: a mistyped name is only seen in the line that says it is not listed.
- **The file is written as `hetzner vswitch sync` saves it** ([below](#how-the-file-is-written)).
  - **Rejected:** a text edit of only the lines of the clusters named. The one for signals is 247 lines.
- **The address line names the command that comes next.** For a cluster on Flux whose address pools change with it, `autark8s check` fails in `cluster-files` until it was run.
- **`add` with nothing to change says so and succeeds,** with no next step.
- **`remove` takes a cluster the project no longer has.** That entry stops `hetzner vswitch sync`, and `topology-schema` passes it. So `remove` never says that the project lacks a cluster: a name that is neither on the vSwitch nor in the project gets the same `ingress does not list nope`.

## How the file is written

Both commands save through the save of `hetzner vswitch sync` (`Declaration.Save`, `cli/internal/project/switch_refresh.go:271`), and add no second writer.

- **It needs one split, to save without binding.** `Save` takes the ID that Robot confirmed and writes it as `provider_id`. It refuses an ID that is not positive, or not the one in the file. These commands have no ID to give, and must add none. The part that encodes and replaces the file becomes the one call that both use.
- **What it is given passes the vSwitch schema,** checked before the file is replaced (scenario 7), as [the rules plan](../../cli-project-rules/design.md#before-the-first-write) asks of every write.
- **The comments and the order stay. The layout may not:** the first edit takes out blank lines and turns `{ addresses: [] }` into `{addresses: []}` on lines nobody touched, once for each file.
- **The comment below a removed last entry is kept by the edit,** not by the save: taking the entry out of the YAML nodes loses it (tried).
- **Not this build:** the maintainer wants the ways the CLI writes YAML, `autark8s.yaml`, patch files and kustomizations among them, to become one module that keeps comments. It would replace the encoding inside that one call, and these commands would not change.

## What the build depends on

It waits for no other pull request.

### Names and identity: iteration 1 of the rules plan

[Iteration 1](../../cli-project-rules/design.md#the-iterations) gives names one rule in the lookups of `topology`. It is built ([the project model](../../../the-project-model.md#names-of-clusters-hosts-and-vswitches)). The edit is in `project`, and these commands get every name through the lookups and add no rule of their own. What a lookup refuses, and its words, are that rule's, in `cli/internal/topology/names.go`, and not repeated here.

| Name                     | If iteration 1 is merged                                 | If it is not                                                                                                                                                        |
| ------------------------ | -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The vSwitch              | The lookup refuses                                       | The read that `hetzner vswitch` uses refuses a bad name, and a file with another name, already                                                                      |
| The clusters of `add`    | The lookup refuses                                       | The name check and the lookup that `vswitch add --cluster` uses. A cluster file that says another name is taken, as `vswitch add` takes it, until iteration 1 is in |
| The clusters of `remove` | The grammar alone refuses, and no cluster file is opened | The name check alone, as `vswitch add --cluster` makes it                                                                                                           |
| The other vSwitch files  | The folder read refuses                                  | One that says another name is read, and the refusal in scenario 3 gives the name it says                                                                            |

So the build does not wait, and does not fill that gap itself. When this comes first, iteration 1 adds the two commands to its table of entry points. When iteration 1 comes first, the build calls its lookups in place of today's name check.

**For iteration 1:** Tab for the clusters of `add` reads every vSwitch file, as Tab for `hetzner vswitch delete` does. Its scenarios name `delete` as the only one that a refused vSwitch file leaves with nothing to offer (row B18 and "For the builder"). `add` is the second.

### The checked read of a vSwitch file: iteration 4 of the rules plan

It is not part of this build. The build checks only the text it is about to write, and that the addresses it has to print are ones the schema takes. If the checked read is merged first, the build uses it, and the check of the addresses is not needed.

### The decision that a cluster is on one vSwitch

It has four owners in Go today: `vswitch add`, the refresh in `hetzner vswitch sync`, the inventory and the address blocks. Iteration 5 of the rules plan makes them one. This build comes first, so it brings the shared decision:

- **One function in `topology`** says which vSwitches list a cluster.
- **`vswitch add` and `vswitch cluster add` both call it,** in the same pull request. There is no fifth copy, and `vswitch add` keeps its words.
- **The other three stay with iteration 5,** which then moves them to a function that exists. Moving them here would put the host plays and the sync into the review of a small command.

If iteration 5 is merged first, the build uses its function.

### Shell completion

Iteration 6 is merged ([#1780](https://github.com/a-h-i/autark8s/pull/1780)), so nothing is waited for.

## Not covered, on purpose

- **The test that walks the command tree** covers the new arguments by itself. It fails for all four when they have no completion (tried), so no scenario repeats it.
- **What is inherited:** `--project`, a vSwitch file that is missing or that the read of `hetzner vswitch` refuses, Tab outside a project, and `vswitch add --cluster`, which does not change.
- **What the sync, the host plays and `cluster sync` do** with the file.
- **Taken from the commands beside these,** and not asked: both write at once with no `--apply`, as `vswitch add` does, because only a file changes; and they need all their arguments and ask for none, as `cluster signal add` does.
- **No live run, stub or fixture project.** Everything new is computed by our own code, so the pull request says `Proven live: no` with that reason.

**At acceptance:** the output of both commands on a copy of the reference project, and the diff of the vSwitch file.

**Pages the build changes:** step 2 of `docs/procedures/put-a-cluster-on-a-vswitch.md`, the hand edits in `docs/procedures/hetzner-vswitch.md`, with a note that `sync` refuses a vSwitch with neither a `provider_id` nor a `vlan`, the completion part of `design/the-project-model.md`, the generated CLI reference, and a release note.

## What was tried

On `main` at `d5e66f19`, and at `2509f99c` for scenarios 3, 7 and 10, with throwaway code that is deleted:

- **The edit on the YAML nodes,** through the read and the encoder the sync uses: comments and the order of subnets stay, and the last removal gives `clusters: {}`. The layout changes and the lost comment were seen here.
- **The refusals of scenario 3,** from the function behind `vswitch add --cluster`: the words and the order were run, with two faults at once.
- **The addresses of scenario 7:** the read takes every one in the table, and the schema refuses all but the last. The one with a line break would print a second line that looks like a next step.
- **On a copy of `examples/reference`:** `topology-schema` passes after an entry is dropped, with `clusters: {}`, and with a cluster that does not exist. `cluster-files` fails after a cluster with an address is dropped, and passes after `cluster sync production --files-only`.
- **An import over a local file:** the function that writes an imported vSwitch, given a Robot ID and a file that is there. It refuses the same name, and another name with the same VLAN. It takes another name with another VLAN. That `sync` refuses is in its tests (`no adoption`), which pass.
- **The command-tree test,** with the two usage lines and no completion: red for all four arguments. This ran on `c658415d`.

Not tried: anything against Robot. What `sync` does with an empty map was read in the code.
