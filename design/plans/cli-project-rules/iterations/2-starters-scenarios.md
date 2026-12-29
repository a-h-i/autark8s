Status: draft

# Starters write valid files: scenarios

Iteration 2 of [the plan](../design.md#the-iterations), for [#1779](https://github.com/a-h-i/autark8s/issues/1779). It builds on [the name rule](../../../the-project-model.md#names-of-clusters-hosts-and-vswitches) of iteration 1. Lines are at `c4763043`.

A **starter** is a file a command writes from a template, for the adopter to own: the files of `cluster add`, `host add` and `vswitch add`.

[Three questions](#open-questions) are open. Scenarios 5 and 6 are written as if the recommendations were taken.

## What is wrong today

Each row was run on `main`: with the built CLI on a throwaway project, or, where marked "render", by rendering the starter and giving it to the schema.

| Command                             | Input                                                       | What it writes                                                                       | Refused by                                                                        |
| ----------------------------------- | ----------------------------------------------------------- | ------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------- |
| `host add`                          | `--region true`, `false` (render) or `null` (render)        | `region: true`                                                                       | `topology-schema`                                                                 |
| `host add --read-hardware` (render) | a drive ID such as `123456`, `1e5` or `foo:`                | `id: 123456`                                                                         | `topology-schema`. We know of no real drive with such an ID                       |
| `cluster add`                       | `--storage-pool true`, where the host has that volume group | `storage_pool: true`                                                                 | `topology-schema`                                                                 |
| `cluster add`                       | a name of 64 letters                                        | an `api_hostname` with a part longer than a host name may have                       | `topology-schema`                                                                 |
| `cluster add`, the project's first  | `--state-s3-endpoint HTTPS://s3.example.com`                | that endpoint in `autark8s.yaml`                                                     | `topology-schema`                                                                 |
| `cluster add`                       | `--tag 1.10`                                                | `tag: 1.10` in the Flux entry                                                        | `kustomize`                                                                       |
| `cluster add`                       | the name `true`, `false` or `null`                          | `true:` as a key in `autark8s.yaml`, and `name: true` in Cilium's values             | `topology-schema`, and `kustomize` ([question 1](#1-a-cluster-called-true-or-on)) |
| `cluster add`                       | an issuer called `123` in `autark8s.yaml`                   | nothing: it is refused, for `"123" must be a lower-case DNS-1123 label`, which it is | the command itself, wrongly                                                       |

**Late refusals.** With two vSwitch files that both list `ci`, `cluster add ci` runs `talosctl` once and `sops` four times, writes its files, and only then refuses and takes them back.

**Closed by iteration 1:** `vswitch add true`, and a host, or a host in a cluster's list, called `true`, `false` or `null`. They pass their schema on `main`. v0.2.4 still writes them wrong.

**Nothing found:**

- **`vswitch add`:** every input a person can give it writes a valid file. With `--hetzner`, only the subnet `::/0` does not (render), and scenario 1 covers it.
- **`init`:** its `autark8s.yaml` takes no input.
- **`cluster component add`:** its templates take only the names of clusters, so question 1 decides for them.

## What it prints

A file that would fail its schema. The lines about the file are the ones `check` prints, and quote no value:

```text
autark8s: topology/clusters/<name>.yaml:
  - at '/api_hostname': invalid hostname format
nothing was written
```

```text
autark8s: autark8s.yaml:
  - at '/state/default/s3/endpoint': failed pattern validation
nothing was written
```

The names `host add` refuses, in the style of `no cluster is named hosts: it is ...`:

```text
autark8s: no host is named all: it is an Ansible group, and a play for it would run on every host
autark8s: no host is named hosts: it is an Ansible group, and a play for it would run on every host
autark8s: no host is named localhost: it is Ansible's name for the workstation, whose own tasks would run on this host
```

The names `cluster add` refuses, if question 1 is answered as recommended:

```text
autark8s: no cluster is named on: YAML can read it as true, false or null, and the platform's files need it to be text
```

## Scenarios

**1. What I give as text is written as text**

- **Given** a value that YAML would read as something else, such as the region `true`, the volume group `null`, the issuer `123` or the tag `1.10`
- **When** a command writes it into a starter
- **Then** the file holds it as text, with the value I gave, and passes its schema
- **Test:** unit, in `project`, pure: the data in, the text out, and no file.
  - It goes through the code's own list of the YAML starters, the one the commands render from. There is no such list today, so the builder makes it. A starter in the list without test data fails the test.
  - For each text a starter takes, it sets that text to `true`, `123`, `1.10` and `a:`, one at a time, renders the file, and expects the value back as a string of the same content. It does not ask whether the command would take the value.
  - Red today for the region, the drive ID, the volume group, the issuers, the API's host name, the tag and Cilium's cluster name.
- **Must not change:** a value that needs no quotes is written without them, as today. `host pull` writes the `hardware` block with the same template, so quoting everything would show a change in every host file. `TestReplaceHardwareWritesNothingWhenTheBlockMatches` holds that.

**2. A file that would fail is never written**

- **Given** a project that has no cluster yet
- **When** I run `autark8s cluster add` with a name of 64 letters, or with `--state-s3-endpoint HTTPS://s3.example.com`
- **Then** it is refused with [the text above](#what-it-prints), and nothing was written and no secret made
- **Test:** unit, in `project`, through `AddCluster`: a case for each input, on the fixture its tests have, with `PATH` emptied first. It compares the whole message, and the project before and after. No stub is needed: on `main` the 64-letter name gets as far as `talosctl: executable file not found in $PATH`, so the message itself shows which came first.
- **And** one row, "a CPU twice", in `TestAddHostRefusesWhatTheSchemaWould`: no input of the command reaches this, and it shows that `AddHost` asks the schema before it makes the passphrase. Red today.
- `vswitch add` has the same check and no case: no input was found that reaches it, and it makes no secret.

**3. `cluster add` knows every file it will write before it makes a secret**

- **Given** two vSwitch files that both list `ci`
- **When** I run `autark8s cluster add ci ...`
- **Then** it is refused with today's message, `cluster ci is in more than one vSwitch file: one, two`, and no secret was made and no file written, not even one it takes back
- **Test:** the command, because the plan of the derived files is made there. The existing `TestClusterAddThatCannotRenderWritesNothingAndCanBeRunAgain`, with `PATH` emptied for the run that is refused and put back for the second. Red today: it answers that `talosctl` is not found.

**4. `host add` refuses a name Ansible takes for something else**

- **Given** any project
- **When** I run `autark8s host add` with the name `all`, `hosts` or `localhost`
- **Then** it is refused with [the text above](#what-it-prints), before Robot or the server is asked, and nothing is written
- **Test:** unit, in `project`: `CheckNewHost` with each of the three names, comparing the whole message. Then one case for the order, in the command: `localhost` beside `Epyc` in `TestHostAddRefusesABadNameBeforeItReadsTheHardware`, whose `ssh` leaves a mark when it runs. Red today.
- The inventory takes the names from the same list and keeps its messages. `TestInventoryAcceptanceGroupNames` holds them.

**5. `cluster add` refuses a name YAML can read as something else** ([question 1](#1-a-cluster-called-true-or-on))

- **Given** any project
- **When** I run `autark8s cluster add` with one of the names `true`, `false`, `null`, `yes`, `no`, `on`, `off`, `y` and `n`
- **Then** it is refused with [the text above](#what-it-prints), and nothing is written
- **And** a cluster that has such a name already is taken by every other command as today
- **Test:** unit, in `project`, pure: the rule with each of the nine names, and with `one` and `nu`, which are allowed. One of the nine also goes through `AddCluster`, comparing the whole message. Red today.

**6. A fault that was in `autark8s.yaml` before does not stop `cluster add`** ([question 2](#2-autark8syaml-has-a-fault-already))

- **Given** an `autark8s.yaml` with a misspelt section, `observabilty: {}`
- **When** I run `autark8s cluster add ci ...`
- **Then** it adds the cluster as today, and the misspelt section stays as it was
- **Test:** unit, in `project`, pure: the text of the settings in, the text with the cluster's key and the state's default out. Two cases: the misspelt section comes through, and an endpoint of `HTTPS://` is refused. The first is green today by way of the command, and guards against checking the whole file. It is trusted once a copy that does so has failed it.

## The entry points

The builder ticks off each row in the pull request. Paths are below `cli/internal/`, and `cmd/` is `cli/autark8s/cmd/`.

| #   | Place                                                                                      | What changes                                                                                                                 | Scenario |
| --- | ------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------- | -------- |
| E1  | `project/yamlname.go:10` `yamlName`                                                        | Covers any text, not three names                                                                                             | 1        |
| E2  | `project/host.yaml.tmpl:3`, `:30`                                                          | The region and the drive's ID. `host pull` renders `:30` too (`project/hostpull.go:66`)                                      | 1        |
| E3  | `project/cluster.yaml.tmpl:10`, `:19`, `:31`                                               | The API's host name, the issuers, the volume group                                                                           | 1        |
| E4  | `project/vswitch.yaml.tmpl:8`                                                              | The subnet and its gateway                                                                                                   | 1        |
| E5  | `project/kubernetes/autark8s.yaml.tmpl:11`, `project/kubernetes/cilium/values.yaml.tmpl:8` | The tag, the cluster's name. The templates have no function for it yet (`project/kubernetes.go:22`)                          | 1        |
| E6  | `project/cluster.go:111`                                                                   | The cluster's file is checked once rendered. `clusterFiles` parses it (`project/clusteradd.go:223`), which is not the schema | 2        |
| E7  | `project/clusteradd.go:103`, `:372`                                                        | The new text of `autark8s.yaml` is made and checked before the secrets, apart from the write                                 | 2, 6     |
| E8  | `project/clusteradd.go:99`, `:378`; `cmd/cluster/add.go:99`                                | The derived files are planned from the proposed files, before `clusterSecrets`                                               | 3        |
| E9  | `project/host.go:113`                                                                      | The file is checked before `HostPassphrase` at `:116`                                                                        | 2        |
| E10 | `project/host.go:53` `CheckNewHost`, `cmd/host/add.go:62`                                  | The three names. Without `--hetzner` the command calls only `CheckName` before it reads the hardware                         | 4        |
| E11 | `ansible/inventory.go:31`                                                                  | Reads the names from the shared list                                                                                         | 4        |
| E12 | `project/vswitch.go:101`                                                                   | The file is checked before `writeNew`. `vswitch add --hetzner` comes through here too (`hetzner/vswitch.go:245`)             | 2        |
| E13 | `project/clusteradd.go:124`                                                                | The nine names, beside `hosts`                                                                                               | 5        |

**For the builder to know:**

- **The age key** is known only once it is made. The settings are checked with a stand-in before the first secret, and once more with the real key before the first write. The second check has no test: only a fault in our own generator could fail it.
- **The plan of the derived files must be the same as today's.** `TestClusterAddRendersTheFilesThatFollowFromTheTopology` holds that. How it is made from files not yet written is [the builder's](../design.md#left-to-the-builder).
- **`TestTheStartersWriteANameThatYAMLReadsAsAString`** says a part of scenario 1. It goes when that test holds its cases.

## Where other work touches the same code

- **[#1858](https://github.com/a-h-i/autark8s/pull/1858), the YAML writes.** None of its four faults is fixed here.
  - **`cluster add`'s undo** (`project/kept.go:43`, `project/clusteradd.go:356`) is in the function E7 and E8 change. It stays as it is. It runs less often, because a refusal no longer comes after a write, but a write that fails still brings its fault out.
  - **The settings are a function from text to text,** with today's encoder inside. The module can replace the encoder later without a change here. The fault of an emptied key sits in that encoder too, and `cluster add` empties none.
  - **`cluster component add`'s late refusal** is in code this iteration does not touch.
- **[#1842](https://github.com/a-h-i/autark8s/pull/1842), `vswitch cluster add` and `remove`.** It splits the checks of `AddVSwitch` into functions and leaves the rendering at E12. Whoever is second brings the other in.

## The release note

One note, `Fixed`, area `cli`. **No adopter has to act:** the command now refuses, or writes right, what it wrote wrong before, and a file it wrote wrong is one `autark8s check` refuses already. So it is not breaking.

> **`cluster add`, `host add` and `vswitch add` no longer write a file that `autark8s check` refuses.**
>
> A value that YAML reads as something other than text, such as a vSwitch called `true` or a volume group called `null`, was written without quotes. It is now quoted. What still would not pass is refused before a file is written or a secret is made. `host add` also refuses the names `all`, `hosts` and `localhost`, which every host play refused afterwards, and `cluster add` refuses `true`, `false`, `null`, `yes`, `no`, `on`, `off`, `y` and `n`, which the platform's own files can't hold. If you have a file like that, `autark8s check` names it: put a value that YAML misreads in quotes.

The part about `cluster add`'s names follows question 1.

## Open questions

For the lead.

### 1. A cluster called `true`, or `on`

**Quoting in our starters is not enough.** The platform's manifests take the name by substitution, as in `cluster: ${CLUSTER_NAME}` (`kubernetes/configs/platform-monitoring/cluster.yaml:16`, `flux.yaml:55`). With `true` and `null` quoted by hand in every starter, `autark8s check` still fails: `labels/cluster: got boolean, want string`. Without that edit, `false`, `yes`, `no`, `on`, `off`, `y` and `n` fail in the same place. All nine were run.

- **a. `cluster add` refuses the nine names (recommended).** One list and one message. A cluster with such a name can't pass `check` today, so nobody loses one that works. Hosts and vSwitches keep these names. It costs a third rule on a new cluster's name, beside the grammar and `hosts`, and the design's "map keys too" is then not needed for `autark8s.yaml`.
- **b. Quote in the starters, and make the platform's manifests hold such a name.** No name is refused. It costs a change to every manifest that takes the name as a whole value (`controllers/alloy/` and `controllers/external-dns/` have some too), a way to keep quotes through Kustomize and Flux's substitution, which was not tried, and a live run. All that for names nobody has asked for.
- **c. Quote in the starters only.** The least work, and `cluster add true` still leaves a project that fails `check`.

### 2. `autark8s.yaml` has a fault already

`cluster add` writes into a file the adopter had before. Today it goes on when that file has a fault elsewhere, such as a misspelt section.

- **a. Judge only what the command adds (recommended).** Nothing that works today stops. Iteration 4 then decides by section, with its repairs, as [decided](../decisions.md#a-command-is-refused-for-what-it-uses-and-warned-about-the-rest). It costs that until then the written file can still fail `check`, for a fault the command did not make, and the design's words "a file that would fail is never written" hold only for what the command adds.
- **b. Judge the whole file.** The words hold as written. It costs an adopter with any fault in the settings a hand edit before `cluster add` works, and an answer that changes twice: refused now, and in iteration 4 only warned about when the command does not use that section.

### 3. An admin called `123`

Found on the way: `autark8s admin add 123 --age <key>` leaves an `autark8s.yaml` that fails `topology-schema`, because the key is written without quotes (`project/admin.go:389`, `yamledit/yamledit.go:144`). `cluster add` writes its key with the same lines.

- **a. A fix of its own (recommended).** It is small, and [a fix is its own pull request](../../../../docs/contributing/changes.md#one-change). It costs one more pull request.
- **b. In this iteration.** It costs a command here that writes no starter. With 1b or 1c the lines change here anyway, and then this is the better answer.

## What is shown where

- **Go tests:** every scenario.
- **No live run:** every new line decides from text or files. The pull request shows the rows of [the first table](#what-is-wrong-today) with the built CLI before and after, on a throwaway copy of the reference project.
- **Not covered on purpose:** what the name rule, the undo and the derived files do already. They have their tests.
