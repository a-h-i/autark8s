Status: approved 2026-12-29 (the maintainer, through his answers, after three rounds of independent review)

# Starters write valid files: scenarios

Iteration 2 of [the plan](../design.md#the-iterations), for [#1779](https://github.com/a-h-i/autark8s/issues/1779). It builds on [the name rule](../../../the-project-model.md#names-of-clusters-hosts-and-vswitches) of iteration 1. Lines are at `c4763043`.

A **starter** is a file a command writes from a template, for the adopter to own: the files of `cluster add`, `host add` and `vswitch add`.

**This iteration covers the starters that are YAML.** `cluster add` also writes OpenTofu files, and [a fault in those](#found-not-in-this-iteration) is an issue of its own.

No question is open. The maintainer [decided](#decided-by-the-maintainer) which names `cluster add` refuses.

## What is wrong today

Each row was run on `main`: with the built CLI on a throwaway project, or, where marked "render", by rendering the starter and giving it to the schema.

| Command                                | Input                                                                                                                                                               | What it writes                                                                       | Refused by                                                                                 |
| -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------ |
| `host add`                             | `--region true`, `false` (render) or `null` (render)                                                                                                                | `region: true`                                                                       | `topology-schema`                                                                          |
| `host add --read-hardware` (render)    | a drive ID such as `123456`, `1e5` or `foo:`                                                                                                                        | `id: 123456`                                                                         | `topology-schema`. We know of no real drive with such an ID                                |
| `cluster add`                          | `--storage-pool true`, where the host has that volume group                                                                                                         | `storage_pool: true`                                                                 | `topology-schema`                                                                          |
| `cluster add`                          | a name of 64 letters                                                                                                                                                | an `api_hostname` with a part longer than a host name may have                       | `topology-schema`                                                                          |
| `cluster add`, without `state.default` | `--state-s3-endpoint HTTPS://s3.example.com`                                                                                                                        | that endpoint in `autark8s.yaml`                                                     | `topology-schema`                                                                          |
| `cluster add`                          | `--tag 1.10`                                                                                                                                                        | `tag: 1.10` in the Flux entry                                                        | `kustomize`                                                                                |
| `cluster add`                          | the name `true`, `false` or `null`                                                                                                                                  | `true:` as a key in `autark8s.yaml`, and `name: true` in Cilium's values             | `topology-schema`, and `kustomize` ([the decision](#decided-by-the-maintainer))            |
| `cluster add`                          | the name `autark8s`                                                                                                                                                 | a folder `kubernetes/autark8s/`, where Flux lays the platform's files                | `kustomize`, for every cluster of the project ([the decision](#decided-by-the-maintainer)) |
| `vswitch add --hetzner` (render)       | a gateway or a subnet that starts with a colon, such as `::1`. One that ends with a colon can fail: the gateway `2001:db8::` does, the subnet `2001:db8::` does not | `{ ip: 2001:db8::, mask: 64, gateway: ::1 }`                                         | `topology-schema`, as invalid YAML                                                         |
| `cluster add`                          | an issuer called `123` in `autark8s.yaml`                                                                                                                           | nothing: it is refused, for `"123" must be a lower-case DNS-1123 label`, which it is | the command itself, wrongly                                                                |

**Late refusals.** With two vSwitch files that both list `ci`, `cluster add ci` runs `talosctl` once and `sops` four times, writes its files, and only then refuses and takes them back.

**Closed by iteration 1:** `vswitch add true`, and a host, or a host in a cluster's list, called `true`, `false` or `null`. They pass their schema on `main`. v0.2.4 still writes them wrong.

**Nothing found:**

- **`vswitch add` without `--hetzner`:** every input a person can give it writes a valid file.
- **`init`:** its `autark8s.yaml` takes no input.
- **`cluster component add`:** its templates take only the names of clusters, so [the decision on those](#decided-by-the-maintainer) covers them.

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

The names `cluster add` refuses. The first line is for each of the nine names YAML can misread:

```text
autark8s: no cluster is named on: YAML can read it as true, false or null, and the platform's files need it to be text
autark8s: no cluster is named autark8s: kubernetes/autark8s/ is where Flux lays the platform's files
```

Settings that changed while `cluster add` ran, in the words `secret` commands have for it (`secrets/secrets.go:105`):

```text
autark8s: autark8s.yaml changed while this ran, and is kept as it is now: run this again
```

## Scenarios

**1. What I give as text is written as text**

- **Given** a value that YAML would read as something else, such as the region `true`, the volume group `null`, the issuer `123`, the tag `1.10` or the gateway `::1`
- **When** a command writes it into a YAML starter
- **Then** the file holds it as text, with the value I gave, and passes its schema
- **Test:** unit, in `project`, pure: the data in, the text out, and no file. Red today for the region, the drive ID, the volume group, the issuers, the API's host name, the tag, Cilium's cluster name and the gateway.
  - **The starters:** the seven files of a cluster's Kubernetes folder come from the list the command writes from, `KubernetesFolder.files`. The host, the cluster and the vSwitch each render on their own, so the test names those three.
  - **The places:** a case for each one that holds a text a person or a provider gives, and nothing else in the same scalar. That includes the entries of a list (a cluster's hosts and issuers) and the keys of a map (a vSwitch's clusters).
  - **The values:** each place takes `true`, `false`, `null`, `123`, `1.10`, `a:`, `::1` and `2001:db8::`, one at a time. The test does not ask whether the command would take the value.
  - **What it expects:** it reads every document of the file, the Flux entry has several, and finds at that place a scalar node, tagged as a string, with exactly the value given.
  - **The schemas:** one ordinary host, cluster and vSwitch each pass theirs, and so do the three with the names `true`, `false` and `null`, as `TestTheStartersWriteANameThatYAMLReadsAsAString` has it today. A cluster with the issuer `123` also goes through `topology.ParseCluster`, which is what refuses it today (`topology/certificates.go:51`).
- **What the test can't catch:** a file added to the Kubernetes folder is rendered by the test, but a new place in it, or a new starter that renders on its own, needs its case written. The review of a change to a template looks for that.
- **Not in the test:** comments, file names and addresses made from a name, numbers, and values from a fixed list. None can give such a value back unchanged.
- **Must not change:** a value that needs no quotes is written without them, as today. `host pull` writes the `hardware` block with the same template, so quoting everything would show a change in every host file. `TestReplaceHardwareReplacesOnlyTheHardwareBlock` holds that: it compares the lines of the drives' IDs, which have no quotes (`project/hostpull_test.go:35-52`).

**2. A file that would fail is never written**

- **Given** an `autark8s.yaml` with no `state.default`
- **When** I run `autark8s cluster add` with a name of 64 letters, or with `--state-s3-endpoint HTTPS://s3.example.com`
- **Then** it is refused with [the text above](#what-it-prints), and nothing was written and no secret made
- **Test:** unit, in `project`, through `AddCluster`: a case for each input, on the fixture its tests have, with `PATH` emptied first. It compares the whole message, and the project before and after. No stub is needed: on `main` the 64-letter name gets as far as `talosctl: executable file not found in $PATH`, so the message itself shows that the refusal comes before `talosctl`.
- **And** one row, "a CPU twice", in `TestAddHostRefusesWhatTheSchemaWould`: no input of the command reaches this, and it shows that `AddHost` asks the schema. Red today.
- **What the test can't show:** that nothing was made in memory, or written and taken back. The age key, the deploy key and the passphrase are made before `talosctl` runs (`project/clusteradd.go:258-271`). The build review reads the order of the calls for that, in `AddCluster` and in `AddHost` before `HostPassphrase`.
- **Must not change:** where `state.default` is there already, the endpoint `HTTPS://s3.example.com` is taken as today. It goes only into the cluster's OpenTofu files, which no schema covers.
- `vswitch add` has the same check and no case: no input was found that reaches it, and it makes no secret.

**3. `cluster add` knows every file it will write before it makes a secret**

- **Given** two vSwitch files that both list `ci`
- **When** I run `autark8s cluster add ci ...`
- **Then** it is refused with today's message, `cluster ci is in more than one vSwitch file: one, two`, and no secret was made and no file written, not even one it takes back
- **Test:** the command, because the plan of the derived files is made there. The existing `TestClusterAddThatCannotRenderWritesNothingAndCanBeRunAgain`, with `PATH` emptied for the run that is refused and put back for the second. Red today: it answers that `talosctl` is not found.
- It shows the refusal before `talosctl`, and that the project ends as it was. The rest of the order is read in the build review, as in scenario 2.

**4. `host add` refuses a name Ansible takes for something else**

- **Given** any project
- **When** I run `autark8s host add` with the name `all`, `hosts` or `localhost`
- **Then** it is refused with [the text above](#what-it-prints), before Robot or the server is asked, and nothing is written
- **Test:** unit, in `project`: `CheckNewHost` with each of the three names, comparing the whole message. Then one case for the order, in the command: `localhost` beside `Epyc` in `TestHostAddRefusesABadNameBeforeItReadsTheHardware`, whose `ssh` leaves a mark when it runs. Red today.
- The mark shows the order for SSH only. For Robot, the build review reads that the names are checked before the two ways part (`cmd/host/add.go:62-77`).
- The inventory takes the names from the same list and keeps its messages. `TestInventoryAcceptanceGroupNames` holds them.

**5. `cluster add` refuses a name the platform's files can't hold** ([decided](#decided-by-the-maintainer))

- **Given** any project
- **When** I run `autark8s cluster add` with one of the names `true`, `false`, `null`, `yes`, `no`, `on`, `off`, `y` and `n`, or with `autark8s`
- **Then** it is refused with [the text above](#what-it-prints), and nothing is written
- **And** `null` gets the same words as the other eight names YAML can misread: `no cluster is named null: YAML can read it as true, false or null, and the platform's files need it to be text`
- **And** a cluster that has such a name already is taken by every other command as today
- **Test:** unit, in `project`, pure: the rule with each of the ten names, comparing the whole message, and with `one` and `nu`, which are allowed. One of the ten also goes through `AddCluster`, comparing the whole message. Red today.

**6. A fault that was in `autark8s.yaml` before does not stop `cluster add`**

- **Given** an `autark8s.yaml` with a misspelt section, `observabilty: {}`
- **When** I run `autark8s cluster add ci ...`
- **Then** it adds the cluster as today, and the misspelt section stays as it was
- **Test:** unit, in `project`, pure: the text of the settings in, the text with the cluster's key and the state's default out.
  - The misspelt section comes through. Green today by way of the command, it guards against checking the whole file, and is trusted once a copy that does so has failed it.
  - With no `state.default`, the endpoint `HTTPS://s3.example.com` is refused.
  - With a `state.default`, the same endpoint is not looked at, and the default stays.
- **What is judged** is what the command adds: the cluster's entry, its key in the map included, and `state.default` when it writes one.

**7. `cluster add` does not replace settings that are not the ones it planned from**

- **Given** `cluster add` has planned from `autark8s.yaml`, and a change to that file is on disk when the command compares, right before it replaces the settings
- **When** it compares
- **Then** it is refused with [the text above](#what-it-prints), nothing of the settings is written, the change stays, and none of the command's files are left
- **It compares once.** Nothing watches the file, so an edit saved after the comparison is not noticed.
- **Test:** unit, in `project`, through `AddCluster`: the function it is given to plan the derived files saves a comment to `autark8s.yaml`. It compares the whole message, and the project with the one before plus that comment.
- This is new because the settings are now prepared before the secrets. Today the command reads the file again after them.

## The entry points

The builder ticks off each row in the pull request. Paths are below `cli/internal/`, and `cmd/` is `cli/autark8s/cmd/`.

| #   | Place                                                                                      | What changes                                                                                                                                                                                  | Scenario |
| --- | ------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| E1  | `project/yamlname.go:10` `yamlName`                                                        | Covers any text, not three names                                                                                                                                                              | 1        |
| E2  | `project/host.yaml.tmpl:3`, `:30`                                                          | The region and the drive's ID. `host pull` renders `:30` too (`project/hostpull.go:66`)                                                                                                       | 1        |
| E3  | `project/cluster.yaml.tmpl:10`, `:19`, `:31`                                               | The API's host name, the issuers, the volume group                                                                                                                                            | 1        |
| E4  | `project/vswitch.yaml.tmpl:8`                                                              | The subnet and its gateway                                                                                                                                                                    | 1        |
| E5  | `project/kubernetes/autark8s.yaml.tmpl:11`, `project/kubernetes/cilium/values.yaml.tmpl:8` | The tag, the cluster's name. The templates have no function for it yet (`project/kubernetes.go:22`)                                                                                           | 1        |
| E6  | `project/cluster.go:111`                                                                   | The cluster's file is checked once rendered. `clusterFiles` parses it (`project/clusteradd.go:223`), which is not the schema                                                                  | 2        |
| E7  | `project/clusteradd.go:103`, `:372`                                                        | The new text of `autark8s.yaml` is made and checked before the secrets, apart from the write. The exact input of the plan is kept, and compared with the file where the settings are replaced | 2, 6, 7  |
| E8  | `project/clusteradd.go:99`, `:378`; `cmd/cluster/add.go:99`                                | The derived files are planned from the proposed files, before `clusterSecrets`                                                                                                                | 3        |
| E9  | `project/host.go:113`                                                                      | The file is checked before `HostPassphrase` at `:116`                                                                                                                                         | 2        |
| E10 | `project/host.go:53` `CheckNewHost`, `cmd/host/add.go:62`                                  | The three names, before Robot and SSH part. Without `--hetzner` the command calls only `CheckName` before it reads the hardware                                                               | 4        |
| E11 | `ansible/inventory.go:31`                                                                  | Reads the names from the shared list                                                                                                                                                          | 4        |
| E12 | `project/vswitch.go:101`                                                                   | The file is checked before `writeNew`. `vswitch add --hetzner` comes through here too (`hetzner/vswitch.go:245`)                                                                              | 2        |
| E13 | `project/clusteradd.go:124`                                                                | The ten names, in `checkNewCluster` beside `hosts`                                                                                                                                            | 5        |

**For the builder to know:**

- **The age key** is known only once it is made. The settings are checked with a stand-in before the first secret, and once more with the real key before the first write. The second check has no test: only a fault in our own generator could fail it.
- **The comparison of the settings** (decided by the lead):
  - It is made on the exact input the plan was computed from. That there was no file counts as input too.
  - It is made where the settings are replaced, not only before the first file is written.
  - The undo does not restore settings this command never wrote. Today it puts back every path that differs (`project/kept.go:43`), which would erase the edit that was just refused.
- **`TestAddClusterThatCannotUndoNamesWhatIsLeft` keeps its assertions.** Its fault sits in the planning function, which now runs before there is anything to undo. It moves into the `Write` of the `stubEntailed` the tests have, as in the test above it.
- **The names are refused at creation only,** in `checkNewCluster`. `topology.CheckName` stays as it is. This is an exception to the rule of [#1779](https://github.com/a-h-i/autark8s/issues/1779) that a name is judged the same when it is made and when it is read. A running cluster [can't be renamed](../../../the-project-model.md#names-of-clusters-hosts-and-vswitches), and `CheckName` is asked for every file, so a refusal there could stop work on the project's other clusters too.
- **The plan of the derived files must be the same as today's.** `TestClusterAddRendersTheFilesThatFollowFromTheTopology` holds that, with the `cluster sync --check` it ends on. How it is made from files not yet written is [the builder's](../design.md#left-to-the-builder), within this:
  - It stays above `project`, where `cmd/cluster/add.go:98-105` makes it, and keeps `WithIngestList`.
  - It is made against the project as it will be. The topology alone is not enough: the plan also reads the settings, `controllers` and `configs` (`entail/entail.go:170-235`).
  - What it plans is written to the real project, so paths relative to the root need care.
  - It may run `sops` to read a secret that exists. That is not making one.
- **`TestTheStartersWriteANameThatYAMLReadsAsAString`** says a part of scenario 1. It goes when that test holds its cases.

## Where other work touches the same code

- **[#1858](https://github.com/a-h-i/autark8s/pull/1858), the YAML writes.** None of its four faults is fixed here.
  - **`cluster add`'s undo** (`project/kept.go:43`, `project/clusteradd.go:356`) is in the function E7 and E8 change. Scenario 7 brings the comparison, and an undo that leaves settings alone which the command never wrote. The rest is a limit the maintainer accepted ([#1899](https://github.com/a-h-i/autark8s/issues/1899)), and nothing here changes it: once the settings are written and a later step fails, the undo can still erase an edit saved since.
  - **The settings are a function from text to text,** with today's encoder inside. The module can replace the encoder later without a change here. The fault of an emptied key sits in that encoder too, and `cluster add` empties none.
  - **`cluster component add`'s late refusal** is in code this iteration does not touch.
- **[#1842](https://github.com/a-h-i/autark8s/pull/1842), `vswitch cluster add` and `remove`.** It splits the checks of `AddVSwitch` into functions and leaves the rendering at E12. Whoever is second brings the other in.

## The release note

One note, `Fixed`, area `cli`. **No adopter has to act:** nothing they have needs an edit to upgrade, and every command still reads the files they have. A script that creates a cluster or a host under one of the refused names must choose another, and what it made failed `autark8s check` or the first host play already. So it is not breaking.

> **`cluster add`, `host add` and `vswitch add` write text as text in their YAML files.**
>
> A value that YAML reads as something else, such as a volume group called `null`, a release tag `1.10` or a vSwitch gateway `::1`, was written without quotes, and `autark8s check` refused the file. It is now quoted. A topology file that would not pass its schema is refused before anything is written or a secret is made, and so is a cluster that is in two vSwitch files. `cluster add` also compares `autark8s.yaml` once, right before it replaces it, and refuses if it is no longer the file it planned from.
>
> Some names are refused for something new. `host add` refuses `all`, `hosts` and `localhost`, which Ansible takes for something else. `cluster add` refuses `autark8s`, where the platform's own files go, and `true`, `false`, `null`, `yes`, `no`, `on`, `off`, `y` and `n`, which the platform's files can't hold. What you have already is read as before.

- `vswitch add true` was fixed by iteration 1. Add it here only if one release brings both.

## Found, not in this iteration

- **A backslash breaks the OpenTofu starters.** `--modules` and `--state-s3-endpoint` go as they are into quoted HCL text (`project/tofu/main.tf.tmpl:21`, `:29`, `project/tofu/versions.tf.tmpl:11`), and their checks let a backslash through (`project/tofu.go:53`, `project/state.go:46`). It needs an issue of its own. To see it, in a project that has a `state.default`:

  ```sh
  autark8s cluster add hcl --modules '../a\q' --state-s3-bucket abc --state-s3-region abc \
    --state-s3-endpoint 'https://s3.example.com/\q' ... # and the flags every cluster needs
  autark8s check --only tofu-fmt
  ```

  The first succeeds. The second fails with `Invalid escape sequence` in `tofu/clusters/hcl/`.

- **An admin called `123`.** `autark8s admin add 123 --age <key>` leaves an `autark8s.yaml` that fails `topology-schema`, because the key is written without quotes (`project/admin.go:389`, `yamledit/yamledit.go:144`). The lead decided on a fix of its own: this command writes no starter, and [a fix is its own pull request](../../../../docs/contributing/changes.md#one-change).

## Decided by the maintainer

**May a new cluster be called `true`, `on` or `autark8s`? No (2026-12-29): `cluster add` refuses all ten names.** They fail for two reasons.

- **Nine that YAML misreads:** `true`, `false`, `null`, `yes`, `no`, `on`, `off`, `y` and `n`. Quoting in our starters is not enough. The platform's manifests take the name by substitution, as in `cluster: ${CLUSTER_NAME}` (`kubernetes/configs/platform-monitoring/cluster.yaml:16`, `flux.yaml:55`). With `true` and `null` quoted by hand in every starter, `autark8s check` still fails: `labels/cluster: got boolean, want string`, and `got null` for `null`. Without that edit, the other seven fail in the same place. All nine were run.
- **`autark8s`:** its folder is `kubernetes/autark8s/`, where Flux lays the platform's files. `cluster add autark8s` succeeds, and then `autark8s check --only kustomize` fails for every cluster of the project: `its tree cannot be laid out`. No quoting helps, so it was refused in each option.

- **Why:** one list, with a reason for each kind. A cluster with such a name can't pass `check` today, so nobody loses one that works. Hosts and vSwitches keep these names. It costs a third rule on a new cluster's name, beside the grammar and `hosts`, and one that holds at creation only.
- **Rejected: refuse `autark8s`, quote in the starters, and make the platform's manifests hold the other nine.** It costs a change to every manifest that takes the name as a whole value (`controllers/alloy/` and `controllers/external-dns/` have some too), a way to keep quotes through Kustomize and Flux's substitution, which was not tried, and a live run. All that for names nobody has asked for.
- **Rejected: refuse `autark8s`, and quote in the starters only.** The least work, and `cluster add true` still leaves a project that fails `check`.

## Settled by the lead

- **A fault that was in `autark8s.yaml` before:** `cluster add` judges only what it adds (scenario 6). Judging the whole file would stop an adopter with any fault in it, and iteration 4 would change the answer again, to a [warning](../decisions.md#a-command-is-refused-for-what-it-uses-and-warned-about-the-rest). Until then the written file can still fail `check`, for a fault the command did not make.

## What is shown where

- **Go tests:** every scenario.
- **No live run:** every new line decides from text or files. The pull request shows the rows of [the first table](#what-is-wrong-today) with the built CLI before and after, on a throwaway copy of the reference project.
- **Not covered on purpose:** what the name rule, the undo and the derived files do already. They have their tests.
