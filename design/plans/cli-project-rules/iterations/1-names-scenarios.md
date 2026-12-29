Status: approved 2026-12-29 (the lead, under the maintainer's delegation for this plan, after an independent review with no finding left to fix)

# One name and identity rule: scenarios

Iteration 1 of [the plan](../design.md#the-iterations), for [#1779](https://github.com/a-h-i/autark8s/issues/1779): the names of clusters, hosts and vSwitches. What was decided is in [the decisions](../decisions.md#names). ★ marks the critical scenarios, to be read one by one: they guard `host remove`, which takes disks and state for lost.

- **A bad name** breaks the grammar: `Ci`, `1ci`, `ci_1`.
- **Another name** is a file whose `name` is not its file name: `ci.yaml` with `name: other`.
- **A wrong name** is either of the two.

What the plan's pages left open is settled in calls 13 to 15 of [the design](../design.md#calls-made-without-the-maintainer).

## What it prints

The lead agreed the wording on 2026-12-29.

```text
"Ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter
topology/clusters/ci.yaml: name is other, but the file is ci.yaml: correct the one that is wrong
topology/clusters/ci.yaml: it has no name, and the file is ci.yaml: add name: ci
```

Hosts and vSwitches get the same with their own word. The first keeps `is not a cluster's name` and `is not a host's name`, so a test that looks for those words still finds them. One that looks for all of today's `name "X": lower-case ...` does not, and is in [the list below](#existing-tests-that-change).

## Scenarios

**1. Every command refuses the same names, with one message**

- **Given** a project with `topology/clusters/Ci.yaml`
- **When** I name `Ci` to any command that takes a cluster, or a bad name to one that takes a host or a vSwitch
- **Then** it is refused with the message that says what a name may be, whether or not the file exists
- **And** nothing was read from the file, written, made or asked of a server, also when the bad name is the second one the command was given
- **Reaches:** table [A](#a-names-a-person-gives), column "Grammar"
- **Test:** unit, in `topology`: the lookup of each kind with a bad name, once with no file and once with a file that is no YAML. The whole message is compared, so a read before the check shows. Red today: `ReadCluster` takes `Ci` and answers with the YAML.
- **And one case for each command that can reach something remote first.** A lookup can't show that order. Each runs on the fixture its command's tests have, where the remote part would fail, and expects the message about the name. Red today, each with the answer in the last column, seen on `fa3e974f`:

  | Command                                                                                            | The remote part, made to fail                                           | Today                                 |
  | -------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- | ------------------------------------- |
  | `vswitch add blue --hetzner --cluster Ci`                                                          | Robot: its credentials file is gone, and the fixture counted no request | `missing Robot credentials in ...`    |
  | `hetzner host rescue Epyc`; `reset` finds its target the same way                                  | The same                                                                | the same                              |
  | `cluster add ci --host host-1 --host Epyc` with the modules of `release.ModuleArtifact` by `?tag=` | The verifier refuses the modules                                        | `the modules of ... are not verified` |
  | `host add Epyc --read-hardware`                                                                    | The `ssh` that the test has already, which leaves a mark when it runs   | the hardware is read over SSH         |

**2. A file that says another name is refused**

- **Given** `topology/clusters/ci.yaml` with `name: other`
- **When** a command takes a fact from that file, `host pull` and `host remove` on such a host included
- **Then** it is refused, and the message gives the file, both names, and that the wrong one is to be corrected
- **And** a file with no `name` is refused too, with the message that says what to add
- **Reaches:** tables [A](#a-names-a-person-gives), column "Identity", and [C](#c-bytes-a-command-parses-itself)
- **Test:** unit, in `topology`: the identity check as a pure function of a file's name and its bytes, with another name and with none, and one case through the lookup of each kind. Each compares the whole message. Red today: `ReadCluster` and `ReadHost` take the file, and `ReadSwitch` refuses another name with other words.

**3. A wrong name is told before anything else in the file**

- **Given** `topology/hosts/atlas.yaml` with two faults: `name: Atlas`, and `regoin` in place of `region`
- **When** I run `autark8s host pull atlas`, or a host play such as `autark8s host configure borealis`
- **Then** the refusal is the one about the two names, and says nothing about `region`
- **And** `autark8s check` lists every failure of the file, the name first and only once:

  ```text
  topology/hosts/atlas.yaml: name is Atlas, but the file is atlas.yaml: correct the one that is wrong
  topology/hosts/atlas.yaml:
    - at '': additional properties 'regoin' not allowed
    - at '': missing property 'region'
  ```

- **And** with no `name` in the file, the first line is the one that says what to add, and the others stay. The schema gives the missing `name` and the missing `region` in one error, and only the `name` is left out
- **And** a bad name is told before another name: `Ci.yaml` with `name: other` is refused for `Ci`
- **Test:** unit, one file of each of the two kinds seen through each of its readers, comparing the whole text:
  - in `topology`, `ParseHostIdentity`, and the function `host pull` uses: the name alone. The order of a bad name and another name is a case of the pure function.
  - in `check`, `topology-schema`: the text above.
  - in `ansible`, the inventory: the name alone. It calls the same `Validate` as `check`, so a function that always gives every fault fails here, and one that gives only the first fails in `check`.
- Red today: `check` and the inventory both print the schema's lines, `at '/name': failed pattern validation` among them, and nothing about the file's name. `host pull` asks the server.

**4. A question about every file refuses a wrong name in any of them**

- **Given** a project with the cluster `ci` and one more cluster file with a wrong name, or one vSwitch file with a wrong name that does not list `ci`
- **When** a command needs a fact from every file of that folder: `cluster add` for the IDs, `cluster sync ci` for the vSwitches
- **Then** it is refused with the message about that file, before anything is written and before a secret is made. Writing and then undoing it is not enough
- **Reaches:** table [B](#b-folders-a-command-reads), rows "Refused"
- **Test:** unit, in `topology`: the cluster IDs and the vSwitches of a folder that holds one wrong name, each kind of wrong name once. Then one in each place whose order or whose list the folder read can't show:
  - **`cluster add` with a wrong vSwitch file that has no part in it,** in `project`: `AddCluster` with all its other input valid, the modules `release.ModuleArtifact + "?tag=v0.1.0"`, and the `noVerifier` its tests have, which refuses every artifact. The source has to name that artifact by a tag: another address, on ghcr.io too, or one without a tag is not verified (`release/modules.go:28`). It expects the whole message about the vSwitch file, and the project as it was. Today the answer is that the modules are not verified. In `AddCluster` that check comes before `clusterSecrets`, so a refusal that wins over it comes before the first secret. It needs no tool, so it gives the same answer on every machine. A look at the files alone would pass today.
  - **`cluster component add <cluster> app:lgtm`,** in `project`.
  - **`observability set`,** in `observability`, with a wrong name in one cluster on Flux and another reason to stop in a second one: both are listed, and nothing changed.
- Red today, all of them.

**5. Listing a folder goes on past a wrong name**

- **Given** a project with a host file with a wrong name that has no part in what I do
- **When** I run a command that takes only file names from the folder, or remove another host
- **Then** the command does its work as today
- **Reaches:** table [B](#b-folders-a-command-reads), rows "Goes on"
- **Test:** unit, in `topology`: `Hosts` and `Clusters` still give every file's name. It is green today and guards against putting the check in the listing, so it is trusted once a copy with the check there has failed it.

**6. `cluster signal list` shows a wrong name as a row**

- **Given** the clusters `ci`, in order, `Ci.yaml`, and `prod.yaml` with `name: other`
- **When** I run `autark8s cluster signal list`
- **Then** each wrong one has a row that says `broken`, in the order of the file names, `ci` is shown as today, the refusals follow the rows in the same order, and the command succeeds, as `hetzner host list` does
- **And** `autark8s cluster signal list Ci`, which names it, is refused as in scenario 1
- **Test:** the command, beside `TestSignalListShowsWhatEachClusterSendsAndWhyNot` and on its fixture: the whole output with all three files, and that it succeeds. Then `Ci` by name: the refusal alone, and that it fails. Red today: `Ci` has a normal row, and so has `prod`.

**7. Tab skips a file with another name**

- **Given** the clusters `ci` and `prod` with VMs on `atlas`, and `prod.yaml` with `name: other`
- **When** I press Tab after `autark8s host remove atlas --move`
- **Then** I am offered the VMs of `ci`, and none of `prod`
- **And** Tab still offers `prod` as a cluster, as it does `Ci`, and prints no error
- **Test:** unit, in the completion package. Red today, because the VMs of `prod` are offered too. Once scenario 2 is built it is red in another way until Tab skips the file: one refused file empties the whole list, and `ci` is lost.

**8. A misspelt `region` does not stop a repair**

- **Given** `topology/hosts/atlas.yaml` with its own name and `regoin` in place of `region`
- **When** I run `autark8s host pull atlas`, or `autark8s host remove atlas`
- **Then** each does its work as today
- **Test:** unit. One case in the existing test of `PullHardware`, and one through `Look`, for a host in a project with no cluster. Both are green today, and guard against reading the host with `ParseHostIdentity`, which wants a region. Each is trusted once a copy that does so has failed it.

**9. ★ `host remove` checks every name it knows before it reads any state**

- **Given** the hosts `atlas` and `borealis` and the clusters `ci` and `obs`, with one name wrong
- **When** I run `autark8s host remove atlas --move ci/cp-1=borealis --destroy obs/worker-1`
- **Then** it is refused for that name, before `tofu` runs for any cluster, and nothing changed
- **And** the message is only the refusal, without the advice to move a cluster's file out of the folder: that is for a state that can't be read
- **And** with two wrong names, the one named is the first in this order. No file is opened before step 1 is done:

  | Step | What is checked        | In this order                                                                         |
  | ---- | ---------------------- | ------------------------------------------------------------------------------------- |
  | 1    | The grammar            | the host, the clusters in the folder, the clusters of the two flags, the destinations |
  | 2    | The name the file says | the host, every cluster, each destination                                             |

- **Test of the order:** unit, on a pure function: the names and what each file says in, the first refusal or none out. A row for each case:

  | Wrong                                                                    | Refused for     |
  | ------------------------------------------------------------------------ | --------------- |
  | the host: a bad name; another name                                       | the host        |
  | a cluster in the folder that has nothing on the host: each kind          | that cluster    |
  | the cluster of `--move`, and of `--destroy`: a bad name                  | that cluster    |
  | a destination: each kind                                                 | the destination |
  | the host and a cluster in the folder: a bad name                         | the host        |
  | a cluster in the folder and a destination: a bad name                    | the cluster     |
  | the host says another name, and the destination has a bad name           | the destination |
  | the host and a cluster say another name                                  | the host        |
  | a cluster and a destination say another name                             | the cluster     |
  | a host file with a wrong name that is neither the host nor a destination | nobody          |

- **Test of what the command hands over:** the pure function can't show which names and files reach it. So these go through the real entries, on a few small files, with no OpenTofu root in the project. Each compares the whole message, so the advice about a state that can't be read fails it. None needs a tool or a stub:

  | Through                              | In the project                                          | Refused for                         | Today                                                   |
  | ------------------------------------ | ------------------------------------------------------- | ----------------------------------- | ------------------------------------------------------- |
  | `Look`                               | `atlas.yaml` says another name, and there is no cluster | the host                            | nobody: with no VM on it, its file is never read        |
  | `Look`                               | `ci` in order, `obs.yaml` says another name             | `obs`                               | `ci: no root module: tofu/clusters/ci`, then the advice |
  | the command, `--move ci/cp-1=castor` | `ci` in order, `castor.yaml` says another name          | the destination                     | the same                                                |
  | the command, `--destroy Cd/cp-1`     | `ci` in order, no `Cd.yaml`                             | `Cd`, for its grammar               | the same                                                |
  | the command, `--move ci/cp-1=Castor` | `ci` in order, `atlas.yaml` is no YAML                  | `Castor`: no file was opened before | the same                                                |

**10. ★ A destination typed at the prompt is checked when it is typed**

- **Given** `autark8s host remove atlas` in a terminal, with a VM that no flag names, and `castor.yaml` with `name: other`
- **When** I answer `Castor`, or `castor`
- **Then** the answer is refused with the message of scenario 1 or 2, and the question comes again, before any plan is shown
- **Test:** unit, in `cmd/host`, of `askForTheRest`, which holds the check the prompt really calls. It gets a hand-made `Seen` with one VM on `atlas`, and the answers `Castor`, `castor` and `borealis`. It expects the two whole messages in that order, each before the question comes again, and `borealis` as the choice. It needs no OpenTofu. Red today: `Castor` is refused with `the project has no such host`, and `castor` is taken.

**11. ★ Room is worked out from the checked destinations**

- **Given** `castor`, without the memory for a VM, and `spare.yaml`, a copy of its file with only the memory raised, so it says `name: castor`
- **When** I run `autark8s host remove atlas` and move the VM to `castor`
- **Then** it is refused for lack of room, and `spare.yaml` is not mentioned: it has no part in the move
- **Test:** one row in the existing table `TestHostRemoveRefusesAndChangesNothing`, beside its other cases of room, with the whole message of the row "no memory". Nothing but the memory differs, so no other shortage can hide the fault. Red today: the second file replaces the first one's memory. Every cluster still counts for what its VMs take, which the row "no memory beside a VM that was moved by hand" holds already.

**12. The rule and the schemas can't drift apart**

- **Given** a list of names, each with whether it is allowed
- **When** each goes through the rule in Go and through the `name` of the host, the cluster and the vSwitch schema
- **Then** all four give the listed answer, each checked against the list and not against each other
- **Test:** unit, in `topology`. Allowed: `ci`, `a`, `a1-b`, `a-`, and 70 letters, since [the grammar stays as it is](../design.md#calls-made-without-the-maintainer). Refused: the empty name, `Ci`, `1ci`, `-ci`, `ci_1`, `ci.1`, `a/b`, `é`, a space inside or in front, and a line break at the end. It is trusted once a loosened copy of one schema has failed it.

## The entry points

The builder ticks off each row in the pull request. The lookup carries most of them, and the unit tests of the lookup prove those rows: no test per command. Lines are at `fe7503b1`. Some differ from [the findings'](../findings.md#where-a-name-comes-in), which are older. Paths are below `cli/internal/`, and `cmd/` is `cli/autark8s/cmd/`.

### A. Names a person gives

| #   | Place                                                                                                                       | Reached by                                                                                                                                                    | Grammar                                                                                                                                               | Identity                                      |
| --- | --------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------- |
| A1  | `topology/topology.go:162` `ReadCluster`                                                                                    | every `cluster` command that takes a cluster, except `cluster add`; `vswitch add --cluster`                                                                   | yes                                                                                                                                                   | yes                                           |
| A2  | `topology/topology.go:321` `ReadHost`, and `ReadHostAddress`                                                                | `host unlock`, `cluster add --host`; a cluster's hosts where `cluster sync` reads one, for a data disk or DNS                                                 | yes                                                                                                                                                   | yes                                           |
| A3  | `project/switch_refresh.go:70` `ReadSwitch`                                                                                 | `hetzner vswitch status`, `sync`, `delete`                                                                                                                    | yes                                                                                                                                                   | yes, with the message of scenario 2           |
| A4  | `hetzner/vswitch.go:182`, `:224`                                                                                            | `hetzner vswitch status`, `vswitch add --hetzner`                                                                                                             | yes. With `--cluster`, the clusters' too, before Robot is asked: today `project/vswitch.go:48` checks them after                                      | through A3                                    |
| A5  | `cmd/host/play.go:131`                                                                                                      | `host install`, `configure`, `update`, `reboot`, `wipe`; `host unlock`, `host prove mirror`                                                                   | yes                                                                                                                                                   | the inventory's, B3                           |
| A6  | `project/passphrase.go:65`, `:114`                                                                                          | `host passphrase`, `host unlock`, `host install`, `host add`                                                                                                  | yes                                                                                                                                                   | no: it takes nothing from the host's file     |
| A7  | `project/hostpull.go:34`                                                                                                    | `host pull`                                                                                                                                                   | yes                                                                                                                                                   | yes, and no more of the shape (scenario 8)    |
| A8  | `hostremoval/look.go:32`, `:35`                                                                                             | `host remove <host>`                                                                                                                                          | yes                                                                                                                                                   | yes, also with no VM                          |
| A9  | `hostremoval/decide.go:157`                                                                                                 | `host remove --move`, the destination of the flag                                                                                                             | yes                                                                                                                                                   | yes                                           |
| A10 | `cmd/host/remove.go:141`                                                                                                    | `host remove`, the destination typed at the prompt                                                                                                            | yes                                                                                                                                                   | yes                                           |
| A11 | `hostremoval/decide.go:149`                                                                                                 | `host remove --move` and `--destroy`, the cluster                                                                                                             | yes                                                                                                                                                   | with the folder's, B6                         |
| A12 | `hetzner/host.go:151`                                                                                                       | `hetzner host status`                                                                                                                                         | yes                                                                                                                                                   | yes, with the message of scenario 2           |
| A13 | `hetzner/rescue.go:103`                                                                                                     | `hetzner host rescue` and `reset`, for a target that is not an address. Not in the findings: today `Epyc` is an `unknown project host`, after Robot was asked | yes, before Robot is asked                                                                                                                            | B4                                            |
| A14 | `cmd/host/prove.go:46`                                                                                                      | `host prove mirror`, before its shell runs                                                                                                                    | yes                                                                                                                                                   | yes                                           |
| A15 | `project/cluster.go:55`, `:75`, `clusteradd.go:118`, `host.go:56`, `vswitch.go:40`, `:48`, `tofu.go:49`, `kubernetes.go:47` | `cluster add`, `host add`, `vswitch add`                                                                                                                      | yes. For `cluster add --host`, before an artifact is verified (`clusteradd.go:86`). For `host add --read-hardware`, before SSH (`cmd/host/add.go:73`) | no file yet; the hosts of `--host` through A2 |
| A16 | `project/secret.go:90`                                                                                                      | `secret new kubernetes/<cluster>/...`. A folder with no cluster file keeps today's message                                                                    | yes                                                                                                                                                   | yes                                           |
| A17 | `cmd/cluster/signal.go:99`                                                                                                  | `cluster signal add` and `remove`                                                                                                                             | through A1: `open` (`cmd/cluster/access.go:42`) looks the cluster up before the file is opened again at `:108`                                        | through A1, and C1 for the bytes read again   |

### B. Folders a command reads

| #   | Place                                                                                                              | What it needs                                                                                                                                                                                              | With a wrong name in the folder                                                                                                                                                                                                                                                                                                                                               |
| --- | ------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| B1  | `topology/topology.go:257` `ClusterIDs`                                                                            | every cluster's ID, for `cluster add`                                                                                                                                                                      | Refused                                                                                                                                                                                                                                                                                                                                                                       |
| B2  | `topology/topology.go:389` `VSwitches`                                                                             | IDs, VLANs and clusters, for `cluster sync`, `cluster add`, `vswitch add`, `hetzner vswitch sync` and `delete`                                                                                             | Refused. `cluster add` reads them only after its first write today (`entail/entail.go:224`): it has to before it verifies an artifact (`project/clusteradd.go:87`), and so before `clusterSecrets` (`:96`)                                                                                                                                                                    |
| B3  | `ansible/inventory.go:77`                                                                                          | everything, for the host plays                                                                                                                                                                             | Refused, as today, with the new messages                                                                                                                                                                                                                                                                                                                                      |
| B4  | `hetzner/identity.go:64`, before a write                                                                           | every host's identity                                                                                                                                                                                      | Refused, as today, with the new messages                                                                                                                                                                                                                                                                                                                                      |
| B5  | `project/component.go:65`, only for a component that writes the names (`app:lgtm`)                                 | every cluster's name                                                                                                                                                                                       | Refused, before the first write                                                                                                                                                                                                                                                                                                                                               |
| B6  | `hostremoval/look.go:38`, `hostremoval/room.go:52`                                                                 | the clusters that use the host, and the room                                                                                                                                                               | Refused, before any state is read                                                                                                                                                                                                                                                                                                                                             |
| B7  | `cmd/observability/observability.go:182`                                                                           | every cluster on Flux, to write its files                                                                                                                                                                  | Refused, with the other reasons. `dns.Read` (`:192`) refuses first today and returns alone: it joins the list                                                                                                                                                                                                                                                                 |
| B8  | `hostremoval/room.go:48`                                                                                           | the destinations' capacity                                                                                                                                                                                 | Only the destinations' files go in (scenario 11)                                                                                                                                                                                                                                                                                                                              |
| B9  | `hostremoval/look.go:27`                                                                                           | the names of the hosts                                                                                                                                                                                     | Goes on                                                                                                                                                                                                                                                                                                                                                                       |
| B10 | `cmd/observability/observability.go:241`                                                                           | the names of the hosts, for a printed step                                                                                                                                                                 | Goes on                                                                                                                                                                                                                                                                                                                                                                       |
| B11 | `tofu/tofu.go:54`                                                                                                  | whether a root is a cluster's                                                                                                                                                                              | Goes on: `autark8s tofu clusters/Ci -- ...` still opens                                                                                                                                                                                                                                                                                                                       |
| B12 | `update/host_setting.go:24`, `cluster_resolvers.go:29`, `v030_dns_gate.go:71`, `cluster_certificate_issuers.go:66` | old layouts                                                                                                                                                                                                | Goes on, as today                                                                                                                                                                                                                                                                                                                                                             |
| B13 | `cmd/cluster/signal.go:229`                                                                                        | a row per cluster                                                                                                                                                                                          | A `broken` row (scenario 6)                                                                                                                                                                                                                                                                                                                                                   |
| B14 | `hetzner/identity.go:64`, `hetzner host list`                                                                      | a row per host                                                                                                                                                                                             | A `broken` row, as today, with the new messages                                                                                                                                                                                                                                                                                                                               |
| B15 | `cmd/completion/completion.go:288`                                                                                 | the VMs on a host                                                                                                                                                                                          | That file is skipped (scenario 7)                                                                                                                                                                                                                                                                                                                                             |
| B16 | `cmd/completion/completion.go:149`, `:193`, not in the findings                                                    | the pools, VMs or signals of the typed cluster                                                                                                                                                             | Nothing is offered for that cluster                                                                                                                                                                                                                                                                                                                                           |
| B17 | `entail/passwords.go:247`, `:420`, `:512`, newer than the findings                                                 | the other clusters on Flux, to find those that send to the ingest, when a cluster of the project is the ingest. Not at every run: see [when the ingest's users are read](#when-the-ingests-users-are-read) | Refused where such a file is read, through A1                                                                                                                                                                                                                                                                                                                                 |
| B18 | `cmd/completion/completion.go:228`, newer than the findings                                                        | the vSwitches that `hetzner vswitch status`, `sync` and `delete` take                                                                                                                                      | That file is skipped, as today, through A3. **`delete` changes:** it reads every vSwitch file through B2, so a file with a bad name, such as `Ci.yaml` with `name: Ci`, now leaves it with nothing to offer. Today it still offers the others. A file that can't be read or has another name does that already. Tab stays best effort, and the command itself tells the fault |

#### When the ingest's users are read

These reads are not new. A file read here is now refused for a wrong name, also when that cluster turns out to send nothing, because the name is checked first. All of it is only while the ingest is a cluster of the project. Three reads take part:

- **Every other cluster,** when the ingest itself is worked on, or when its list of users is missing while it runs LGTM. The list is then made whole, so this holds for a command on any cluster, also one that sends nothing (`entail/passwords.go:243`, `:311`).
- **The clusters that could share a user,** when a line the list already has would change. It leaves out the ingest, the clusters whose password the plan has opened under the cluster's own name as the user, and those with no password file (`entail/passwords.go:402`).
- **A cluster named `hosts`,** after which the hosts' own user is named, when it has a file and is not the ingest itself (`entail/passwords.go:511`).

| Caller                                                                                                                              | Reads                                                                                                                                                                                      |
| ----------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `cmd/observability/observability.go:120`, `observability set`                                                                       | every other cluster, when the new ingest is a cluster of the project. B7 has refused the same files before                                                                                 |
| `cmd/cluster/component.go:51`, `cluster component add <cluster> app:lgtm`                                                           | every other cluster                                                                                                                                                                        |
| `cmd/cluster/sync.go:84`, `cluster sync`, with `--files-only` too, not with `--check`                                               | every other cluster when it syncs the ingest, or when the list is missing; those that could share a user when a line changes; `hosts`                                                      |
| `cmd/cluster/signal.go:139`, `cluster signal add` and `remove`                                                                      | the same                                                                                                                                                                                   |
| `cmd/cluster/add.go:104`, `cluster add`                                                                                             | the same. This runs after the first write, but B1 has refused every wrong cluster file before a secret is made, so it needs no check of its own                                            |
| `cmd/host/add.go:82`, `host add`, and `cmd/host/play.go:152`, `host install` and `host configure` with the inventory the CLI builds | only while the hosts have no password for the ingest: then every other cluster when the list is missing, those that could share a user when the list has a line for the hosts, and `hosts` |

### C. Bytes a command parses itself

| #   | Place                                                        | What is checked                                                                                                       |
| --- | ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------- |
| C1  | `cmd/cluster/signal.go:117`, `:154`, `entail/entail.go:175`  | the identity of the bytes                                                                                             |
| C2  | `hostremoval/look.go:67`                                     | the identity of the bytes, before `tofu` runs                                                                         |
| C3  | `hetzner/vswitch_sync.go:66`, `:69`, `:74`                   | the rule from `topology`, for the cluster's own `name` (`:69`) and its hosts' (`:74`)                                 |
| C4  | `project/switch_refresh.go:129`, `:142`, not in the findings | the rule from `topology`, for the clusters a vSwitch lists; the check of the other files goes to B2                   |
| C5  | `check/topology_schema.go:33`, not in the findings           | every fault of the file, the name first (scenario 3). The inventory, B3, gets the name alone from the same `Validate` |

**Nothing to do in this iteration:** `project/clusteradd.go:207` and `hostremoval/edit.go:52` read back what the command made. `entail/alloy.go:120` and `cmd/observability/observability.go:265` take the ingest's cluster, which is iteration 3.

## Existing tests that change

A throwaway build of the lookup, the folder reads, the order in `validate` and the lookup in `host prove mirror` was run against the Go tests. None gets weaker: a fixture gets the name it lacked, or an expected text gets more exact.

| Test                                                                                                                                                                                                                     | Change                                                                                                                                                                                                                                                                                                                            |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 53 tests of `cluster sync` (`cli/autark8s/cmd/`) and `entail` that share the host files `h1` to `h6`                                                                                                                     | The shared host files get their `name`. No assertion changes. #1808 deletes those in `cluster_sync_gap_test.go`                                                                                                                                                                                                                   |
| `TestReadHostGivesSortedVolumeGroups`, `TestReadHostGivesTheAddressAndTheCPUPools`, `TestThePoolsAndVMsOfTheTypedCluster`, `TestAnInterruptedCommandSaysSo`, `TestAProofThatFailsGivesItsExitCodeAndAutark8sAddsNothing` | Their files get their `name`. No assertion changes                                                                                                                                                                                                                                                                                |
| `TestLookRefusesAHostWithoutAFileAndANameThatIsAPath`, `TestPullHardwareRefusesANameNoHostCanHave`, and `../hosts/mirror-a` in `mise-tasks/tests/manage-hosts/prove-mirror`                                              | They compare the whole message, which now also says what a name may be                                                                                                                                                                                                                                                            |
| `TestAddVSwitchRefusesWhatWouldNotWork`, `TestAClustersTopologyFileRefusesWhatWouldNotWork`                                                                                                                              | The case "a name with a capital" expects the one message in place of `name "X": ...`. In the first, "a cluster's name with a slash" expects the whole message too: today's `cluster "../b" is not a cluster's name` has the word `cluster` in front                                                                               |
| `TestParseHostIdentityRefusesAnInvalidIdentity`                                                                                                                                                                          | "name" and "another's name" expect the message with both names. `failed pattern validation` told nobody what was wrong                                                                                                                                                                                                            |
| `TestIdentitiesNamesABrokenFileOnPrintableLines`, `TestRescueNamesTheBrokenHostFile`                                                                                                                                     | Their file name holds an escape character, so it is now refused for its name. They still show that no escape character is printed. They keep comparing the exact escaped name, and the second still expects that nothing was written to Robot. `hetzner_reads_acceptance_test.go:210` keeps the case of a host without an address |

- **These stay as they are and must pass:** `TestReadClusterRefusesAPathToAnotherFile`, `TestReadHostRefusesANameThatIsNotOnePathElement`, `TestStatusRefusesANameThatIsNotOnePathElement` and `TestInstallWithABadNameReplacesNoPassphrase`. So must the rows of `TestHostRemoveRefusesAndChangesNothing` for a host or a cluster the project lacks: a missing file keeps its message there.
- **More fixtures without a `name` may turn up** where the throwaway build did not reach: `host remove`, `secret new`, `observability set` and what came to Tab since. A fixture gets its name; an assertion that would have to be loosened stops the line.

## For the builder

- **A `name` read from a file is printed so that it can't act on a terminal.** Most commands print it for the first time here. One case in the test of scenario 2 has an escape character in the `name`.
- **`check` says a name's fault once:** the schema's own line about the same `name`, `failed pattern validation` or `missing property 'name'`, is not printed beside it.
- **What was checked is what is used.** The bytes of the clusters and the destinations that `host remove` checked are the ones the plan and the room are worked out from. Today `hostremoval/room.go:68` reads them again. No test changes a file during a run: that is outside these scenarios.
- **`cluster add` checks every name and identity before `clusterSecrets`,** and so before the first secret is generated: `AgeKey`, `DeployKey` and `Passphrase` run in Go before `talosctl` does. It gets the vSwitches' answer in `project`, before it verifies an artifact. The refusal in `entail` stays for the other commands.
  - **The review of the build reads this order in the code.** The test of scenario 4 shows only that the refusal comes before the artifacts are verified. That `clusterSecrets` comes after that is `AddCluster`'s own order, which no test holds. A generator that can be made to fail would be a seam for the test alone.
- **A file that is no YAML, or that the system refuses to read, answers as today.** Its name can't be known, and iteration 4 has the rest.
- **`cluster sync` reads the vSwitches** in `entail`, before `tofu init`, so scenario 4 needs nothing in `sync.go`.
- **Nothing else of the shape is refused yet.** `wroker` still reads as a worker until iteration 4.

**Work beside this one**

- **[#1808](https://github.com/a-h-i/autark8s/pull/1808)** removes `cmd/cluster/gap.go`, a caller of `ReadCluster` in the findings, and changes `sync.go`. It is expected first. Whichever comes second merges `main`.
- **Tab's own filter stays as it is,** so Tab offers `Ci` and the command refuses it. A refused file is skipped and never empties a list or prints an error, but for `hetzner vswitch delete`, as B18 says. `names_test.go` gives its clusters `ci`, `logs` and `broken` no `name`: they get one.
- **[#1764](https://github.com/a-h-i/autark8s/issues/1764)**, `vswitch cluster add` and `remove`, takes both of its names through this rule.

## The release note

One file in `docs/releases/unreleased/`, read by the reviewer against [the design](../design.md#a-cluster-that-runs-under-a-refused-name). It has an `Action`. It says:

- **What is refused:** a cluster, host or vSwitch file with a bad name, or with another name, by every command that uses it. `autark8s check` refused both already.
- **What to do before updating:** `autark8s check --only topology-schema` lists the files Git does not ignore. Look at all of them, because a file nobody named can stop a command: one cluster file with a wrong name stops every `cluster add` and every `host remove`, and one vSwitch file stops every `cluster add` too, and `cluster sync` for every cluster, `--check` and `--files-only` included. **Where a cluster of the project is the ingest,** a wrong name in another cluster's file can stop the commands that make or change the ingest's list of users. For example, with `obs` as the ingest and `ci.yaml` with `name: other`, `autark8s cluster sync obs` is refused for `ci.yaml`.
- **How to repair:** for another name, correct the one that is wrong. For a bad name on something never built, rename by hand. `update` renames nothing.
- **What holds the name:** the file and its `name`, the files that list it, `autark8s.yaml`, the cluster's folders and secrets, the VMs and the OpenTofu state.
- **For a cluster that runs under a bad name:** it keeps running, it can't be renamed in place, and the new release's commands refuse it. Stay on the release you have, move to a cluster with an allowed name, then update.
- **Not in it:** steps to rename something that runs, since nobody has tried them, and `host remove`, which is for a host that is gone or retired.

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
