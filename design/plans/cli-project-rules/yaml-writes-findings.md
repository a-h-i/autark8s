# One way to write YAML: findings

What [yaml-writes.md](yaml-writes.md) rests on, read from `main` at `3f04c46d` and from #1842 at `b8c7877d`. Paths are below `cli/internal/`. Losses marked "run" were seen with a throwaway test or the built CLI, outside the repository.

In short: six ways to write, and the most used one, the library's encoder, changes lines nobody touched. The library can't be told otherwise.

## Files a person edits

| File                             | Written by                                                                                                                                                                                                           | How                                                                          | Saved                                                                      |
| -------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| `autark8s.yaml`                  | `admin add` and `remove` (`project/admin.go:162`, `:340`), `repo set` and `host-keys` (`project/repo.go:39`), `observability set` and `unset` (`project/ingest.go:195`), `cluster add` (`project/clusteradd.go:356`) | Nodes, then the encoder, through `editProject` (`project/admin.go:396`)      | In place (`yamledit/yamledit.go:33`)                                       |
| `topology/vswitches/*.yaml`      | `hetzner vswitch sync` (`project/switch_refresh.go:192`, `:271`)                                                                                                                                                     | Nodes, then an encoder of its own                                            | Checked for a change, moved aside, linked in (`project/switch_file.go:89`) |
| The same                         | `vswitch cluster add` and `remove` (#1842, `project/switch_clusters.go`)                                                                                                                                             | Lines cut from the text, then nodes and the encoder                          | The same, after the schema check                                           |
| `topology/clusters/*.yaml`       | `cluster signal add` and `remove` (`topology/signals_edit.go:23`)                                                                                                                                                    | Text by position                                                             | In one step; follows links (`cmd/cluster/signal.go:184`)                   |
| The same                         | `host remove` (`hostremoval/edit.go:20`)                                                                                                                                                                             | Nodes, then the encoder, then read back                                      | In one step (`hostremoval/run.go:73`)                                      |
| `topology/hosts/*.yaml`          | `host pull` (`project/hostpull.go:57`)                                                                                                                                                                               | Text: the `hardware` block replaced                                          | In place, after a read-back                                                |
| A cluster's `kustomization.yaml` | `cluster component add` (`project/component.go:112`), `cluster sync` (`entail/entail.go:282`, `entail/trust.go:54`, `entail/alloy.go:165`, `:436`)                                                                   | Nodes, then the encoder (`kustomization/kustomization.go:39`, `:64`, `:125`) | In place                                                                   |
| A cluster's Flux entry           | `cluster component add` (`project/entry.go:16`)                                                                                                                                                                      | Nodes, then the encoder                                                      | In place                                                                   |
| Talos patches                    | `cluster patch add` (`project/patch.go:46`)                                                                                                                                                                          | A new file, never an edit                                                    | Refuses one that exists                                                    |

New files are written from templates and never over a file: `project/host.go:136`, used by `init`, `cluster add`, `host add` and `vswitch add`. They are iteration 2.

### The steps of `update`

| How                             | Steps                                                                                                                                                                                                                                                                         |
| ------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Nodes, then the encoder         | `update/state_default.go:34`, `certificate_issuers.go:49`, `repo_block.go:164` and `:196`, `generated_folder.go:75`, `left_behind.go:109` when its text edit can't; `kustomization` in `observability_ingest.go:264`, `:427`, `:431` and `cluster_certificate_issuers.go:138` |
| Text by position or by line     | `raise.go:46` with `collections.go` and `pins_yaml.go:25`, `yamlblock.go:72`, `cluster_resolvers.go:74`, `host_setting.go:49`, `left_behind.go:81` and `:104`, `cluster_certificate_issuers.go:173`                                                                           |
| Three texts merged, or a rename | `merge.go:96`, `rename_text.go:44`                                                                                                                                                                                                                                            |

**Nine places edit text by position or by line today:** `cluster signal`, `host pull`, #1842's cut, and six in `update` (the pins and collections count as one, `left_behind.go` as one).

## Files a person does not edit

| File                                                     | Written by                                        | How                                                                                              |
| -------------------------------------------------------- | ------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| `generated/` of a cluster, and the shared settings       | `cluster sync` (`entail/entail.go:426`)           | The whole file, with a line that says not to edit it                                             |
| `.sops.yaml`                                             | `project/sops.go:78`                              | A template, the whole file. A comment a person added is lost, and its header says not to edit it |
| `*.sops.yaml`                                            | `secrets/secrets.go:197`, `secrets/recipients.go` | The `sops` program                                                                               |
| The inventory, the access files, the bootstrap manifests | `ansible/`, `access/`, `bootstrap/`               | The whole file, outside the project's tracked files                                              |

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

Run on the YAML of `examples/reference`, the encoder changes 13 of 146 files with no edit at all, and 243 of their lines. All eight topology files are among them: 36 of 67 lines of `ci.yaml`, 69 of 101 of `production.yaml`, 4 of 12 of `ingress.yaml`.

Seen by command (run):

- **`admin remove`,** with `admins: # on call` and one admin who has an SSH key only: it says `removed admins.ann`, and the file holds `{}` on a line of its own. The next command fails: `yaml: line 3: could not find expected ':'`.
- **`hetzner vswitch sync`,** with `subnets: # routes` and none at Robot: the same, with `[]`. Without that, a removed subnet takes a comment that stands apart above it.
- **`repo set`:** `SetRepo` has the same fault when it is given no host keys. No command was found that gives it none where the file has some.
- **`host remove`:** a removed VM takes a comment that stands apart above it. An emptied `hosts:` with a comment is caught by the read-back, and the command refuses.
- **`vswitch cluster remove` (#1842):** it keeps the comments, and an emptied map reads back. Blank lines and flow spacing still change in the whole file, because the encoder writes it after the cut.

## What the libraries can keep

| Library                        | Blank lines | Spacing in flow style | An emptied commented key                         | Source                                                                                                                 |
| ------------------------------ | ----------- | --------------------- | ------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------- |
| `gopkg.in/yaml.v3` 3.0.1, ours | Lost        | Lost                  | Broken                                           | Installed source, `yaml.go`, the comment on `Node`: "will not have its original textual representation preserved"; run |
| `go.yaml.in/yaml/v3` 3.0.6     | Lost        | Lost                  | Broken                                           | Run                                                                                                                    |
| `go.yaml.in/yaml/v4` 4.0.0     | Lost        | Lost                  | Broken                                           | Its README: "does not promise byte-for-byte formatting preservation"; run                                              |
| `goccy/go-yaml` 1.19.2         | Kept        | Lost                  | Reads back: `[]` goes on the next line, indented | Run on its syntax tree. Its README calls the tree reversible, which did not hold for spacing                           |

For all four, one text was read and written back with no edit, and none came back the same.

`yaml.v3` gives each node the line and column it **starts** at, and no end. A text edit has to find the end itself: by indent for a block, and by reading to the closing bracket or quote otherwise.

## The trial of text edits

A throwaway editor of 455 lines, with `set`, `remove` and `add`, a read-back of every result, and no dependency beyond `yaml.v3`. It was run on each entry of each single-document file of `examples/reference` whose kind the CLI edits: the settings, the topology files and the kustomizations, 50 files.

| Edit   | Made | Refused |
| ------ | ---- | ------- |
| Remove | 1073 | 52      |
| Set    | 798  | 6       |
| Add    | 354  | 17      |

- **No edit changed more than one line that was there.** A removal leaves out the lines of its entry, and changes one more only when it empties the list.
- **The refusals:** most are the first key of a map inside a list, such as `path` of a patch. No command removes one. The rest are text over several lines, and adding to such a map or to an empty list inside brackets.
- **By hand** it was tried on an emptied commented key, comments that stand apart, Windows line ends, a missing last line end, and lists in brackets on one line and over several. The last entry of one over several lines was refused.
- **Not tried:** files of several documents, which it refuses and a Flux entry is one of; anchors and aliases beyond refusing them, tabs, and adopters' own files. The figures are from our own layout, which is kinder than theirs may be.

The small fix was tried too: the comment of an emptied key moved to its value in `yamledit.Encode`. An emptied list and an emptied map then read back. The CLI's tests passed with it, but for two: one of `host remove` that expects the message of its own read-back, and one of the dashboards, which the copy did not hold.
