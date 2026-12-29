Status: draft

# One name and identity rule: scenarios

Iteration 1 of [the plan](../design.md#the-iterations), for [#1779](https://github.com/a-h-i/autark8s/issues/1779): the names of clusters, hosts and vSwitches. What was decided is in [the decisions](../decisions.md#names). ★ marks the critical scenarios, to be read one by one: they guard `host remove`, which takes disks and state for lost.

- **A bad name** breaks the grammar: `Ci`, `1ci`, `ci_1`.
- **Another name** is a file whose `name` is not its file name: `ci.yaml` with `name: other`.
- **A wrong name** is either of the two.

Three cases are [open](#open), because the plan's pages do not settle them.

## What it prints

The wording is a proposal. What each message must hold is decided.

```text
"Ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter
topology/clusters/ci.yaml: name is other, but the file is ci.yaml: correct the one that is wrong
```

The first keeps the words that today's two messages have, so the tests that look for either still find them. Hosts and vSwitches get the same with their own word.

## Scenarios

**1. Every command refuses the same names, with one message**

- **Given** a project with `topology/clusters/Ci.yaml`
- **When** I name `Ci` to any command that takes a cluster, or a bad name to one that takes a host or a vSwitch
- **Then** it is refused with the message that says what a name may be, whether or not the file exists
- **And** nothing was read from the file, written, made or asked of a server
- **Reaches:** table [A](#a-names-a-person-gives), column "Grammar"
- **Test:** unit, in `topology`: the lookup of each kind with a bad name whose file exists. Red today: `ReadCluster` takes `Ci`.

**2. A file that says another name is refused**

- **Given** `topology/clusters/ci.yaml` with `name: other`
- **When** a command takes a fact from that file, `host pull` and `host remove` on such a host included
- **Then** it is refused, and the message gives the file, both names, and that the wrong one is to be corrected
- **Reaches:** tables [A](#a-names-a-person-gives), column "Identity", and [C](#c-bytes-a-command-parses-itself)
- **Test:** unit, in `topology`: the identity check as a pure function of a file's name and its bytes, and one case through the lookup of each kind. Red today: `ReadCluster` and `ReadHost` take the file.

**3. A wrong name is told before anything else in the file**

- **Given** `topology/hosts/atlas.yaml` with `name: other` and a misspelt `region`
- **When** I run `autark8s host pull atlas`
- **Then** the refusal is the one about the two names, and says nothing about `region`
- **And** a bad name is told before another name
- **Test:** unit, in `topology`: the same function that `host pull` and the Hetzner reads use, with both faults. Red today: `ParseHostIdentity` answers with the region, and `host pull` asks the server.

**4. A question about every file refuses a wrong name in any of them**

- **Given** a project with the cluster `ci` and one more cluster file with a wrong name, or one vSwitch file with a wrong name that does not list `ci`
- **When** a command needs a fact from every file of that folder: `cluster add` for the IDs, `cluster sync ci` for the vSwitches
- **Then** it is refused with the message about that file, and nothing was written and no secret made
- **Reaches:** table [B](#b-folders-a-command-reads), rows "Refused"
- **Test:** unit, in `topology`: the cluster IDs and the vSwitches of a folder that holds one wrong name, each kind of wrong name once. One unit test each in `project` for `cluster component add <cluster> app:lgtm` and in `observability` for `observability set`, which lists this refusal beside its other reasons. Red today, all of them.

**5. Listing a folder goes on past a wrong name**

- **Given** a project with a host file with a wrong name that has no part in what I do
- **When** I run a command that takes only file names from the folder, or remove another host
- **Then** the command does its work as today
- **Reaches:** table [B](#b-folders-a-command-reads), rows "Goes on"
- **Test:** unit, in `topology`: `Hosts` and `Clusters` still give every file's name. It is green today and guards against putting the check in the listing, so it is trusted once a copy with the check there has failed it.

**6. `cluster signal list` shows a wrong name as a row**

- **Given** the clusters `ci`, in order, and `Ci.yaml` or `prod.yaml` with `name: other`
- **When** I run `autark8s cluster signal list`
- **Then** the wrong one has a row that says `broken`, the refusal follows the rows, `ci` is shown as today, and the command succeeds, as `hetzner host list` does
- **And** `autark8s cluster signal list Ci`, which names it, is refused as in scenario 1
- **Test:** unit, of the function that makes the rows. Red today: `Ci` has a normal row, and so has `prod`.

**7. Tab skips a file with another name**

- **Given** the clusters `ci` and `prod` with VMs on `atlas`, and `prod.yaml` with `name: other`
- **When** I press Tab after `autark8s host remove atlas --move`
- **Then** I am offered the VMs of `ci`, and none of `prod`
- **And** Tab still offers `prod` as a cluster, and prints no error
- **Test:** unit, in the completion package. Red once scenario 2 is built, when one refused file empties the whole list.

**8. A misspelt `region` does not stop a repair**

- **Given** `topology/hosts/atlas.yaml` with its own name and `regoin` in place of `region`
- **When** I run `autark8s host pull atlas`, or `autark8s host remove atlas`
- **Then** each does its work as today
- **Test:** unit. One case in the existing test of `PullHardware`, and one in the test of scenario 9's function. Both are green today, and guard against reading the host with `ParseHostIdentity`, which wants a region. Each is trusted once a copy that does so has failed it.

**9. ★ `host remove` checks every name it knows before it reads any state**

- **Given** the hosts `atlas` and `borealis` and the clusters `ci` and `obs`, with one name wrong
- **When** I run `autark8s host remove atlas --move ci/cp-1=borealis --destroy obs/worker-1`
- **Then** it is refused for that name, before `tofu` runs for any cluster, and nothing changed
- **And** the message is only the refusal, without the advice to move a cluster's file out of the folder: that is for a state that can't be read
- **And** with two wrong names, the one named is the first in this order:

  | Step | What is checked        | In this order                                                                 |
  | ---- | ---------------------- | ----------------------------------------------------------------------------- |
  | 1    | The grammar            | the host, the clusters in the folder, the clusters and hosts of the two flags |
  | 2    | The name the file says | the host, every cluster, each destination                                     |

- **Test:** unit, on a pure function: the names and what each file says in, the first refusal or none out. A row for each case:

  | Wrong                                                                    | Refused for     |
  | ------------------------------------------------------------------------ | --------------- |
  | the host: a bad name; another name; another name and no VM on it         | the host        |
  | a cluster in the folder that has nothing on the host: each kind          | that cluster    |
  | the cluster of `--move`, and of `--destroy`: a bad name                  | that cluster    |
  | a destination: each kind                                                 | the destination |
  | the host says another name, and the destination has a bad name           | the destination |
  | the host and a cluster say another name                                  | the host        |
  | a cluster and a destination say another name                             | the cluster     |
  | a host file with a wrong name that is neither the host nor a destination | nobody          |

- **And one test through `Look`,** with `ci` in order, `obs` with another name, and no OpenTofu root in the project. Today the answer is that `ci` has no `state.sops.yaml`, so the refusal of `obs` shows that no state was asked for. It needs no stub.

**10. ★ A destination typed at the prompt is checked when it is typed**

- **Given** `autark8s host remove atlas` in a terminal, with a VM that no flag names, and `castor.yaml` with `name: other`
- **When** I answer `Castor`, or `castor`
- **Then** the answer is refused with the message of scenario 1 or 2, and the question comes again, before any plan is shown
- **Test:** unit, of the check the prompt calls, once for each answer. The question coming again is `interact`'s and has its tests.

**11. ★ Room is worked out from the checked destinations**

- **Given** `castor`, without room for a VM, and `spare.yaml` with `name: castor` and more memory
- **When** I run `autark8s host remove atlas` and move the VM to `castor`
- **Then** it is refused for lack of room, and `spare.yaml` is not mentioned: it has no part in the move
- **Test:** one row in the existing table `TestHostRemoveRefusesAndChangesNothing`, beside its other cases of room. Red today: the second file replaces the first one's memory. Every cluster still counts for what its VMs take, which the row "no memory beside a VM that was moved by hand" holds already.

**12. The rule and the schemas can't drift apart**

- **Given** a list of names, each with whether it is allowed
- **When** each goes through the rule in Go and through the `name` of the host, the cluster and the vSwitch schema
- **Then** all four give the listed answer, each checked against the list and not against each other
- **Test:** unit, in `topology`. Allowed: `ci`, `a`, `a1-b`, `a-`, and 70 letters, since [the grammar stays as it is](../design.md#calls-made-without-the-maintainer). Refused: the empty name, `Ci`, `1ci`, `-ci`, `ci_1`, `ci.1`, `a/b`, `é`, a space inside or in front, and a line break at the end. It is trusted once a loosened copy of one schema has failed it.

## The entry points

The builder ticks off each row in the pull request. The lookup carries most of them, and the unit tests of the lookup prove those rows: no test per command. Lines are at `0303b2ae`, where all of [the findings'](../findings.md#where-a-name-comes-in) still hold. Paths are below `cli/internal/`, and `cmd/` is `cli/autark8s/cmd/`.

### A. Names a person gives

| #   | Place                                                                                                                       | Reached by                                                                                                                                                    | Grammar | Identity                                   |
| --- | --------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- | ------------------------------------------ |
| A1  | `topology/topology.go:161` `ReadCluster`                                                                                    | every `cluster` command that takes a cluster, except `cluster add`; `vswitch add --cluster`                                                                   | yes     | yes                                        |
| A2  | `topology/topology.go:318` `ReadHost`, and `ReadHostAddress`                                                                | `host unlock`, `cluster add --host`; a cluster's hosts where `cluster sync` reads one, for a data disk or DNS                                                 | yes     | yes                                        |
| A3  | `project/switch_refresh.go:70` `ReadSwitch`                                                                                 | `hetzner vswitch status`, `sync`, `delete`                                                                                                                    | yes     | yes, with the message of scenario 2        |
| A4  | `hetzner/vswitch.go:182`, `:224`                                                                                            | `hetzner vswitch status`, `vswitch add --hetzner`                                                                                                             | yes     | through A3                                 |
| A5  | `cmd/host/play.go:129`                                                                                                      | `host install`, `configure`, `update`, `reboot`, `wipe`; `host unlock`, `host prove mirror`                                                                   | yes     | the inventory's, B3                        |
| A6  | `project/passphrase.go:65`, `:114`                                                                                          | `host passphrase`, `host unlock`, `host install`, `host add`                                                                                                  | yes     | no: it takes nothing from the host's file  |
| A7  | `project/hostpull.go:34`                                                                                                    | `host pull`                                                                                                                                                   | yes     | yes, and no more of the shape (scenario 8) |
| A8  | `hostremoval/look.go:32`, `:35`                                                                                             | `host remove <host>`                                                                                                                                          | yes     | yes, also with no VM                       |
| A9  | `hostremoval/decide.go:157`                                                                                                 | `host remove --move`, the destination of the flag                                                                                                             | yes     | yes                                        |
| A10 | `cmd/host/remove.go:141`                                                                                                    | `host remove`, the destination typed at the prompt                                                                                                            | yes     | yes                                        |
| A11 | `hostremoval/decide.go:149`                                                                                                 | `host remove --move` and `--destroy`, the cluster                                                                                                             | yes     | with the folder's, B6                      |
| A12 | `hetzner/host.go:151`                                                                                                       | `hetzner host status`                                                                                                                                         | yes     | yes, with the message of scenario 2        |
| A13 | `hetzner/rescue.go:103`                                                                                                     | `hetzner host rescue` and `reset`, for a target that is not an address. Not in the findings: today `Epyc` is an `unknown project host`, after Robot was asked | yes     | B4                                         |
| A14 | `cmd/host/prove.go:46`                                                                                                      | `host prove mirror`, before its shell runs                                                                                                                    | yes     | yes                                        |
| A15 | `project/cluster.go:55`, `:75`, `clusteradd.go:118`, `host.go:56`, `vswitch.go:40`, `:48`, `tofu.go:49`, `kubernetes.go:47` | `cluster add`, `host add`, `vswitch add`                                                                                                                      | yes     | no file yet                                |
| A16 | `project/secret.go:90`                                                                                                      | `secret new kubernetes/<cluster>/...`. A folder with no cluster file keeps today's message                                                                    | yes     | yes                                        |

### B. Folders a command reads

| #   | Place                                                                              | What it needs                                                                                                  | With a wrong name in the folder                                                                               |
| --- | ---------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| B1  | `topology/topology.go:254` `ClusterIDs`                                            | every cluster's ID, for `cluster add`                                                                          | Refused                                                                                                       |
| B2  | `topology/topology.go:386` `VSwitches`                                             | IDs, VLANs and clusters, for `cluster sync`, `cluster add`, `vswitch add`, `hetzner vswitch sync` and `delete` | Refused                                                                                                       |
| B3  | `ansible/inventory.go:77`                                                          | everything, for the host plays                                                                                 | Refused, as today, with the new messages                                                                      |
| B4  | `hetzner/identity.go:64`, before a write                                           | every host's identity                                                                                          | Refused, as today, with the new messages                                                                      |
| B5  | `project/component.go:65`, only for a component that writes the names (`app:lgtm`) | every cluster's name                                                                                           | Refused, before the first write                                                                               |
| B6  | `hostremoval/look.go:38`, `hostremoval/room.go:52`                                 | the clusters that use the host, and the room                                                                   | Refused, before any state is read                                                                             |
| B7  | `cmd/observability/observability.go:162`                                           | every cluster on Flux, to write its files                                                                      | Refused, with the other reasons. `dns.Read` (`:172`) refuses first today and returns alone: it joins the list |
| B8  | `hostremoval/room.go:48`                                                           | the destinations' capacity                                                                                     | Only the destinations' files go in (scenario 11)                                                              |
| B9  | `hostremoval/look.go:27`                                                           | the names of the hosts                                                                                         | Goes on                                                                                                       |
| B10 | `cmd/observability/observability.go:233`                                           | the names of the hosts, for a printed step                                                                     | Goes on                                                                                                       |
| B11 | `tofu/tofu.go:54`                                                                  | whether a root is a cluster's                                                                                  | Goes on: `autark8s tofu clusters/Ci -- ...` still opens                                                       |
| B12 | `update/host_setting.go:24`, `update/cluster_resolvers.go:29`                      | old layouts                                                                                                    | Goes on, as today                                                                                             |
| B13 | `cmd/cluster/signal.go:226`                                                        | a row per cluster                                                                                              | A `broken` row (scenario 6)                                                                                   |
| B14 | `hetzner/identity.go:64`, `hetzner host list`                                      | a row per host                                                                                                 | A `broken` row, as today, with the new messages                                                               |
| B15 | `cmd/completion/completion.go:172`                                                 | the VMs on a host                                                                                              | That file is skipped (scenario 7)                                                                             |
| B16 | `cmd/completion/completion.go:120`, not in the findings                            | the pools or VMs of the typed cluster                                                                          | Nothing is offered for that cluster                                                                           |

### C. Bytes a command parses itself

| #   | Place                                                        | What is checked                                                                                     |
| --- | ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------- |
| C1  | `cmd/cluster/signal.go:117`, `:151`, `entail/entail.go:166`  | the identity of the bytes                                                                           |
| C2  | `hostremoval/look.go:67`                                     | the identity of the bytes, before `tofu` runs                                                       |
| C3  | `hetzner/vswitch_sync.go:66`, `:74`                          | the rule from `topology`, for the cluster's name and its hosts'                                     |
| C4  | `project/switch_refresh.go:129`, `:142`, not in the findings | the rule from `topology`, for the clusters a vSwitch lists; the check of the other files goes to B2 |

**Nothing to do in this iteration:** `project/clusteradd.go:204` and `hostremoval/edit.go:52` read back what the command made. `entail/alloy.go:116` and `cmd/observability/observability.go:257` take the ingest's cluster, which is iteration 3.

## Existing tests that change

A throwaway build of the lookup, the folder reads, the order in `validate` and the lookup in `host prove mirror` was run against the Go tests. None gets weaker: a fixture gets the name it lacked, or an expected text gets more exact.

| Test                                                                                                                                                                                                                     | Change                                                                                                                                                                                                                |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 53 tests of `cluster sync` (`cli/autark8s/cmd/`) and `entail` that share the host files `h1` to `h6`                                                                                                                     | The shared host files get their `name`. No assertion changes. #1808 deletes those in `cluster_sync_gap_test.go`                                                                                                       |
| `TestReadHostGivesSortedVolumeGroups`, `TestReadHostGivesTheAddressAndTheCPUPools`, `TestThePoolsAndVMsOfTheTypedCluster`, `TestAnInterruptedCommandSaysSo`, `TestAProofThatFailsGivesItsExitCodeAndAutark8sAddsNothing` | Their files get their `name`. No assertion changes                                                                                                                                                                    |
| `TestLookRefusesAHostWithoutAFileAndANameThatIsAPath`, `TestPullHardwareRefusesANameNoHostCanHave`, and `../hosts/mirror-a` in `mise-tasks/tests/manage-hosts/prove-mirror`                                              | They compare the whole message, which now also says what a name may be                                                                                                                                                |
| `TestAddVSwitchRefusesWhatWouldNotWork`, `TestAClustersTopologyFileRefusesWhatWouldNotWork`                                                                                                                              | The case "a name with a capital" expects the one message in place of `name "X": ...`                                                                                                                                  |
| `TestParseHostIdentityRefusesAnInvalidIdentity`                                                                                                                                                                          | "name" and "another's name" expect the message with both names. `failed pattern validation` told nobody what was wrong                                                                                                |
| `TestIdentitiesNamesABrokenFileOnPrintableLines`, `TestRescueNamesTheBrokenHostFile`                                                                                                                                     | Their file name holds an escape character, so it is now refused for its name. They still show that no escape character is printed. `hetzner_reads_acceptance_test.go:210` keeps the case of a host without an address |

- **These stay as they are and must pass:** `TestReadClusterRefusesAPathToAnotherFile`, `TestReadHostRefusesANameThatIsNotOnePathElement`, `TestStatusRefusesANameThatIsNotOnePathElement` and `TestInstallWithABadNameReplacesNoPassphrase`. So must the rows of `TestHostRemoveRefusesAndChangesNothing` for a host or a cluster the project lacks: a missing file keeps its message there.
- **More fixtures without a `name` may turn up** where the throwaway build did not reach: `host remove`, `secret new`, `observability set` and Tab after #1780. A fixture gets its name; an assertion that would have to be loosened stops the line.

## For the builder

- **A `name` read from a file is printed so that it can't act on a terminal.** Most commands print it for the first time here. One case in the test of scenario 2 has an escape character in the `name`.
- **A file that is no YAML, or that the system refuses to read, answers as today.** Its name can't be known, and iteration 4 has the rest.
- **`cluster sync` reads the vSwitches** in `entail`, before `tofu init`, so scenario 4 needs nothing in `sync.go`.
- **Nothing else of the shape is refused yet.** `wroker` still reads as a worker until iteration 4.

**Work beside this one**

- **[#1808](https://github.com/a-h-i/autark8s/pull/1808)** removes `cmd/cluster/gap.go`, a caller of `ReadCluster` in the findings, and changes `sync.go`. It is expected first. Whichever comes second merges `main`.
- **[#1780](https://github.com/a-h-i/autark8s/pull/1780)** has Tab read more names: the vSwitches, and the signals of a cluster. A refused file is skipped there and never empties a list or prints an error. The one exception is its own: `hetzner vswitch delete` offers nothing while any vSwitch file is broken, because the command would refuse. Whoever comes second gives its fixtures `ci`, `logs` and `broken` in `names_test.go` their `name`.
- **[#1764](https://github.com/a-h-i/autark8s/issues/1764)**, `vswitch cluster add` and `remove`, takes both of its names through this rule.

## The release note

One file in `docs/releases/unreleased/`, read by the reviewer against [the design](../design.md#a-cluster-that-runs-under-a-refused-name). It has an `Action`. It says:

- **What is refused:** a cluster, host or vSwitch file with a bad name, or with another name, by every command that uses it. `autark8s check` refused both already.
- **What to do before updating:** `autark8s check --only topology-schema` lists the files Git does not ignore. Look at all of them, because a file nobody named can stop a command: one cluster file with a wrong name stops every `cluster add`, and one vSwitch file stops `cluster sync` for every cluster, `--check` and `--files-only` included.
- **How to repair:** for another name, correct the one that is wrong. For a bad name on something never built, rename by hand. `update` renames nothing.
- **What holds the name:** the file and its `name`, the files that list it, `autark8s.yaml`, the cluster's folders and secrets, the VMs and the OpenTofu state.
- **For a cluster that runs under a bad name:** it keeps running, it can't be renamed in place, and the new release's commands refuse it. Stay on the release you have, move to a cluster with an allowed name, then update.
- **Not in it:** steps to rename something that runs, since nobody has tried them, and `host remove`, which is for a host that is gone or retired.

**Recommended beside that:** name `host remove` too, which one cluster file with a wrong name stops. Someone meets it on the day a host died.

## How it is shown

- **By the unit tests above,** each seen red first, or red on a broken copy where it says so.
- **By one run of the built CLI, before and after,** on a throwaway copy of `examples/reference` as evidence in the pull request and not as a test. Tried while writing this, on `main` and with a throwaway build:

  | Command, with `Ci.yaml` or with `name: other` in `ci.yaml` | On `main`                                            | After                                         |
  | ---------------------------------------------------------- | ---------------------------------------------------- | --------------------------------------------- |
  | `cluster patch add Ci foo`                                 | writes `talos/Ci/patches/all/foo.yaml`               | refused                                       |
  | `cluster patch add ci foo`                                 | writes the patch                                     | refused, with both names                      |
  | `cluster signal list`                                      | a normal row for `Ci`                                | a `broken` row, then the refusal (not tried)  |
  | `cluster sync ci --check` and `--files-only`               | refused for an `api_hostname` of the cluster `other` | refused, with both names                      |
  | `host remove xeon-w2145`                                   | stops at `ci`, which has no `state.sops.yaml`        | refused for the name, before that (not tried) |

- **Proven live: no.** Every line that is new is decided by our own code from files, and the tests run that code.

**No acceptance test comes with these scenarios.** Each outcome is a refusal that the builder's unit test states as plainly as a second one would, and the names of the functions are [the builder's](../design.md#left-to-the-builder), so a test at that level can't be written before them. The reviewer reads each test against its scenario.

## What is not covered

- **The other kinds of name:** admins, patches, pools, VMs and OpenTofu roots keep their rules. The pull request says so on #1779, and closes it for the three kinds only.
- **The names inside `autark8s.yaml`:** iteration 3.
- **`host add` with `all`, `hosts` or `localhost`:** iteration 2.
- **`host pull` against a server.** Its test has a stub ssh today, and nothing it does there changes.
- **What the shell checks and the OpenTofu module think of a name.** They keep their own rules.

## Open

The pages do not settle these, and an adopter sees each. Nothing above decides them.

1. **Does Tab offer `Ci`?** [The table](../design.md#names) says that Tab leaves out a bad name, which its filter did when the table was written. #1780 widens the filter on purpose, and its page rejects "only the names the schemas allow": after it, Tab offers `Ci`, and with this iteration every command refuses it. **Recommended:** leave it out, by the rule, in the lists of clusters and hosts only. It opens no file, and the filter against shell code stays one. It changes a sentence of #1780's page.
2. **What does `check` print for a file with a wrong name and another fault?** Today only the other fault. With the name checked first and nothing more, only the name. `check` is to [list every failure](../decisions.md#a-command-is-refused-for-what-it-uses-and-warned-about-the-rest), but the table says only that it "fails, as today". **Recommended:** `check` prints both, the name first, and every other command the name alone.
3. **What does a file with no `name` say?** It is refused, since a read never skips the name, but the message can't give both names. Most commands take such a file today, and `check` says `missing property 'name'`. **Recommended:** `topology/clusters/ci.yaml: it has no name, and the file is ci.yaml: add name: ci`.
