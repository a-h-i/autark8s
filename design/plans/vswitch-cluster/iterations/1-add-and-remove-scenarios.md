Status: draft

# `vswitch cluster add` and `remove`: scenarios

For [#1764](https://github.com/a-h-i/autark8s/issues/1764):

```text
autark8s vswitch cluster add <vswitch> <cluster>...
autark8s vswitch cluster remove <vswitch> <cluster>...
```

Both edit `topology/vswitches/<vswitch>.yaml` and nothing else. They reach no server and no provider. [Seven questions](#open-questions) are open, and a scenario that waits for one says so. Read scenarios 5 and 6 with most care: the next sync acts on what they leave.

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

## Scenarios

**1. `add` puts clusters on the vSwitch**

- **Given** the project above
- **When** I run `autark8s vswitch cluster add ingress staging`
- **Then** `ingress.yaml` lists `staging` with `addresses: []`
- **And** its other clusters, its comments and the order of its subnets are as they were
- **And** the same works on a vSwitch whose file says `clusters: {}`, and with several clusters at once
- **Test:** unit, on the edit as a pure function: the file's bytes and the clusters in, the new bytes out. It compares the whole text, and the result passes the vSwitch schema. One case for the file above, one for `clusters: {}` with two clusters.

**2. `add` leaves a cluster that is on the vSwitch already**

- **Given** `production` on `ingress` with `192.0.2.3/32`
- **When** I run `autark8s vswitch cluster add ingress production staging`
- **Then** `staging` is added, and `production` keeps its address
- **Test:** unit, the same function, the whole text. Red when the entry is written again with `addresses: []`.
- **Waits for:** [question 5](#5-what-is-printed-when-nothing-changes), for what is printed.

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

**4. `remove` drops the cluster's entry**

- **Given** the project above
- **When** I run `autark8s vswitch cluster remove ingress production`
- **Then** `ingress.yaml` no longer lists `production`
- **And** both subnets stay, in their order, and so do `ci` and the comments outside the entry
- **Test:** unit, on the edit as a pure function: the whole text, and it passes the schema.
- **Waits for:** [question 3](#3-remove-names-a-cluster-that-is-not-on-the-vswitch), for a cluster that is not on it.

**5. Removing the last cluster leaves an explicit empty map**

- **Given** `storage`, with `observability` alone on it
- **When** I run `autark8s vswitch cluster remove storage observability`
- **Then** the file says `clusters: {}`, not `clusters:` with nothing after it, which the schema and `hetzner vswitch sync` refuse
- **Test:** unit, the same function: the whole text, and it passes the schema.
- **Waits for:** [question 2](#2-remove-takes-the-last-cluster-off), for whether it is allowed and what is said.

**6. `remove` repairs a cluster that is on two vSwitches**

- **Given** `production` listed in `storage.yaml` too, by hand. `cluster sync production` refuses that
- **When** I run `autark8s vswitch cluster remove storage production`
- **Then** it is taken off `storage` and stays on `ingress`
- **And** another vSwitch file that can't be read does not stop the command: it uses only the file it edits
- **Test:** unit, in `project`, on a project with both faults: the text of the edited file. It is red once a copy that checks the other vSwitches, as `add` does, has failed it.

**7. Each command says what comes next**

- **Given** a change was written
- **When** the command ends
- **Then** it prints the changed-file line, and after it one next-step line:
  - with a `provider_id` in the file: `autark8s hetzner vswitch sync <vswitch>`
  - without one: that the hosts are connected at the provider
- **Test:** unit, on the line as a pure function of the vSwitch's name and whether it has a `provider_id`.
- **Waits for:** [question 1](#1-the-next-step-for-a-vswitch-without-a-provider_id), for the words.

**8. `remove` names the public addresses that were assigned**

- **Given** `production` on `ingress` with `192.0.2.3/32`, and `ci` with none
- **When** I remove both
- **Then** one line names `production` and `192.0.2.3/32`, and no line speaks of addresses for `ci`
- **Test:** unit, on the lines as a pure function of the entries that were dropped: a cluster with two blocks, both named in the file's order, and one with none.
- **Waits for:** [question 4](#4-the-words-of-the-address-line), for the words.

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

## Open questions

Each is seen by an adopter and is not settled by the issue. The recommendation comes first.

### 1. The next step for a vSwitch without a `provider_id`

The settled line says that the hosts are connected at the provider. That is wrong for one case, a new vSwitch at Hetzner. The [Hetzner guide](../../../../docs/procedures/hetzner-vswitch.md) has the adopter declare it and attach the clusters, and the first `sync --apply` makes it and saves the `provider_id`. An adopter who follows the line makes it in Robot by hand instead. Then `sync` refuses, because the name exists there (`cli/internal/hetzner/vswitch_sync.go:253`). `remove` also needs other words than `add`.

- **A, recommended:** one line that covers both cases.

  ```text
  add:    next: connect the hosts of staging at your provider, or at Hetzner run `autark8s hetzner vswitch sync storage`
  remove: next: disconnect at your provider the hosts no cluster on storage uses, or at Hetzner run `autark8s hetzner vswitch sync storage`
  ```

  Cost: a longer line, and someone at another provider reads a Hetzner command.

- **B:** the settled line alone. Cost: the wrong path above, on the way the guide describes.
- **C:** work out from the hosts' files whether they are at Hetzner. Cost: the command reads every host of the clusters, for one line.

With a `provider_id`, the line is ``next: `autark8s hetzner vswitch sync ingress` `` in each option.

### 2. `remove` takes the last cluster off

The file then says `clusters: {}`. The next `hetzner vswitch sync <vswitch> --apply` disconnects every server from the vSwitch, those outside the project included. The preview warns, but `--apply` does not ask, and may be run first.

- **A, recommended:** allow it, and print one more line when the file has a `provider_id`: `ingress has no cluster left: the next sync with --apply disconnects every server on it`. Cost: a line beside the next step, and a second place that says what `sync` does.
- **B:** allow it and say nothing more. Cost: only the sync's preview and the guide tell.
- **C:** refuse without a flag. Cost: a flag to learn, and it stands in the way of `hetzner vswitch delete`, which needs the empty map.

### 3. `remove` names a cluster that is not on the vSwitch

- **A, recommended:** refuse, and write nothing: `cluster staging is not on vSwitch ingress`. A cluster named twice is refused as in `add`. A mistyped name is then never taken for done. Cost: a script that runs `remove` again fails the second time.
- **B:** name it and leave it, take the others off, and succeed, as `cluster signal remove` does. Cost: `remove ingress prodution` succeeds while `production` stays on. A signal is one of four known words, so a mistyped signal is refused there.

### 4. The words of the address line

After `remove`, the cluster's `lb-pools.yaml` still holds the addresses, and `autark8s check` fails in `cluster-files` until it is written again. This was run.

- **A, recommended:** one line for each such cluster, with the command that brings its files in line:

  ```text
  production had the public addresses 192.0.2.3/32: run `autark8s cluster sync production --files-only` to take them out of its files
  ```

  Cost: a second command on the screen beside the next step. For a cluster with no topology file (question 7) the line ends after the addresses.

- **B:** the addresses alone: `production had the public addresses 192.0.2.3/32`. Cost: the adopter learns the rest from a failing check.

### 5. What is printed when nothing changes

`add` with only clusters that are on the vSwitch already.

- **A, recommended:** `production is on ingress already`, then `nothing changed`, with success and no next step. The first line is also printed when another cluster was added beside it. These are the words `cluster signal add` uses. Cost: an adopter who has not synced yet is not told to.
- **B:** the same with the next step. Cost: it asks for a sync when nothing changed.
- **C:** print nothing. Cost: it looks like it did something.

### 6. What happens to the layout of the file

The comments and the order stay in each option. The way the YAML is written may not.

- **A, recommended:** write the file as `hetzner vswitch sync` saves it. The first edit then also takes out blank lines and turns `{ addresses: [] }` into `{addresses: []}` on lines nobody touched. Cost: a noisier diff, once for each file.
- **B:** change only the lines of the clusters named, as `cluster signal` does. Cost: a text edit for each way the map can be laid out, and a refusal for the rest. The one for signals is 247 lines.

In both, a comment beside or directly above a removed entry goes with it. Written the simple way, A also loses a comment below the last entry when that entry goes (tried). It is not about the cluster, so the build has to keep it.

### 7. `remove` names a cluster the project no longer has

An entry can outlive its cluster's topology file. `hetzner vswitch sync` then refuses, and `autark8s check --only topology-schema` passes (run). The issue says that a cluster the project does not have is refused, and does not say whether that holds for `remove`.

- **A, recommended:** `remove` takes any cluster the file lists. Cost: none seen, because question 3 already catches a mistyped name.
- **B:** refuse it, as `add` does. Cost: the entry that stops the sync can only go by hand.

## What the build depends on

It waits for no other pull request.

### Names and identity: iteration 1 of the rules plan

[Iteration 1](../../cli-project-rules/design.md#the-iterations) gives names one rule in the lookups of `topology`. Its scenarios are in [#1813](https://github.com/a-h-i/autark8s/pull/1813). The edit is in `project`, and these commands get every name through the lookups and add no rule of their own. What a lookup refuses, and its words, are iteration 1's scenarios and not repeated here.

| Name                    | If iteration 1 is merged | If it is not                                                                                                                                                        |
| ----------------------- | ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The vSwitch             | The lookup refuses       | The read that `hetzner vswitch` uses refuses a bad name, and a file with another name, already                                                                      |
| The clusters of `add`   | The lookup refuses       | The name check and the lookup that `vswitch add --cluster` uses. A cluster file that says another name is taken, as `vswitch add` takes it, until iteration 1 is in |
| The other vSwitch files | The folder read refuses  | One that says another name is read, and the refusal in scenario 3 gives the name it says                                                                            |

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

- **The edit on the YAML nodes,** through the read and the encoder the sync uses: comments and the order of subnets stay, and the last removal gives `clusters: {}`. The layout changes and the lost comment of question 6 were seen here.
- **The refusals of scenario 3,** from `vswitch add --cluster`: a missing cluster and a cluster named twice were run. The words for a cluster on another vSwitch are from its test.
- **On a copy of `examples/reference`:** `topology-schema` passes after an entry is dropped, with `clusters: {}`, and with a cluster that does not exist. `cluster-files` fails after a cluster with an address is dropped, and passes after `cluster sync production --files-only`.
- **The command-tree test,** with the two usage lines and no completion: red for all four arguments. This ran on `c658415d`.

Not tried: anything against Robot. What `sync` does with an empty map or a name Robot already has was read in the code.
