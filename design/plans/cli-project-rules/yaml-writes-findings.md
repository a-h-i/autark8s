# One YAML module for the CLI: findings

What [yaml-writes.md](yaml-writes.md) rests on, read from `main` at `3f04c46d` and from #1842 at `804d9e48`. Paths are below `cli/internal/`. Losses marked "run" were seen with a throwaway test or the built CLI, outside the repository. Four independent reviews checked it against the code, and what they found is worked in. [The list of every place](#every-place-outside-the-module) is newer: `main` at `0d2985d2`.

In short: six ways to write, and the most used one, the library's encoder, changes lines nobody touched. The library can't be told otherwise.

## Every place outside the module

Functions of the shipped CLI (`cli/autark8s` and `cli/internal`) at `0d2985d2` that encode, edit or decode YAML without the module's help, or by its node edits. They were found by resolving each call to its package by type, not by its name. Test files are left out. Each function is in the iteration that empties it: 72 functions in 46 files.

| Iteration | Functions                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 7.2 (2)   | `project/switch_refresh.go`: `Refresh`, `Save`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| 7.4 (2)   | `update/observability_ingest.go`: `stateSignals`; `update/cluster_certificate_issuers.go`: `stateCertificateIssuers`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| 7.5 (1)   | `project/entry.go`: `addFluxComponents`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| 7.6 (1)   | `project/admin.go`: `editProject`, with five callers: `RemoveAdmin`, which leaves it in 7.1, `AddAdmin`, which leaves it in 7.3, and `SetRepo`, `SetIngest`, `writeCluster`                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| 7.8 (1)   | `hostremoval/edit.go`: `edit`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| 7.9 (5)   | `topology/signals_edit.go`: `EditSignals`, `onlySignalsDiffer`; `project/hostpull.go`: `replaceHardware`, `sameOutsideHardware`, `hardwareOf`                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| 7.10 (10) | `update/`: `CertificateIssuers.Apply` (`certificate_issuers.go`), `updateClusterIssuer` (`cluster_certificate_issuers.go`), `generateFolder` (`generated_folder.go`), `GitHubHostKeys.Apply` (`left_behind.go`), `addRepo` and `removeVars` (`repo_block.go`), `StateDefault.Apply` (`state_default.go`); `kustomization/kustomization.go`: `Add`, `Remove`, `Replace`, which `cluster component add` leaves in 7.5 and the plan of `cluster sync` in 7.7                                                                                                                                                            |
| 7.11 (5)  | `update/`: `moveResolvers` (`cluster_resolvers.go`), `RenameHostSetting.Apply` (`host_setting.go`), `withSignatureCheck` (`yamlblock.go`), `raise` (`raise.go`, with `collections.go`), `pinSet.apply` (`pins.go`, with `pins_yaml.go`)                                                                                                                                                                                                                                                                                                                                                                              |
| 7.12 (13) | `access/access.go`: `Talosconfig`; `access/oidc.go`: `OIDCKubeconfig`, which also decodes; `ansible/inventory.go`: `inventory`, `inventoryNode`; `bootstrap/build.go`: `buildFlux`; `bootstrap/install.go`: `installFlux`, `applySecret`; `entail/entail.go`: `render`; `project/clusteradd.go`: `clusterSecrets`; `project/passphrase.go`: `writePassphrase`; `project/secret.go`: `NewSecret.Write`; `secrets/secrets.go`: `StageNew`; `update/repo_block.go`: `writeAutomation`                                                                                                                                   |
| 7.13 (18) | `topology/`: `ParseHostIdentity` (`identity.go`), `CheckFile` (`names.go`), `ParseCluster`, `ReadHost`, `VSwitches` (`topology.go`), `validate` (`validation.go`); `project/`: `ReadSettings` (`project.go`), `kubernetesCA` (`clusteradd.go`), `LacksHostsPassword` (`hostspassword.go`), `planPassphrase` (`passphrase.go`), `checkEncrypted` (`secret.go`), `Declaration.parse` (`switch_refresh.go`); `secrets/`: `fileRecipients`, `readRules` (`recipients.go`), `OneDocument` (`secrets.go`); `trustroots/trustroots.go`: `Read`; `ansible/inventory.go`: `groupVars`; `hetzner/vswitch_sync.go`: `decodeOne` |
| 7.14 (14) | `entail/`: `writtenAddress`, `readOverlay` (`alloy.go`), `readDNSVars` (`domain.go`), `CheckRepoVars` (`entail.go`), `readTSIG` (`tsig.go`); `bootstrap/build.go`: `substitutions`; `platform/platform.go`: `readSource`; `upgrade/health.go`: `etcdHealthy`; `update/`: `readConfigs` (`alloy_config.go`), `readExistingSolvers` (`cluster_certificate_issuers.go`), `parseLegacySolvers` (`cluster_issuers.go`), `RepoBlock.Apply`, `holds` (`repo_block.go`), `checkYAML` (`state.go`)                                                                                                                            |

