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

- **To see it:** an `autark8s.yaml` with a comment on its first line, then `admins: # on call`, and `ann` as the only admin, with an SSH key and no age key. `admin remove ann` says `removed admins.ann`. The next command that reads the file fails with `yaml: line 3: could not find expected ':'`.
- **Also:** the save of `hetzner vswitch sync`, for a file with `subnets: # routes` and at least one subnet, when Robot has none left. It was run without Robot, from the refresh on.
- **Why:** the encoder writes `{}` or `[]` at the start of the next line.
- **The fix:** `yamledit.Encode` puts the key's comment on the empty value first, and the save of `hetzner vswitch sync` uses `Encode`. This was tried and reads back.
- **Watch:** a read-back inside `Encode` changes a message of `host remove` that has a test. It belongs in `Edit`. #1842 changes the vSwitch's encoder too, so whichever is second takes the other in. v0.1.7 and v0.2.4 encode and save the same way, so it may be worth a backport; the command was run on `main` only.

### 2. Two steps of `update` shorten a text at the end of a file

- **To see it:** a cluster file that has no `telemetry` or no `certificates` yet, and ends in a text written with `|+` and three line ends. After `stateSignals` (`update/observability_ingest.go:447`) or `stateCertificateIssuers` (`update/cluster_certificate_issuers.go:173`) the text has one. The two functions were run, not a whole update of an old project. `stateSignals` was given `logs`, the other a self-signed issuer.
- **Why:** both cut every line end at the end of the file before they add their block, and check only that their own block is there.
- **The fix:** keep the end of the file as it is, and add a line end only where the last line has none. Then read both texts and compare every other value. Refuse if one changed.
- **Watch:** a text with no line end after it, where adding one changes the value. In a file with Windows line ends, the block has to use them too.
- **A refusal may not skip the step.** After a `Stop`, `--continue` runs again only the steps with a `Continue`, and the one for the certificates has none. So it is refused with a plain error, before the step's first write: `--continue` then runs the version's steps again. Or the step gets a `Continue`.

### 3. A failed `cluster add` erases someone else's edit

- **To see it:** another program saves `autark8s.yaml` after `cluster add` has taken its copy for the undo, right before its first write. Then a step fails. The file is put back as it was before the command, without that edit.
- **Why:** the undo (`project/kept.go:43`, called from `project/clusteradd.go:335`) writes the old text back whatever the file holds by then. It also removes a whole folder that was not there before, with anything someone put in it.
- **The fix** has two halves, and one alone is not enough:
  - **Put back what the write was made from.** `cluster add` reads `autark8s.yaml` again for its edit (`project/admin.go:396`), after the copy for the undo. An edit saved in between is then part of what the command writes, and putting the older copy back erases it. So each write keeps the exact text it was made from, and that is what the undo puts back. Right before the write the file is compared with it, and the command refuses when it changed.
  - **Undo only what is still ours.** Put a file back, or remove it, only while the path is still the file this command wrote, with that content. Remove the files one by one, and a folder only when it is empty. Anything else stays, and the message names it.
- **Its test:** an edit saved after the first copy and before the settings are read again, then a step that fails. The edit is still there, and the command's own change is not. A file that changes after the command wrote it is a case of its own.

### 4. `cluster component add` refuses after it has written

- **To see it:** a cluster whose Flux entry has a `spec.components` that is not a list, whose layers `controllers` and `configs` can take entries, and which does not list the image automation yet. Then `cluster component add` with `infra:image-automation`. It fails with `spec.components is not a list`, and `configs/kustomization.yaml` is changed.
- **Why:** the layers are checked first, the Flux entry is not (`project/component.go:79` to `:125`).
- **The fix:** make the new text of every layer and of the Flux entry before the first starter is written, with the encoder of today.

## The options for the module

