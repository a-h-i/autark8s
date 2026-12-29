# One way to write YAML

Status: draft

Iteration 7 of [the plan](design.md#the-iterations), for [#1834](https://github.com/a-h-i/autark8s/issues/1834). What the code does today, and what was tried, is in [yaml-writes-findings.md](yaml-writes-findings.md). What the maintainer decides is in [questions.md](questions.md), and this page is written as if each recommendation there were taken.

In short:

- **The shared package is the cause.** `yamledit` parses a file and writes the whole of it again. No Go YAML library we tried does that without changing lines nobody touched.
- **Four faults are fixed first,** each as a small change of its own. None waits for the module.
- **7.1 is the only part planned here:** the module, with `vswitch cluster add` and `remove` moved onto it. It shows on one file whether the way holds.
- **The other files come later.** This page lists what their plan has to answer, and gives them no order and no size.

## Faults to fix now

Each loses data or leaves a project half changed on `main` today. Paths are below `cli/internal/`. The maintainer decides whether they get issues.

### 1. An emptied list or map under a commented key

- **To see it:** an `autark8s.yaml` with `admins: # on call` and one admin, who has an SSH key and no age key. `admin remove` says `removed admins.ann`. The next command fails with `yaml: line 3: could not find expected ':'`.
- **Also:** `hetzner vswitch sync`, with `subnets: # routes` and no subnet left at Robot.
- **Why:** the encoder writes `{}` or `[]` at the start of the next line.
- **The fix:** `yamledit.Encode` puts the key's comment on the empty value first, and the save of `hetzner vswitch sync` uses `Encode`. This was tried and reads back.
- **Watch:** a read-back inside `Encode` changes a message of `host remove` that has a test. It belongs in `Edit`. #1842 changes the vSwitch's encoder too, so whichever is second takes the other in. v0.1.7 and v0.2.4 have the same code, so it may be worth a backport; the command was run on `main` only.

### 2. Two steps of `update` shorten a text at the end of a file

- **To see it:** a cluster file that ends in a text written with `|+` and three line ends. After `stateSignals` (`update/observability_ingest.go:447`) or `stateCertificateIssuers` (`update/cluster_certificate_issuers.go:173`) the text has one.
- **Why:** both cut every line end at the end of the file before they add their block, and check only that their own block is there.
- **The fix:** keep the end of the file as it is, and add a line end only where the last line has none. Then read both texts and compare every other value. Refuse if one changed.
- **Watch:** a text with no line end after it, where adding one changes the value. In a file with Windows line ends, the block has to use them too.

### 3. A failed `cluster add` erases someone else's edit

- **To see it:** another program saves `autark8s.yaml` while `cluster add` runs, and a later step fails. The file is put back as it was before the command, without that edit.
- **Why:** the undo (`project/kept.go:43`, called from `project/clusteradd.go:335`) writes the old text back whatever the file holds by then. It also removes a whole folder that was not there before, with anything someone put in it.
- **The fix:** remember what this command wrote. Put a file back, or remove it, only while it still holds that. Remove the files one by one, and a folder only when it is empty. Anything else stays, and the message names it.

### 4. `cluster component add` refuses after it has written

- **To see it:** a cluster's Flux entry whose `spec.components` is not a list, and `cluster component add` with `infra:image-automation`. It fails with `spec.components is not a list`, and `configs/kustomization.yaml` is changed.
- **Why:** the layers are checked first, the Flux entry is not (`project/component.go:79` to `:125`).
- **The fix:** make the new text of every layer and of the Flux entry before the first starter is written, with the encoder of today.

## The options for the module

| Option                                              | A person's file after an edit                                                                       | Costs                                                                                                                            |
| --------------------------------------------------- | --------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| **A. No module.** The faults above are fixed        | Reads back. Still loses blank lines and spacing, and each removal keeps its own rule                | Nothing more. The next command that removes an entry decides again which comments go                                             |
| **B. Node edits with one shared rule for comments** | Reformatted: the encoder alone changes the reference project's `ci.yaml` by +4 and -36 of its lines | Little new code. Prettier writes the file differently, so the churn can come back at each edit                                   |
| **C. Text edits by position** (recommended)         | Only the asked lines change                                                                         | More code than B, and some layouts are refused. A trial for every kind of file took 455 lines and left cases out; 7.1 needs less |
| **D. Another library**                              | `goccy/go-yaml` keeps blank lines, and still changes spacing and flow style                         | A second YAML parser that can read a file differently from the first, or a move of every reader                                  |

- **Why C over B:** B can't keep untouched lines, which is what the maintainer asked for, and the library says so itself.
- **What is not known:** how often an adopter's file would be refused. Two trials on the reference project show only that it can be done ([the trials](yaml-writes-findings.md#the-trials-of-text-edits)).
- **When to stop at B:** if 7.1 shows that real files are refused often, or that the text code grows past what it replaces.

## 7.1 The module, with the clusters of a vSwitch

After #1842, which brings the two commands. It needs none of iterations 1 to 6, and none of them needs it. The name check of #1835 reads the same opened bytes, whichever is first.

### What an adopter sees

- **`vswitch cluster add`** puts the new cluster after the others, and every other byte of the file stays: blank lines, spacing, quotes, line ends.
- **`vswitch cluster remove`** takes out the entry, with the comment beside it, inside it and directly above it. Every other byte stays.
- **Removing the last cluster** leaves `clusters: {}`, and the comment beside `clusters:` stays beside it. Adding the first one starts a block.
- **A layout it can't change** is refused, and the file is as it was. The message gives the file, the line and the reason. These two commands change nothing else, so an edit by hand does the whole job.
- **A cluster that is already there, or already gone,** writes nothing.
- **It refuses no layout that #1842 takes.** That includes clusters in braces, on one line or over several.

`hetzner vswitch sync` still reformats the same file when it saves. It stays on the encoder, with fault 1 fixed. Moving it brings in the list of subnets, the provider's ID and the checks before Robot, and none of that is needed to see whether the module holds.

### The interface

A sketch: the names are the builder's.

```go
d, err := ReadSwitch(root, name) // opens the file with the guard; everything is decided from these bytes
defer d.Close()

// Apply reads and writes no file: the text with the edits made, or an error and no text.
out, err := yamledit.Apply(d.original,
    yamledit.Remove("clusters", "ci"),
    yamledit.Insert(entry, "clusters", "staging"))

_, err = topology.Validate(rel, out) // as #1842 does

err = d.replace(out) // the guard's save, unchanged
```

- **A command says which entry, by its path of keys, and what it becomes.** It never sees a node or a line number.
- **`Apply` has two edits:** an entry put into a map, and an entry taken out of one. Lists, single values, several documents and a choice about comments come with the first command that needs them.
- **Open and Save are the guard's.** The guard in `project/switch_file.go` stays as it is, for the save and for the removal after a cancellation: one regular file, the same file and bytes, claimed by a rename, never installed over another. `yamledit` gets no save of its own until a second kind of file is moved.
- **`project` keeps** which edit a command makes, the check of the clusters named, and the released addresses.

### Two checks on every edit

One check can't do it: comparing values does not see a lost comment, and comparing bytes does not see that a value now means something else.

1. **It means what was asked.** The intended result is worked out from the old text's values, apart from the search for the place. The new text is read again and compared with it, to the end of the file: keys in order, each value with its type. A key that is there twice is an error in either text.
2. **It touched only what it said.** The edit names the byte ranges it replaces. All bytes outside them are the same before and after, and no range holds a comment or a key that is to stay.

**Refused before any byte is cut:**

- An alias or a merge on the path to the entry or in it, and an anchor there that something else uses. An anchor nobody uses goes with its entry.
- Line ends other than LF throughout or CRLF throughout, as #1842 does.
- A key on the path that is there twice, and a file of several documents.

**Places are byte offsets.** The parser counts a column in characters, so a column is turned into an offset on its own line. Otherwise an `é` before the entry moves the cut.

### What it takes out

About 230 of the 457 lines #1842 adds in two files:

- **`switch_clusters.go`:** the cut of lines and the search for an entry's lines, the removal and the insertion on nodes, and the restyling of an emptied map.
- **`switch_keeps.go`:** all of it. The two checks say the same for any file, and the check of line ends moves into `yamledit`.

The encoder of `hetzner vswitch sync` stays, and so do its node edits.

### How it is proven

- **A table of `Apply`:** a text, the edits, the exact text after.
  - A row for each thing an adopter sees above, and for an edit that changes nothing.
  - The first, a middle, the last and the only entry; two removed at once; entries in braces on one line and over several.
  - Comments beside, inside, directly above, with a blank line below, and after the last entry.
  - Text beyond ASCII before the entry, Windows line ends, no last line end, a text of several lines after the map.
- **A row for each refusal,** with its message.
- **A table for each of the two checks,** given wrong results on purpose: a lost comment, swapped keys, a text that became a number, a lost second document.
- **The guard's tests stay as they are:** `TestSwitchGuard`, `TestSwitchClaimCollision` and `TestSwitchChangedClaim`.
- **#1842's tests of the two commands stay.** Where an expected text changes, it is because a blank line, an indent or a line end now stays. A layout it refuses only for the encoder's sake may be taken instead.
- **No new stubs, tracked fixtures or live runs.** `Proven live: no`: it is text in, text out and one local file.

## Later parts

**Not planned in detail, and in no order.** Their order and size are decided once 7.1 is in use. Until then these files are reformatted as today, and an edit made at the same moment can be lost.

**Iteration 2 does not wait for them.** It prepares what `cluster add` writes with the encoder of today, behind a function from text to text: the settings with their new recipient, the starters, and the derived files, planned from the proposed project. Several edits of one file are put together. All of it is checked before the first secret, with a stand-in for the key, and again with the real one. A later part then changes only how the text is made.

### `autark8s.yaml`, and the settings `cluster add` prepares

`admin`, `repo`, `observability` and `cluster add` edit it as nodes. It is the file people comment most freely, and it needs edits of single values and of lists.

- **A plain save needs its limits said** (save-3). The file's mode can change between opening and saving, so it is read again. A link can be pointed elsewhere, so the path is resolved again, not only compared. A rename can replace a file that is read-only, and loses its group, its access list and its extended attributes. Each file is compared once more right before it is replaced. What stays undetected is said: a write in the last moment, and one through a file that is held open.
- **A repair may not let a new fault through** (repair-2). Counting faults without their place in a list lets a new one stand in for one that was removed: `known_hosts: [1, okay]` and `[okay, 2]` have the same count. Entries that survive are matched, and every new or changed one is checked in full. Some checks run only once the schema passes, so correcting one fault can bring out an older one.
- **A changed list keeps the comments of its entries.** `repo.known_hosts` is sorted, so a new line may go in the middle.

### Cluster and host files, with `cluster signal`

`cluster signal` and `host pull` edit text by hand, `host remove` uses the encoder.

- **Links differ by command today** (links-2). `host remove` replaces a linked cluster file with a file of its own. `cluster signal` writes to the target. One save that follows links would have `host remove` change another checkout, after it has already changed the state. Each command keeps what it does, or refuses a link before its first change.
- **Rules that are stricter than `cluster signal` take something away** (signal-2). It removes an anchored entry from a block list, and accepts a file with U+2028 or a lone CR in it.
- **`cluster signal` has no check of the schema today** (signal-2). A file with an unknown key passes. Adding that check is a choice of its own, and may belong to iteration 4.
- **`host pull` saves against the file it first read.** Today it reads it again after it measured the server.

### Kustomizations, the Flux entry and `entail`

`cluster component add`, `cluster sync`, `cluster signal` and `observability set` add and remove entries here. A Flux entry holds several documents.

- **`kustomization.go` is shared** (size-2). `update` calls the same `Add`, `Remove` and `Replace`. Whoever changes them first changes those steps too, or leaves them the old way behind an adapter.
- **Edits are prepared before passwords are written.** `entail` plans them today as functions that run on the disk afterwards.

### The steps of `update`

About half use the encoder, the others edit text by position.

- **A refusal can skip a migration for good** (resume-2). A stop moves on to the next step, and `--continue` runs again only the steps that say how: two do, `ObservabilityIngest` and `HostsAddress`. So a layout the person has corrected is not tried again.
- **A step may not be half done** (resume-2). `RepoBlock` creates a file and then adds it to a list. When the list is refused, a second run finds the file, says all is well, and the entry is missing. A step is prepared whole before its first write, and a test refuses a list, corrects it, continues, and finds the entry once.
- **Some writes can't pass the checks** (scope-2). A three-way merge writes conflict markers on purpose, and `RenameText` replaces text across a file. Either they are named as exceptions, or conflicts are handed over in another way. The plan also says whether its promise holds for a step or for the whole command.
- **The files are of old releases,** so today's schemas say nothing about them.

### Questions that wait with them

- **Which files are in,** and how much of `update`.
- **How strict the save is for the other files,** and what it does with a link. For vSwitch files it is settled: they keep their guard.
- **Which comments a removal takes elsewhere.** The commands differ today ([findings](yaml-writes-findings.md#what-each-way-keeps-and-loses)).

## Calls made without the maintainer

1. **Only 7.1 is planned in detail** (the lead, 2026-12-29). Two reviews found new faults in the far parts each time, before the first part had shown that the module works.
2. **`hetzner vswitch sync` stays on the encoder in 7.1,** so one file has two ways of writing for a while.
3. **It is iteration 7, though it may be built before the others.** Numbering again would break the references to 2 to 6.
4. **`yamledit` is changed, not replaced by a new package.** Most writers call it already.
5. **Secrets files are out.** `sops` writes them, and its own signature covers their values.

## Left to the builder

- The names, and whether edits are values or calls on an opened text.
- Whether the blank lines on both sides of a removed entry are joined. The table shows the choice.