- **By kind:** 16 change nodes and encode, 10 cut text, 13 encode whole values, 36 decode bytes. `GitHubHostKeys.Apply` and `stateCertificateIssuers` do both of the first two, and `OIDCKubeconfig` both of the last two.
- **Of the 36 that decode,** 28 call `yaml.Unmarshal`, which reads the first document. `decodeOne`, `Declaration.parse`, `OneDocument` and `validate` refuse a second. `readSource`, `readExistingSolvers`, `checkYAML` and `etcdHealthy` read on. None sets `KnownFields`.
- **Added to `main` since,** and not in these totals: `running` in `upgrade/skew.go`. It reads the first document of what `talosctl` prints, and then reads on through the documents inside it. It goes with 7.14, both ways of reading. #1842 brought reads of its own (`cutEntries`, `keepsTheRest`), which 7.1 takes out.
- **Not counted, decoding a node they were given** (8): the hooks of `DNS`, `StateBackend`, `StateSettings` and `ageField`, and `adminKeys`, `parseACMEIssuer`, `ParseIngest`, `patchesAlloy`.
- **Not counted, YAML made from a template or a format string:** `project/` (`host.go`, `cluster.go`, `vswitch.go`, `kubernetes.go`, `starter.go`, `sops.go`), `component/component.go`, and two generated files of `update` (`RepoBlock.Apply`, `moveIngestVars`).
- **Not counted, outside the shipped CLI:** nine functions in `cli/genflows` and `cli/tests/updatejourney`.

**Met on the way, not on the list:** `kubernetesCA` puts the library's message into its own, and that can quote the first seven characters of a value in the plain Talos secrets bundle (run with a made-up bundle). Filed as [#1900](https://github.com/a-h-i/autark8s/issues/1900).

## Files a person edits

