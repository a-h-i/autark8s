Status: draft

# `vswitch cluster add` and `remove`: scenarios

For [#1764](https://github.com/a-h-i/autark8s/issues/1764):

```text
autark8s vswitch cluster add <vswitch> <cluster>...
autark8s vswitch cluster remove <vswitch> <cluster>...
```

Both edit `topology/vswitches/<vswitch>.yaml` and nothing else. They reach no server and no provider. [One question](#open-question) is open, and the scenario that waits for it says so. Read scenarios 5 and 6 with most care: the next sync acts on what they leave.

## The project in the scenarios

The clusters `ci`, `observability`, `production` and `staging`, and two vSwitches. `staging` is on none.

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

The line that starts with `next:` waits for the [open question](#open-question) where the file has no `provider_id`. This one has it, so the line is settled.

```console
$ autark8s vswitch cluster add ingress production staging
production is on ingress already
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
```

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
- **Test:** unit, the same function: the whole text, and which clusters were on it already. One case for each line above. Red when the entry is written again with `addresses: []`.

**3. `add` refuses what `vswitch add --cluster` refuses**

- **Given** the project above
- **When** I name one cluster that can't be added, also after one that can
- **Then** the command is refused with the words `vswitch add` uses today, and the file is as it was:

  | I run                                                        | Refused with                                          |
  | ------------------------------------------------------------ | ----------------------------------------------------- |
  | `autark8s vswitch cluster add ingress staging observability` | `cluster observability is on vSwitch storage already` |
  | `autark8s vswitch cluster add ingress staging nope`          | `the project has no cluster nope (<its file>)`        |
  | `autark8s vswitch cluster add ingress staging staging`       | `cluster staging is named twice`                      |

- **Test:** unit, in `project`, one row each, through the function the command calls: the message, and the file's bytes unchanged. The decision that a cluster is on another vSwitch is [the shared one](#the-decision-that-a-cluster-is-on-one-vswitch).

**4. `remove` takes off the clusters that are listed, and names the others**

- **Given** the project above
- **When** I run `autark8s vswitch cluster remove ingress production observability`
- **Then** `ingress.yaml` no longer lists `production`, and a line says that `ingress` does not list `observability`
- **And** both subnets stay, in their order, and so does `ci`
- **And** every comment stays, also one below `production`, the last entry. Only a comment beside or directly above the removed entry goes with it
- **And** with `observability` alone, the command says so and `nothing changed`, succeeds, writes nothing and gives no next step
- **And** a cluster named twice counts once, as in `cluster signal remove`. `add` refuses it
- **Test:** unit, on the edit as a pure function: the whole text, which clusters were not listed, and that the text passes the schema. One case for the command above with a comment below the last entry, one with nothing to take off, one with `production` named twice.

**5. Removing the last cluster leaves an explicit empty map**

- **Given** `storage`, with `observability` alone on it
- **When** I run `autark8s vswitch cluster remove storage observability`
- **Then** the file says `clusters: {}`, not `clusters:` with nothing after it, which the schema and `hetzner vswitch sync` refuse
- **And** nothing more is printed than for any other cluster
- **Test:** unit, the same function: the whole text, and it passes the schema.

**6. `remove` repairs a cluster that is on two vSwitches**

- **Given** `production` listed in `storage.yaml` too, by hand. `cluster sync production` refuses that
- **When** I run `autark8s vswitch cluster remove storage production`
- **Then** it is taken off `storage` and stays on `ingress`
- **And** another vSwitch file that can't be read does not stop the command: it uses only the file it edits
- **And** a cluster that the project no longer has is taken off too: its topology file is not looked for
- **Test:** unit, in `project`, on a project with all three faults: the text of the edited file. It is red once a copy that checks the other vSwitches, or looks the cluster up, as `add` does, has failed it.

**7. Each command says what comes next**

- **Given** a change was written
- **When** the command ends
- **Then** it prints the changed-file line, and after it one next-step line:
  - with a `provider_id` in the file: `autark8s hetzner vswitch sync <vswitch>`
  - without one: that the hosts are connected at the provider
- **Test:** unit, on the line as a pure function of the vSwitch's name and whether it has a `provider_id`.
- **Waits for:** [the open question](#open-question), for the words without a `provider_id`.

**8. `remove` names the public addresses that were assigned**

- **Given** `production` on `ingress` with `192.0.2.3/32`, and `ci` with none
- **When** I remove both
- **Then** one line names `production`, `192.0.2.3/32` and the command that takes them out of its files, and no line speaks of addresses for `ci`
- **And** for a cluster the project no longer has, the line ends after the addresses, because that command would refuse
- **Test:** unit, on the lines as a pure function of the entries that were dropped and whether the project has the cluster: one with two blocks, both named in the file's order, one with none, and one the project no longer has.

**9. Tab after `add` offers only what fits**

- **When** I press Tab after `autark8s vswitch cluster add`
- **Then** I am offered every vSwitch whose file is valid: `ingress`, `storage`
- **And** after `ingress`, the clusters that are on no vSwitch and not typed yet: `staging`
- **And** when any vSwitch file can't be read, no cluster is offered: that file could list any of them, and `add` would refuse
- **Test:** unit, in the completion package: one row for each line above.

**10. Tab after `remove` offers only what fits**

- **When** I press Tab after `autark8s vswitch cluster remove`
- **Then** I am offered the valid vSwitches that list a cluster: `ingress`, `storage`, and not one with `clusters: {}`
- **And** after `ingress`, the clusters on it and not typed yet: `ci`, `production`
- **And** another vSwitch file that can't be read changes nothing for `ingress`
- **Test:** unit, in the completion package: one row for each line above.

## What fits, for Tab

The rule is written for the other vSwitch and signal commands: offer what the project's files show the command can act on ([the project model](../../../the-project-model.md)). Here that is:

| Argument                  | Fits                                                      | Read from               |
| ------------------------- | --------------------------------------------------------- | ----------------------- |
| `add <vswitch>`           | every vSwitch whose file is valid                         | that file               |
| `add ... <cluster>...`    | a cluster with a topology file, that no vSwitch lists     | every vSwitch file      |
| `remove <vswitch>`        | a valid vSwitch that lists a cluster                      | that file               |
| `remove ... <cluster>...` | a cluster this vSwitch lists, with a topology file or not | the vSwitch's file only |

A cluster already on the vSwitch typed is left out of `add`, although the command takes it: it would change nothing.

## Open question

**What is the next step for a vSwitch without a `provider_id`?** The maintainer has not decided it.

The line settled on the issue says that the hosts are connected at the provider. That is wrong for one case, a new vSwitch at Hetzner:

- The [Hetzner guide](../../../../docs/procedures/hetzner-vswitch.md#declare-or-import) has the adopter declare it with `vswitch add` and attach the clusters. The first `sync --apply` makes it in Robot and saves the `provider_id`.
- An adopter who follows the line makes it in Robot by hand instead, with the name or the VLAN of the file. `sync` then refuses, because Robot has that name or VLAN (`cli/internal/hetzner/vswitch_sync.go:253`).
- **It can't be imported either.** `vswitch add --hetzner` imports only when there is no local declaration: it says `storage already exists` (`cli/internal/project/vswitch.go:76`). Under another name with the same VLAN it says `vlan 4001 is vSwitch storage's`.
- **The way out is by hand:** write the `provider_id` into the file, or remove the file, import, and give the clusters and their addresses again.

`remove` also needs other words than `add`.

- **A, recommended:** one line that covers both cases.

  ```text
  add:    next: connect the hosts of staging at your provider, or at Hetzner run `autark8s hetzner vswitch sync storage`
  remove: next: disconnect at your provider the hosts no cluster on storage uses, or at Hetzner run `autark8s hetzner vswitch sync storage`
  ```

  Cost: a longer line, and someone at another provider reads a Hetzner command.

- **B:** the settled line alone. Cost: the wrong path above, on the way the guide describes.
- **C:** work out from the hosts' files whether they are at Hetzner. Cost: the command reads every host of the clusters, for one line.

With a `provider_id`, the line is ``next: `autark8s hetzner vswitch sync ingress` `` in each option.

## Decided

By the maintainer, 2026-12-29. For the last three he took the recommendation without objection.

- **Removing the last cluster is allowed, and nothing more is said.** The next `hetzner vswitch sync --apply` then disconnects every server. Its preview and the Hetzner guide warn of it.
  - **Rejected:** a line of warning from `remove`, and a refusal without a flag, which would stand in the way of `hetzner vswitch delete`.
- **`remove` names a cluster that is not on the vSwitch, and succeeds,** as `cluster signal remove` does. The others named are taken off.
  - **Rejected:** a refusal of the whole command. The cost accepted: a mistyped name is only seen in the line that says it is not listed.
- **The file is written as `hetzner vswitch sync` saves it** ([below](#how-the-file-is-written)).
  - **Rejected:** a text edit of only the lines of the clusters named. The one for signals is 247 lines.
- **The address line names the command that comes next,** because `autark8s check` fails in `cluster-files` until it was run.
- **`add` with nothing to change says so and succeeds,** with no next step.
- **`remove` takes a cluster the project no longer has.** That entry stops `hetzner vswitch sync`, and `topology-schema` passes it. So `remove` never says that the project lacks a cluster: a name that is neither on the vSwitch nor in the project gets the same `ingress does not list nope`.

## How the file is written

Both commands save through the save of `hetzner vswitch sync` (`Declaration.Save`, `cli/internal/project/switch_refresh.go:271`), and add no second writer.

- **It needs one split.** Today it also writes the `provider_id`, and refuses a file without one (tried). The part that encodes and replaces the file becomes the one call that both use.
- **The comments and the order stay. The layout may not:** the first edit takes out blank lines and turns `{ addresses: [] }` into `{addresses: []}` on lines nobody touched, once for each file.
- **The comment below a removed last entry is kept by the edit,** not by the save: taking the entry out of the YAML nodes loses it (tried).
- **Not this build:** the maintainer wants the ways the CLI writes YAML, `autark8s.yaml`, patch files and kustomizations among them, to become one module that keeps comments. It would replace the encoding inside that one call, and these commands would not change.

## What the build depends on

It waits for no other pull request.

### Names and identity: iteration 1 of the rules plan

[Iteration 1](../../cli-project-rules/design.md#the-iterations) gives names one rule in the lookups of `topology`. [Its scenarios](../../cli-project-rules/iterations/1-names-scenarios.md) are approved. The edit is in `project`, and these commands get every name through the lookups and add no rule of their own. What a lookup refuses, and its words, are iteration 1's scenarios and not repeated here.

| Name                     | If iteration 1 is merged                                 | If it is not                                                                                                                                                        |
| ------------------------ | -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The vSwitch              | The lookup refuses                                       | The read that `hetzner vswitch` uses refuses a bad name, and a file with another name, already                                                                      |
| The clusters of `add`    | The lookup refuses                                       | The name check and the lookup that `vswitch add --cluster` uses. A cluster file that says another name is taken, as `vswitch add` takes it, until iteration 1 is in |
| The clusters of `remove` | The grammar alone refuses, and no cluster file is opened | The name check alone, as `vswitch add --cluster` makes it                                                                                                           |
| The other vSwitch files  | The folder read refuses                                  | One that says another name is read, and the refusal in scenario 3 gives the name it says                                                                            |

So the build does not wait, and does not fill that gap itself. When this comes first, iteration 1 adds the two commands to its table of entry points. When iteration 1 comes first, the build calls its lookups in place of today's name check.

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
- **What is inherited:** `--project`, a vSwitch file that is missing or malformed, Tab outside a project, Tab on a linked file, and `vswitch add --cluster`, which does not change.
- **What the sync, the host plays and `cluster sync` do** with the file.
- **Taken from the commands beside these,** and not asked: both write at once with no `--apply`, as `vswitch add` does, because only a file changes; and they need all their arguments and ask for none, as `cluster signal add` does.
- **No live run, stub or fixture project.** Everything new is computed by our own code, so the pull request says `Proven live: no` with that reason.

**At acceptance:** the output of both commands on a copy of the reference project, and the diff of the vSwitch file.

**Pages the build changes:** step 2 of `docs/procedures/put-a-cluster-on-a-vswitch.md`, the hand edits in `docs/procedures/hetzner-vswitch.md`, the completion part of `design/the-project-model.md`, the generated CLI reference, and a release note.

## What was tried

On `main` at `d5e66f19`, with throwaway code that is deleted:

- **The edit on the YAML nodes,** through the read and the encoder the sync uses: comments and the order of subnets stay, and the last removal gives `clusters: {}`. The layout changes and the lost comment were seen here.
- **The refusals of scenario 3,** from `vswitch add --cluster`: a missing cluster and a cluster named twice were run. The words for a cluster on another vSwitch are from its test.
- **On a copy of `examples/reference`:** `topology-schema` passes after an entry is dropped, with `clusters: {}`, and with a cluster that does not exist. `cluster-files` fails after a cluster with an address is dropped, and passes after `cluster sync production --files-only`.
- **The import of the open question:** the function that writes an imported vSwitch, given a Robot ID and a file that is there. It refuses the same name, and another name with the same VLAN. It takes another name with another VLAN. That `sync` refuses is in its tests (`no adoption`), which pass.
- **The command-tree test,** with the two usage lines and no completion: red for all four arguments. This ran on `c658415d`.

Not tried: anything against Robot. What `sync` does with an empty map was read in the code.