| Option                                              | A person's file after an edit                                                                       | Costs                                                                                                                                             |
| --------------------------------------------------- | --------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| **A. No module.** The faults above are fixed        | Reads back. Still loses blank lines and spacing, and each removal keeps its own rule                | Nothing more. The next command that removes an entry decides again which comments go                                                              |
| **B. Node edits with one shared rule for comments** | Reformatted: the encoder alone changes the reference project's `ci.yaml` by +4 and -36 of its lines | Little new code. Prettier writes the file differently, so the churn can come back at each edit                                                    |
| **C. Text edits by position** (recommended)         | Only the asked lines change                                                                         | More code than B, and some layouts are refused. A trial for every kind of file took 455 lines and left cases out. How much 7.1 needs is not known |
| **D. Another library**                              | `goccy/go-yaml` keeps blank lines, and still changes spacing and flow style                         | A second YAML parser that can read a file differently from the first, or a move of every reader                                                   |

- **Why C over B:** B can't keep untouched lines, which is what the maintainer asked for, and the library says so itself.
- **What is not known:** how often an adopter's file would be refused. Two trials on the reference project show only that it can be done ([the trials](yaml-writes-findings.md#the-trials-of-text-edits)).
- **When to stop at B:** if 7.1 shows that real files are refused often, or that the text code grows past what it replaces.

## 7.1 The module, with the clusters of a vSwitch

After #1842, which brings the two commands. It needs none of iterations 1 to 6, and none of them needs it. The name check of #1835 reads the same opened bytes, whichever is first.

### What an adopter sees