| File                                                                           | Written by                                                                                                                                                                                                           | How                                                                               | Saved                                                                           |
| ------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| `autark8s.yaml`                                                                | `admin add` and `remove` (`project/admin.go:162`, `:340`), `repo set` and `host-keys` (`project/repo.go:39`), `observability set` and `unset` (`project/ingest.go:195`), `cluster add` (`project/clusteradd.go:356`) | Nodes, then the encoder, through `editProject` (`project/admin.go:396`)           | In place (`yamledit/yamledit.go:33`)                                            |
| `topology/vswitches/*.yaml`                                                    | `hetzner vswitch sync` (`project/switch_refresh.go:250`, `:277`)                                                                                                                                                     | Nodes, then an encoder of its own                                                 | Checked for a change, moved aside, linked in (`project/switch_file.go:89`)      |
| The same                                                                       | `vswitch cluster add` and `remove` (#1842, `project/switch_clusters.go:44`, `:62`, `:123`, `:191`, `switch_keeps.go:15`, `:26`)                                                                                      | Nodes and the encoder; a removal cuts the lines from the text first, where it can | The same, after the schema check and one that no other value or comment is lost |
| The same                                                                       | `hetzner vswitch delete` (`hetzner/vswitch_sync.go:412`)                                                                                                                                                             | The file is removed once Robot confirms                                           | The same guard                                                                  |
| `topology/clusters/*.yaml`                                                     | `cluster signal add` and `remove` (`topology/signals_edit.go:23`)                                                                                                                                                    | Text by position                                                                  | In one step; follows links (`cli/autark8s/cmd/cluster/signal.go:180`)           |
| The same                                                                       | `host remove` (`hostremoval/edit.go:20`)                                                                                                                                                                             | Nodes, then the encoder, then read back                                           | In one step (`hostremoval/run.go:78`)                                           |
| `topology/hosts/*.yaml`                                                        | `host pull` (`project/hostpull.go:57`)                                                                                                                                                                               | Text: the `hardware` block replaced                                               | In place, after a read-back                                                     |
| A cluster's `kustomization.yaml`                                               | `cluster component add` (`project/component.go:112`), `cluster sync` (`entail/entail.go:282`, `entail/trust.go:54`, `entail/alloy.go:165`)                                                                           | Nodes, then the encoder (`kustomization/kustomization.go:39`, `:64`, `:125`)      | In place                                                                        |
| A cluster's Flux entry                                                         | `cluster component add` (`project/entry.go:16`)                                                                                                                                                                      | Nodes, then the encoder                                                           | In place                                                                        |
| Talos patches                                                                  | `cluster patch add` (`project/patch.go:46`)                                                                                                                                                                          | A new file, never an edit                                                         | Refuses one that exists                                                         |
| The shared settings' `kustomization.yaml`, and the image automation's settings | `update` (`update/repo_block.go:130`, `:157`); `cluster sync` and the others that plan derived files, the list only (`entail/alloy.go:436`)                                                                          | A new file, and an entry added by nodes                                           | In place                                                                        |

New files are written from templates and never over a file: `project/host.go:136`, used by `init`, `cluster add`, `host add` and `vswitch add`, and the starters of a component (`project/component.go:87`). They are iteration 2.

**What fails halfway** (the first two run, the others read):

- **`cluster add` can erase someone else's edit.** It keeps the project file's text before it starts, and puts that back on any error (`project/clusteradd.go:336`, `project/kept.go:43`). Another writer's `concurrent: 1`, saved before a step failed, was gone afterwards. The settings are read again after that copy (`project/admin.go:396`), so an edit in between is in the command's own output too, and a look at the output alone does not notice it (run by the reviewer). The maintainer accepted this as a limit on 2026-12-29 ([#1899](https://github.com/a-h-i/autark8s/issues/1899), closed; [why](yaml-writes.md#an-accepted-limit-the-undo-of-cluster-add)).
- **`cluster component add`** checks the layers, writes the starters, changes the layers, and only then edits the Flux entry (`project/component.go:79` to `:125`). With a `spec.components` that is not a list, it refused and left `configs/kustomization.yaml` changed.
- **`entail`** writes secrets and passwords, and then runs its edits on the disk one after another (`entail/entail.go:387` to `:421`).
- **`host pull`** reads the host's file again after it measured the server (`project/hostpull.go:38`), so an edit made in between is not noticed.

### The steps of `update`

| How                             | Steps                                                                                                                                                                                                                                                                                                          |
| ------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Nodes, then the encoder         | `update/state_default.go:34`, `certificate_issuers.go:49`, `repo_block.go:164` and `:196`, `generated_folder.go:75`, `left_behind.go:109` when its text edit can't; `kustomization` in `observability_ingest.go:264`, `:427`, `:431` and `cluster_certificate_issuers.go:150`, `:157`; `:241` and `:270` there |
| Text by position or by line     | `raise.go:46` with `collections.go` and `pins_yaml.go:25`, `yamlblock.go:72`, `cluster_resolvers.go:74`, `host_setting.go:49`, `left_behind.go:104`, `cluster_certificate_issuers.go:293`, `observability_ingest.go:447`                                                                                       |
| Three texts merged, or a rename | `merge.go:96`, `rename_text.go:44`                                                                                                                                                                                                                                                                             |
| A generated file, whole         | `repo_block.go:123`, `cluster_issuers.go:74`, `cluster_certificate_issuers.go:141` and `:145`, `generated_folder.go:164`, `observability_ingest.go:251`                                                                                                                                                        |

The line numbers of `cluster_certificate_issuers.go` are those of `0d2985d2`. `AddComment` in `left_behind.go` edits `mise.toml` only, so it is not here.

**Ten functions edit text by position:** `EditSignals`, `replaceHardware`, and eight in `update` ([the list](#every-place-outside-the-module)). #1842 adds its cut.

Not all of these are safe:

- **Two steps change a value they don't name** (run): `stateSignals` (`observability_ingest.go:435`) and `stateCertificateIssuers` (`cluster_certificate_issuers.go:248`) cut the line ends at the end of the file before they add their block. A text there written with `|+` and ending in three line ends came back with one. They check only that their own block is there. In a file with Windows line ends, the first adds lines with the other kind.
- **The pins are written from bytes read earlier,** with no look at the file (`pins.go:141` to `:167`). Both callers read right before they write (`snapshot.go:349`, `module_digest.go:15`), so the gap is short.

## Files a person does not edit

| File                                                                        | Written by                                                  | How                                                                                                                                            |
| --------------------------------------------------------------------------- | ----------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `generated/` of a cluster, and the files of the shared settings that say so | `cluster sync` (`entail/entail.go:407`)                     | The whole file, with a line that says not to edit it                                                                                           |
| `.sops.yaml`                                                                | `project/sops.go:87`                                        | A template, the whole file. A comment a person added is lost, and its header says not to edit it                                               |
| `*.sops.yaml`                                                               | `secrets/secrets.go:98`, `:135`; `secrets/recipients.go:78` | The `sops` program. The first stages its files and renames them once all are ready and none has changed; the second lets `sops` write in place |
| The inventory, the access files, the bootstrap manifests                    | `ansible/`, `access/`, `bootstrap/`                         | The whole file, outside the project's tracked files                                                                                            |

## What each way keeps and loses

| What                             | The encoder                                                                          | Text by position (`signal`, `host pull`) |
| -------------------------------- | ------------------------------------------------------------------------------------ | ---------------------------------------- |
| Comment beside or directly above | Kept. The spaces before it become one                                                | Kept                                     |
| Comment with a blank line below  | Kept, as part of the entry that follows. **Lost when that entry is removed**         | Kept                                     |
| Comment after an entry           | Kept with the entry before it, and lost with it, unless the command moves it         | Kept                                     |
| Comment beside an emptied key    | **The file no longer parses**                                                        | Kept                                     |
| Order of keys                    | Kept                                                                                 | Kept                                     |
| Blank lines                      | Lost, except around some comments                                                    | Kept                                     |
| Quotes                           | Kept. `"\u00e9"` becomes `"é"`                                                       | Kept                                     |
| Flow style                       | Kept, but `{ a: 1 }` becomes `{a: 1}`, and one over several lines is folded together | Kept                                     |
| Lists level with their key       | Indented                                                                             | Kept                                     |
| Folded text over several lines   | Joined into one line                                                                 | Kept                                     |
| A first `---`, Windows line ends | Lost                                                                                 | Kept                                     |
| `<<: *a`                         | Becomes `!!merge <<: *a`                                                             | Kept                                     |

Run on the YAML of `examples/reference`, the encoder changes 13 of 146 files with no edit at all. Counted by `git diff --numstat`, that is 34 lines added and 243 removed:

| File                 | Added | Removed | Lines before |
| -------------------- | ----- | ------- | ------------ |
| `production.yaml`    | 6     | 69      | 100          |
| `epyc-7502.yaml`     | 4     | 66      | 91           |
| `observability.yaml` | 4     | 47      | 74           |
| `ci.yaml`            | 4     | 36      | 66           |
| `ingress.yaml`       | 4     | 4       | 11           |
| Each of three hosts  | 3     | 3       | 29           |

Removed lines outnumber added ones because blank lines go, and maps over several lines are folded into one.

Seen by command (run):

- **`admin remove`,** with `admins: # on call` and one admin who has an SSH key only: it says `removed admins.ann`, and the file holds `{}` on a line of its own. The next command fails: `yaml: line 3: could not find expected ':'`.
- **`hetzner vswitch sync`,** with `subnets: # routes` and none at Robot: the same, with `[]`. Without that, a removed subnet takes a comment that stands apart above it.
- **`repo set`:** `SetRepo` has the same fault when it is given no host keys. No command was found that gives it none where the file has some.
- **`host remove`:** a removed VM takes a comment that stands apart above it. An emptied `hosts:` with a comment is caught by the read-back, and the command refuses.
- **`vswitch cluster add` and `remove` (#1842):** a change that would lose a comment or a value is refused, and so are mixed line ends. Blank lines and flow spacing still change in the whole file, because the encoder writes it.

**Removals differ on the comment directly above:** #1842, `kustomization.Remove`, `admin remove` and `host remove` take it. `observability unset` keeps it, and a test holds that. `cluster signal remove` keeps it too (run), and no test holds it: the comment then stands above the next entry, or at the end of the list.

**What `cluster signal` takes today** (run): any entry of a list in brackets over several lines, the last included; an empty `[]`, filled inside its brackets; a list with an alias in it, for adding another entry; Windows line ends, a lone CR, and text beyond ASCII. It also removes an anchored entry of a block list that nothing uses, and takes a file with U+2028 in it. It refuses a list that is an alias, an anchored entry that is in use, an anchored entry in brackets on one line, and an empty `telemetry:`. It adds to a list that has an anchor. It does not check the schema: a file with an unknown key at the top is edited.

## What #1842 takes and refuses

Run on `804d9e48`, with `ci` removed or `staging` added:

| The file                                                     | #1842                                                                                                           |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------- |
| `{ name: ingress, clusters: {} }`, adding                    | Taken, and stays in braces                                                                                      |
| `clusters: &group` with `ci` alone                           | Taken: `clusters: &group {}`                                                                                    |
| An anchor on the removed entry                               | Taken                                                                                                           |
| `obsolete: {x: 1, x: 2}` inside the removed entry            | Taken                                                                                                           |
| Two `addresses` in the removed entry                         | Refused when the file is read (run by the reviewer)                                                             |
| `obsolete: {x: 1, x: 2}` inside another entry                | Refused by the schema check: `invalid YAML near line 3`                                                         |
| UTF-16 with a byte order mark                                | Taken, and written as UTF-8                                                                                     |
| UTF-8 with a byte order mark                                 | Taken, and the mark is dropped                                                                                  |
| An explicit mapping key on the removed entry, `? production` | Taken, also in braces (the braces run by the reviewer). Refused once with a comment between the `?` and the key |
| Comments inside the entry                                    | Go. One below its last child stays                                                                              |
| `clusters: {ci: {addresses: []}} # group`                    | Taken, and the comment stays                                                                                    |
| Two clusters with a comment between them, in both orders     | Taken, with the same result                                                                                     |
| Mixed line ends                                              | Refused                                                                                                         |

A save without `Prepare` fails with `declaration was not prepared`.

**As merged** (`d5d3b9a2`), #1842 refuses a file that is not UTF-8 (`project/switch_keeps.go:17`), such as UTF-16. It deleted its own plan, so links to its scenarios name the commit.

## Where commands differ on links, and on stopping

- **Links:** `host remove` renames over the project's path, so a linked cluster file becomes a file of its own and the target keeps the old text (`hostremoval/run.go:73`; run by the reviewer). `cluster signal` follows the link and writes to its target (`cli/autark8s/cmd/cluster/signal.go:180`).
- **A stopped `update`** goes on with the later steps (`update/update.go:440`). `--continue` runs again only the steps with a `Continue` (`update/resume.go:179`): `ObservabilityIngest` and `HostsAddress`.
- **`RepoBlock` half done** (run): with a `resources` that is not a list, `writeAutomation` wrote `image-automation-vars.yaml` and failed (`update/repo_block.go:146` to `:157`). With the list corrected, a second run returned no change and no error, and the list still lacked the file.
- **Writes that are not YAML edits:** a three-way merge writes its conflict markers into the file (`update/merge.go:77`), and `RenameText` replaces text in all of it (`update/rename_text.go:38`).
- **`kustomization.go` serves both sides:** the ordinary commands, and `update/repo_block.go:157`, `observability_ingest.go:264`, `:427`, `:431` and `cluster_certificate_issuers.go:150`, `:157`.

## What a stricter save has to answer

No iteration changes how a file is saved. Whoever does, answers:

- **Is it still the file that was opened?** The same file and the same bytes, not one of the two, and its mode is read again.
- **Which file does a link lead to?** The path is resolved again before the save. A folder above the file can be swapped too.
- **What does a rename lose?** It splits off a second hard link, can replace a read-only file, loses the group, the access list and the extended attributes, and needs a folder that can be written.
- **Several files:** are all compared before the first is replaced, and each again right before its turn?
- **What stays undetected,** and is said: a write in the last moment, and one through a file that is held open.
- **When it also checks the schema:** can a repair hide a new fault? Counting faults without their place lets a new one stand in for one that was removed.

## What a check has to know

- **One read of a file is one document.** A plain `yaml.Unmarshal` returns the first and says nothing about the rest, so a lost second document goes unseen (run by the reviewer).
- **A key that is there twice** parses as nodes without an error, and fails only when it is decoded into a value (run).
- **A column counts characters:** the value in `é: {k: v}` is at column 4, and at byte 5 (run).
- **Lines:** the parser ends a line at a lone CR too, and `yamledit.LineStart` only at LF (`yamledit/yamledit.go:149`).
- **An anchor that changes, changes its aliases,** also those the edit did not name (run by the reviewer).
- **`topology.Validate` gives one error** for the file, with its faults as lines of one text (`topology/validation.go:74`). The tree of faults it reads has the place and the kind of each, and they are not handed on. The place holds the number in a list: `known_hosts: [1, okay]` and `[okay, 2]` give the same fault at `/0` and at `/1` (run).

## What the libraries can keep

Measured on 2026-12-29: each text read and written with no edit. The corpus is the [reviewer's](#the-spike-of-the-layer), and "ours" is the 1,428 YAML files of this repository. Versions are the newest the Go proxy gives, and `yaml.v3` 3.0.1 is the one `cli/go.mod` pins.

| Library                                        | Corpus: read | Identical | Ours: read | Identical |
| ---------------------------------------------- | ------------ | --------- | ---------- | --------- |
| `gopkg.in/yaml.v3` 3.0.1, ours                 | 2,187        | 47        | 1,428      | 916       |
| `go.yaml.in/yaml/v3` 3.0.6                     | 2,187        | 47        | 1,428      | 916       |
| `go.yaml.in/yaml/v4` 4.0.0                     | 2,187        | 47        | 1,428      | 817       |
| `goccy/go-yaml` 1.19.2, its tree               | 944          | 52        | 1,428      | 1,120     |
| `goccy/go-yaml` 1.19.2, its tokens joined      | 944          | 361       | 1,428      | 265       |
| `quietpelican42/yamlsplice`, commit `73d6f2ef` | 2,180        | 2,180     | 1,428      | 1,428     |
| `gitlab.com/phpboyscout/go/yamldoc` 0.10.3     | 987          | 987       | 1,428      | 1,428     |

- **The first four re-encode.** The source of `yaml.v3` says so, in the comment on `Node`: "will not have its original textual representation preserved". The README of v4: "does not promise byte-for-byte formatting preservation".
- **`yaml.v3` and v4 know where a node ends,** and keep it inside. v3 gives a node's first line and column only. In v4 the end marks are in `internal/libyaml`, and its `Node` has none.
- **`yamlsplice`** cuts text at each edit, on `yaml.v3`, and checks the result by its values, as #1913 did. Of 6,450 edits on the corpus 4,162 came out as wanted. Most of the others lose or move a comment, partly because its comment rules are not ours. It has three commits and no release.
- **`yamldoc`** has a parser of its own and the promise wanted here. On our files 61,752 of 61,987 edits came out as wanted, 182 were refused and 53 changed the blank lines. Its rules are nearly ours: a comment directly above an entry or beside it goes, one after a blank line stays. An emptied map is written on the line below its key.
  - **It refuses what `yaml.v3` takes,** 1,200 of the corpus's layouts, nearly all for `clusters: {` closed by a `}` at the column of `clusters`. Its page on limits says that this is not valid YAML, and that is right for 1.2.
  - **Its state** (GitLab, 2026-12-29): begun on 2026-07-19, no star or fork, one person and his bots as contributors, 35,808 lines of Go without tests, MIT.
- **Not compared further:** `vmware-labs/go-yaml-edit`, archived, needs a fork of `yaml.v3`. `palantir/pkg/yamlpatch` works on the nodes of `yaml.v3`. Two found by a web search, `malcolmston/yaml` and `elioetibr/golang-yaml-advanced`, were not run.
- **The model comes from elsewhere in Go:** `hclwrite`, of the HCL module in `cli/go.mod`, keeps comments and line breaks that are not changed, and lets nodes be read, made and put in, like a DOM (its `doc.go`).

## The spike of the layer

Throwaway code on `yaml.v3`: 475 lines that read, 672 that edit. It is not in the repository.

**The texts:** the 2,188 layouts of #1913's reviewer, his 480 and 96 later ones, every `.yaml` and `.yml` file of this repository, and the 402 cases of [yaml-test-suite](https://github.com/yaml/yaml-test-suite). In the corpus one layout is not YAML for `yaml.v3`.

**The edits:** in the reviewer's sets, `staging` added, `ci` removed, and `ci` and `prod` removed. In the other files each entry removed, each scalar set, and an entry added to each map and list.

**An edit is right when** the values are those of the old text with the edit made on them, all removed text was there before and all old text is there after an addition, the blank lines and line ends are the same, and at most one line that stays has changed. In the reviewer's sets each marked comment also has to stay with its owner or go with it.

| Texts           | Edits  | Right  | Refused: alias | Refused: other | Not right |
| --------------- | ------ | ------ | -------------- | -------------- | --------- |
| Corpus          | 6,450  | 6,440  | 8              | 2, UTF-16      | 0         |
| Later sets      | 1,472  | 1,472  | 0              | 0              | 0         |
| This repository | 61,987 | 61,854 | 124            | 0              | 9         |
| yaml-test-suite | 1,298  | 1,177  | 49             | 39             | 33        |

- **The nine in this repository are right after all.** The last entry of a map in a lock file goes and its key gets `{}`, with a blank line between the two, so two places change. The judge allows one.
- **Of the 33 in the test suite** 24 change a value or are no YAML: keys without `:`, keys over two lines, a line of tabs. Nine lose blank lines or spacing that the judge counts, inside a value that went or in `[      ]`. Two of the refusals are panics, on empty keys.
- **#1913 at `452f569e`,** on the reviewer's three sets: 7,346 of 7,922 right, 344 refused. Of the other 232, 32 leave text of a removed `|2` value behind as a comment, 124 leave a line of spaces, and 76 leave a comment beside an entry that is not its own.
- **Random reading:** 612,946 texts, made by changing those files at random, that `yaml.v3` reads. 612,347 came back identical and 599 were refused. None came back different.
- **Random editing:** five edits in a row on one file in memory, on files with either line end and with or without one at the end. 80,255 rows, all of them, came out with the wanted values, and with the same text as when the file was read again after each edit. 944 single edits in them were refused because a block text ends the file without a line end, and 220 for an alias.
- **What random editing found:** a new `|` text above a comment that is indented and stays takes the comment in as text. So the layer writes such text in quotes. An earlier run without that had 11 such results.
- **Not tried:** adopters' own files, setting comments, and the check in `Bytes`.

## The small fix that was tried

The comment of an emptied key moved to its value in `yamledit.Encode`. An emptied list and an emptied map then read back. The CLI's tests passed with it, but for two: one of `host remove` that expects the message of its own read-back, and one of the dashboards, which the copy did not hold. It is a candidate for [the backport](questions.md#4-does-v02-get-the-fix-of-admin-remove-in-a-patch).