- **`vswitch cluster add`** puts the new cluster after the others, and every other byte of the file stays: blank lines, spacing, quotes, line ends.
- **`vswitch cluster remove`** takes out the entry and [the comments it owns](#which-comments-go). Every other byte stays, blank lines too.
- **Removing the last cluster** leaves an empty map, `{}`, with whatever stood beside `clusters:`: its comment, or its anchor, as in `clusters: &group {}`.
- **Adding the first one** starts a block. Where the map around it is in braces, as in `{ name: ingress, clusters: {} }`, a block is not legal, and the entry goes inside the braces.
- **A layout it can't keep** is refused, and the file is as it was. The message gives the file, the line, the reason, and what to write or take out by hand. These two commands change nothing else, so that is the whole job.
- **A cluster that is already there, or already gone,** writes nothing. The layout and the schema are not looked at then.

**It takes every layout #1842 takes, but for these:**

| Refused by 7.1, taken by #1842                                                              | Why                                                                                                                                                                                                                                       |
| ------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A file that is not UTF-8, such as UTF-16                                                    | The edit counts and cuts bytes of UTF-8. #1842 takes such a file and turns it into UTF-8, so it does not keep it either                                                                                                                   |
| A cluster to remove whose entry has an explicit mapping key, `? ci`, in block or flow style | The parser gives the place of the key, and not of the `?`. Finding it takes a search of its own. We think it is rare, and have not checked adopters' files. Adding a cluster is not refused for such a key, nor is removing another entry |

`hetzner vswitch sync` still reformats the same file when it saves. It stays on the encoder, with fault 1 fixed. Moving it brings in the list of subnets, the provider's ID and the checks before Robot, and none of that is needed to see whether the module holds.

### Which comments go

7.1 follows what #1842 built. [Its scenario 4](../vswitch-cluster/iterations/1-add-and-remove-scenarios.md) says that only a comment beside or directly above a removed entry goes. **To make that clear:** a comment inside the entry goes too, because what it speaks of is gone.

| The comment is                                                                                              | It                                                                                                                 |
| ----------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| Beside the entry, or directly above it                                                                      | Goes                                                                                                               |
| Inside the entry, above something the entry holds                                                           | Goes                                                                                                               |
| Below the last thing the entry holds, also when indented like it, with a blank line or no entry after it    | Stays                                                                                                              |
| Between two entries, with no blank line before the next one                                                 | Belongs to the next one: goes when that is removed, also together with the first, and stays when only the first is |
| Above the entry with a blank line between                                                                   | Stays, with its blank line                                                                                         |
| On the map: beside `clusters:`, or after the closing brace, as in `clusters: {ci: {addresses: []}} # group` | Stays                                                                                                              |

- **Several clusters at once:** which comment belongs to which entry is decided on the text as it was, for all of them together. The order they are named in changes nothing.
- **Blank lines are never joined.** That would put a comment that stands apart directly above an entry, and the next removal would take it.
- **What remains:** a comment that stays below a removed entry can come to stand directly above the next one, when there was no blank line. A later command takes it with that one. #1842 does the same.

### The interface

A sketch: the names are the builder's. This is the removal; `add` differs in its checks and has no addresses to report.

```go
d, err := ReadSwitch(root, name) // opens the file with the guard; everything is decided from these bytes
if err != nil {
    return change, err
}
defer d.Close()

// The names are checked, and with nothing to remove the command ends here.
// Mixed line ends are refused.
// The addresses to report are read from the original, and refused when one can't be printed.

// Apply reads and writes no file: the text with the edits made, or an error and no text.
out, err := yamledit.Apply(d.original, yamledit.Remove("clusters", "ci"))
if err != nil {
    return change, err
}
if _, err := topology.Validate(rel, out); err != nil {
    return change, err
}
if err := d.Prepare(); err != nil {
    return change, err
}
return change, d.replace(out) // the bytes that were validated
```

- **A command says which entry, by its path of keys, and what it becomes.** It never sees a node or a line number.
- **`Apply` has two edits:** entries put into a map, and entries taken out of one. Lists, single values, several documents and a choice about comments come with the first command that needs them.
- **`project` keeps the whole guarded protocol,** in the order of the sketch. The guard in `project/switch_file.go` stays as it is, for the save and for the removal after a cancellation: one regular file, the same file and bytes, claimed by a rename, never installed over another. `yamledit` gets no save of its own until a second kind of file is moved.
- **`Prepare` is part of it.** Without it `replace` refuses with `declaration was not prepared`.
- **These two commands never call `d.write`.** It encodes the nodes that were read, which don't hold the edit.
- **What is refused first stays as in #1842.** For `add`, the whole request before anything counts as listed already. For `remove`, the names, then the line ends, then the addresses. So the line ends are looked at before `Apply` as well. A cluster named twice counts once in `remove`.

### Two checks on every edit

One check can't do it: comparing values does not see a lost comment, and comparing bytes does not see that a value now means something else.

1. **It means what was asked.** The intended result is worked out from the old text's values, apart from the search for the place. The new text is read again and compared with it, to the end of the file: keys in order, each value with its type.
2. **It touched only what it said.** The edit names the byte ranges it replaces. All bytes outside them are the same before and after, and no range holds a comment or a key that is to stay.

**Refused before any byte is cut,** for these two commands. A later command may need another list, `cluster signal` for one:

- **Line ends** other than LF throughout or CRLF throughout, as #1842 does.
- **Text that is not UTF-8.** A byte order mark of UTF-8 is kept.
- **A key that is there twice,** where it makes the entry unclear or would still be in the new text. A removed entry may hold one in a key the schema does not know, such as `obsolete: {x: 1, x: 2}`: `remove` is how that is repaired. Two `addresses` in one entry are refused when the file is read, as today.
- **A second document.** `ReadSwitch` refuses it, and an alias or a merge anywhere in the file, so `Apply` needs no rule for aliases here. An anchor is then used by nobody: it goes with its entry, and stays on a map that stays.

**Places are byte offsets.** The parser counts a column in characters, so a column is turned into an offset on its own line. Otherwise an `é` before the entry moves the cut.

### What it takes out

About 230 of the 457 lines #1842 adds in two files:

- **`switch_clusters.go`:** the cut of lines and the search for an entry's lines, the removal and the insertion on nodes, and the restyling of an emptied map.
- **`switch_keeps.go`:** all of it. The two checks say the same for any file, and the check of line ends moves into `yamledit`.

The encoder of `hetzner vswitch sync` stays, and so do its node edits. Until sync is moved, one file has two ways of being edited.

### How it is proven

- **A table of `Apply`:** a text, the edits, the exact text after.
  - The first, a middle, the last and the only entry; two removed at once; an edit that changes nothing.
  - Entries in braces on one line and over several, and the first cluster added inside `{ name: ingress, clusters: {} }`.
  - Every row of [the table of comments](#which-comments-go). The case of #1842 with a comment between two removed clusters, named in both orders.
  - An anchor on the map and one on the removed entry; a removed entry with a key it should not have and that holds a key twice, `obsolete: {x: 1, x: 2}`.
  - Text beyond ASCII before the entry, a byte order mark, Windows line ends, no last line end, a text of several lines after the map.
- **A row for each refusal,** with its message: mixed line ends, a lone CR, a Unicode line break, UTF-16, an explicit key on the removed entry in block and in flow style, a key twice in what stays, a second document.
- **A table for each of the two checks,** given wrong results on purpose: a lost comment, swapped keys, a text that became a number, a second document that should not be there.
- **The guard's tests stay as they are:** `TestSwitchGuard`, `TestSwitchClaimCollision` and `TestSwitchChangedClaim`.
- **#1842's tests of the two commands stay:** nothing to do, the order of the checks, the addresses.
  - Some call helpers that go away, such as `removeClusters`. Their cases and assertions move to the table of `Apply`.
  - Where an expected text changes, it is because a blank line, an indent or a line end now stays.
  - The message for a refused layout changes on purpose: it now has the line and what to write. A layout #1842 refuses only for the encoder's sake may be taken.
- **No new stubs, tracked fixtures or live runs.** `Proven live: no`: it is text in, text out and one local file.

## Later parts

**Not planned in detail, and in no order.** Their order and size are decided once 7.1 is in use. Until then these files are reformatted as today, and an edit made at the same moment can be lost.

**Iteration 2 does not wait for them.** It prepares what `cluster add` writes with the encoder of today, behind a function from text to text: the settings with their new recipient, the starters, and the derived files, planned from the proposed project. Several edits of one file are put together. All of it is checked before the first secret, with a stand-in for the key, and again with the real one. A later part then changes only how the text is made.

### `autark8s.yaml`, and the settings `cluster add` prepares

`admin`, `repo`, `observability` and `cluster add` edit it as nodes. It is the file people comment most freely, and it needs edits of single values and of lists.

- **A plain save needs its limits said** (save-3). Its plan answers:
  - **Is it still the file that was opened?** The same file and the same bytes, not one of the two. Its mode can have changed as well, so that is read again.
  - **Which file does a link lead to?** The path is resolved again before the save, not only compared. A folder above the file can be swapped too, and nothing holds the folders in place.
  - **What does a rename lose?** It splits a second hard link off, which keeps the old text. It can replace a read-only file. It loses the group, the access list and the extended attributes. It needs a folder that can be written.
  - **Several files:** are all compared before the first is replaced, and each once more right before its own turn?
  - **What stays undetected,** and is said: a write in the last moment, and one through a file that is held open.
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
- **The pins are written from bytes read earlier,** without a look at the file. The gap is short today.

### Questions that wait with them

- **Which files are in,** and how much of `update`.
- **How strict the save is for the other files,** and what it does with a link. For vSwitch files it is settled: they keep their guard.
- **Which comments a removal takes elsewhere.** The commands differ today ([findings](yaml-writes-findings.md#what-each-way-keeps-and-loses)).

## Calls made without the maintainer

1. **Only 7.1 is planned in detail** (the lead, 2026-12-29). Two reviews found new faults in the far parts each time, before the first part had shown that the module works.
2. **`hetzner vswitch sync` stays on the encoder in 7.1,** so one file has two ways of writing for a while.
3. **7.1 may refuse two layouts #1842 takes** ([the table](#what-an-adopter-sees)). We know of nobody who needs them, and have not asked.
4. **It is iteration 7, though it may be built before the others.** Numbering again would break the references to 2 to 6.
5. **`yamledit` is changed, not replaced by a new package.** Most writers call it already.
6. **Secrets files are out.** `sops` writes them, and its own signature covers their values.

## Left to the builder

The names, and whether edits are values or calls on an opened text.
