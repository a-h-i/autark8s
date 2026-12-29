# One way to write YAML

Status: draft

Iteration 7 of [the plan](design.md#the-iterations), for [#1834](https://github.com/a-h-i/autark8s/issues/1834). What the code does today, and what was tried, is in [yaml-writes-findings.md](yaml-writes-findings.md). What the maintainer decides is in [questions.md](questions.md), and this page is written as if each recommendation there were taken.

In short:

- **The module is there already, and it is the cause.** `yamledit` parses a file and writes the whole of it again. No Go YAML library we tried does that without changing lines nobody touched.
- **Recommended:** `yamledit` changes only the bytes of the entry a command names, and refuses a layout it can't change that way. Ten places in the CLI edit text by hand already.
- **First, a fix of its own.** `admin remove` can leave an `autark8s.yaml` that no command can read. That does not wait for the module.
- **Then five pull requests.** Three come before iteration 2: a command has to know every text it will write before it writes the first.

## Goals

- A command that changes a file a person edits changes the lines it was asked to change, and no others.
- What is written reads back as the change that was asked for. Otherwise nothing is written.
- A command that changes several files, or a server too, finds a layout it can't change before its first change.
- An edit made by someone else while the command ran is kept wherever it can be detected. [What can't be](#the-save) is said.
- A new command that edits a file needs no code of its own for text, comments or saving.

## The options

| Option                                                             | A person's file after an edit                                                                       | Costs                                                                                                                                                       |
| ------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **A. Two fixes, no module.** Settle the comment before the encoder | Reads back. Still loses blank lines and spacing, and each removal keeps its own rule                | About 15 lines. The next command that removes an entry decides again which comments go                                                                      |
| **B. Node edits with one shared save**                             | Reformatted: the encoder alone changes the reference project's `ci.yaml` by +4 and -36 of its lines | Little new code, and one rule for comments is possible. Prettier writes the file differently, so the churn can come back at each edit                       |
| **C. Text edits by position** (recommended)                        | Only the asked lines change                                                                         | More than the 450 lines of the trial, which left cases out. Some layouts are refused. It replaces the 247 lines of the signal edit and about 230 of #1842's |
| **D. Another library**                                             | `goccy/go-yaml` keeps blank lines, and still changes spacing and flow style                         | A second YAML parser that can read a file differently from the first, or a move of every reader                                                             |

- **Why C over B:** B can't keep untouched lines, which is what the maintainer asked for, and the library says so itself.
- **How sure that is:** a throwaway editor did it on the reference project, and an independent one agreed on a narrower set ([the trials](yaml-writes-findings.md#the-trials-of-text-edits)). That shows it can be done. It does not say how often an adopter's file would be refused.
- **When A is the better choice:** if a first edit may reformat a file, and no more commands that edit a person's file are coming.
- **When B is:** if the churn is accepted, and real files turn out to be refused often.

## The interface

A sketch: the names are the builder's. The file is opened first, and everything the command decides comes from the text that was read then.

```go
file, err := yamledit.Open(path) // file.Raw is what was read, and what the command decides from

// Apply reads and writes no file: the text with the edits made, or an error and no text.
out, err := yamledit.Apply(file.Raw,
    yamledit.Set("ssh-ed25519 ...", "admins", "ann", "ssh_key"),
    yamledit.Remove("clusters", "ci"),
    yamledit.Append(entry, "resources"))

err = check(file.Raw, out) // the caller's: does the change break the file's schema?

err = file.Save(out) // refuses when the file is no longer file.Raw
```

A command says **which entry, by its path of keys, and what it becomes**. It never sees a node or a line number. 7.1 brings only what the vSwitch file needs. Ordered insertion, the choice of a document and entries found by their content come with the first writer that needs them.

### What an edit guarantees

- **Outside the entry,** every byte stays: comments, order, quotes, blank lines and line ends.
- **A removal** takes what is beside and inside the entry. What happens to the comment directly above is said by the caller, because it depends on what is removed ([question 3](questions.md#3-which-comments-does-a-removal-take)). A comment with a blank line below it always stays.
- **A heading directly above the first entry** can't be told from that entry's own comment, so it goes where that comment goes. A blank line below it makes it a heading.
- **A list is never replaced whole.** A new version of a list, as for `repo.known_hosts` or `subnets`, is made of removals, insertions and moves. An entry that stays keeps its comments, and one that moves takes them along.
- **An emptied list or map** becomes `[]` or `{}` on the line of its key, before the comment there. A caller can have the key go too, as for a kustomization's list today.
- **A new entry** follows its neighbours: their indent, and brackets where the list is written with them. In an empty one, the caller says which: `cluster signal` fills the brackets, the others start a block.

### Two checks on every edit

One check can't do it: comparing values does not see a lost comment, and comparing bytes does not see that an alias now means something else.

1. **It means what was asked.** The intended result is worked out from the old text's values, not from the tree that was used to find the place. The new text is read again and compared with it: every document up to the end of the file, in order; keys in order; each value with its type. A key that is there twice is an error in either text.
2. **It touched only what it said.** The edit names the byte ranges it replaces. All bytes outside them are the same before and after, and no range holds a comment or a key that is to stay.

**Refused before any byte is cut:**

- An alias or a merge on the path to the entry or in place of it, and an anchor in the entry, because something else may read it. An alias elsewhere in the file is left alone.
- Line ends other than LF throughout or CRLF throughout. A lone CR, a mix, and the Unicode line breaks are refused, as #1842 does.
- A key on the path that is there twice.

**Places are byte offsets.** The parser counts a column in characters, so a column is turned into an offset on its own line. Otherwise an `é` before the entry moves the cut.

### What a refusal says

The file, the line, why, and a layout that works, as `cluster signal` does today: ``write it as `telemetry: {signals: [metrics, logs]}` ``. The adopter lays that entry out so and runs the command again, which then does the whole job. A hand edit alone would not do for a command that also changes a server or a secret.

- **Commands with side effects find it out first.** `hetzner vswitch sync` tries the edit with a stand-in ID before it asks Robot for anything that changes something, `cluster add` with a stand-in key before it makes a secret, `host remove` before it touches a state. The real value is checked again when it is there.
- **When the file changed after the side effect,** the save refuses and nothing can be run again blindly. The message gives the value and the key to put in by hand, as the sync does today for a Robot ID.

### The check of the file's schema

`topology.Validate` gives one error for the whole file, with its faults as lines of text ([validation.go:74](https://github.com/a-h-i/autark8s/blob/3f04c46d/cli/internal/topology/validation.go#L74)). It can't say which are new, and "it failed before as well" would let a new fault through. So:

- **`topology` gives the faults as data:** the place, the kind and the property, from the tree it already walks for its message. A place in a list is given without its number, because a removal moves the numbers. This is the part of iteration 4's findings that 7.2 and 7.3 need, brought forward. References and conflicts stay there.
- **`project` compares:** a fault the new text has more often than the old refuses the edit, and only that fault is named. The old ones are left, and mentioned.
- **The case, in one test with one faulty file:** `autark8s.yaml` with a misspelt section. `repo set` to a good URL is written. An edit that puts a number where the schema wants a string is refused, and the message names that alone. 7.3 has the same case for `host remove` and `host pull`, on a file with a misspelt `region`.
- **`cluster signal` and `vswitch cluster`** are no repairs. They go on asking for a file without faults.
- A kustomization and a Flux entry have no schema of ours. The two checks are all they get.

## The save

**Two questions, answered apart:** which file is it, and what if it changed.

| File             | Which file                                                                                                                                                                                                    | If it changed                                                                                                                                                                                                          |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| vSwitch files    | As today: a regular file with one name. A symbolic link and a second hard link are refused                                                                                                                    | As today, for the save **and** the removal after a cancellation: the same file and bytes, claimed by a rename, looked at again, installed without overwriting. A collision puts it back, or says where the original is |
| Every other file | A symbolic link is followed once, when the file is opened. The save goes to that target, and refuses if the link leads elsewhere by then. The target is a regular file. A second hard link keeps the old text | The same file and bytes as when it was opened, compared right before a rename puts the new text there                                                                                                                  |

- **Why the vSwitch keeps more:** its commands wait for Robot between reading and saving, and one of them deletes the file. A link would let it change or delete a file nobody named.
- **Shared mechanics:** both live in `yamledit`: opening, comparing, staging beside the file, and putting it in place. The claim is today's code moved, with its tests.
- **What the plain save can't detect:** a save by someone else between the comparison and the rename, and a program that holds the old file open and writes to it afterwards. Those writes are lost. The claim closes the first, and not the second. Neither notices that a folder above the file was swapped.
- **What an adopter can notice:** most writers write in place today. A rename needs a folder that can be written. It keeps the permission bits, and not another owner or an access list.

### Several files

**All texts are made and checked before the first is written,** and all files are compared before the first is replaced. `secrets` does this already with its staged files ([secrets.go:90](https://github.com/a-h-i/autark8s/blob/3f04c46d/cli/internal/secrets/secrets.go#L90)). A failure while writing can still leave some files changed: the message lists them.

**Undoing touches only what is still ours.** `cluster add` puts the whole project file back on any error, so it erases an edit that made its own save refuse. This is so today. It has to keep the text it wrote, put back a file only while it still holds that, remove only files it made and that are unchanged, and otherwise leave the file and name it.

## Who owns it

| Owner           | Owns                                                                                                                 | Gives up                                                                 |
| --------------- | -------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `yamledit`      | How a file is changed: finding the entry, the text, the two checks, the save in both strengths                       | The encoder for files that exist, and handing nodes to callers to change |
| `project`       | Which edit a command makes to a file a person states, which comment goes with it, and whether a new fault refuses it | Its own save of vSwitch files, its own cut of lines                      |
| `topology`      | The schemas, and their faults as data                                                                                | `EditSignals`                                                            |
| `kustomization` | What an entry of a kustomization is, and when two are the same                                                       | Moving comments                                                          |

This keeps [the owners](design.md#the-owners). The mechanics can't sit in `project`, because `kustomization` needs them too, and `project` imports it.

## The fix that comes first

**An emptied list or map under a commented key,** as a `fix` on `main`. The encoder writes `[]` or `{}` at the start of the next line, and the file no longer parses.

- It hits `admin remove` on the only admin, when that admin has no age key: the command says it worked, and the next one can't read `autark8s.yaml`. The same code is in v0.1.7 and v0.2.4, so it is a candidate for a backport. The command was run on `main` only.
- It hits `hetzner vswitch sync`, as #1834 says.
- **The fix:** put the key's comment on the empty value before encoding, in `yamledit.Encode`, and have the vSwitch save use `Encode`. This was tried and works. It needs neither #1835 nor #1842. #1842 moves the vSwitch's encoder, so whichever is second takes that in.
- **Watch:** a read-back inside `Encode` changes the message of `host remove`, which has a test. It belongs in `Edit`.

`host remove` also loses comments that stand apart above a removed VM. 7.3 mends that.

## The pull requests

Each ships alone, and takes the code it replaces with it. They are built in the order 7.1, 7.2, 7.4a, then 7.3 and 7.4b.

1. **7.1 The module, with the vSwitch file.**
   - **Outcome:** `hetzner vswitch sync` and `vswitch cluster add` and `remove` change only their own lines.
   - **Holds:** `Apply` with its two checks, `Open`, and the guarded save and removal, moved. It removes the encoder from that file, and the line cutting and the comment check of #1842.
   - **Watch:** the tests of the guard, the collision and the changed claim stay as they are. The name check of #1835 reads the bytes that were opened.
2. **7.2 `autark8s.yaml`.**
   - **Outcome:** `admin add` and `remove`, `repo set`, `repo host-keys`, `observability set` and `unset`, and `cluster add` keep the file as its owner wrote it. A failed `cluster add` no longer erases someone else's edit.
   - **Holds:** the settings' edits as functions from text to text; the plain save; the faults as data, and their comparison; the undo that touches only its own.
   - **Watch:** a new line of `repo.known_hosts` may go in the middle, because the list is sorted. A stale save goes through the undo in one test.
3. **7.3 Cluster and host files.**
   - **Outcome:** `host remove` keeps the comments of what stays. `cluster signal` keeps the layouts it takes, lists in brackets over several lines included.
   - **Holds:** the signal edit and the edit of `host remove`, both moved into `project`. `host pull` keeps its own block, and takes the checks and the save: it reads the file again after it measured the server, and has to save against the one it started from. It removes `signals_edit.go`, and takes the edit of `host remove` out of iteration 5. The signal plan stays there.
   - **Watch:** the tests of the signal edit pass unchanged. The one thing it gives up is a file with a lone CR or mixed line ends.
4. **7.4 Kustomizations, Flux entries and `update`,** in two parts that share nothing but the module:
   - **7.4a The ordinary commands.**
     - **Outcome:** `cluster component add`, `cluster sync`, `cluster signal`, `observability set` and `cluster add` either make every change or, for a layout they can't change, none. Blank lines and spacing stay.
     - **Holds:** `kustomization` and `addFluxComponents` as text to text. The plan of `entail` holds the new texts, where today it holds edits that run on the disk after the passwords are written.
     - **Watch:** a Flux entry holds several YAML documents, so an edit says which.
   - **7.4b The steps of `update`.**
     - **Outcome:** an update keeps the lines and the values it was not asked to change.
     - **Holds:** the steps that use the encoder, and the two that add a block at the end of a cluster's file, go through `Apply`. Those two can shorten a text above the block today. The other edits by position keep their code, and take the two checks and the plain save, the pins included. `yamledit.Edit` goes, and `Encode` serves new text only.
     - **Watch:** the files are of old releases, so today's schemas say nothing about them. The first check does. A layout a step can't change stops the update as a conflict does: the person edits, and continues.

### Where they go in the order

**The fix, 1, 7.1, 7.2, 7.4a, then 2 and 3.** 7.3 comes before iteration 5, and 7.4b any time after 7.1.

- **7.2 before 2.** Iteration 2 checks every byte before the first write or secret, and `cluster add` edits `autark8s.yaml` on disk halfway through ([clusteradd.go:356](https://github.com/a-h-i/autark8s/blob/3f04c46d/cli/internal/project/clusteradd.go#L356)). It needs that edit as text in memory.
- **7.4a before 2, too.** `cluster add` plans derived files that can include an edit of a kustomization, and iteration 2 has to know them before the secrets. `cluster component add` creates its starter files and changes the layers before it finds out that the Flux entry can't be changed ([component.go:114](https://github.com/a-h-i/autark8s/blob/3f04c46d/cli/internal/project/component.go#L114)).
  - **The alternative:** make only the old encoder's edits work in memory now, and the layout later. It is smaller, and it is written twice.
- **7.3 and 7.4b don't hold up 2 to 4.** Nothing there needs them.
- **7.1 first,** because one file with the strictest save shows whether the interface holds.

## How it is proven

- **A table of `Apply`:** a text, the edits, the exact text after. A row for each guarantee, for an edit that changes nothing, and for each refusal: an alias, an anchor, a merge, a key twice, a lone CR and mixed line ends. Rows with text beyond ASCII, a second document, a block of text at the end of the file, and no last line end.
- **A table for each of the two checks,** given wrong results on purpose: a lost comment, a lost second document, swapped keys, a text that became a number, an alias that changed its meaning.
- **The faults compared:** the repair and the new fault on the same file, as above.
- **Files in a temporary folder,** because that is what is tested: the plain save on a file that was edited, replaced or linked elsewhere; the guard's tests as they are; the undo after a stale save; and a command whose last file has a layout that is refused, with the first left untouched.
- **Each writer** keeps the tests of its command. Where an expected text changes, it is because a line now stays.
- **No new stubs, tracked fixtures or live runs.** `Proven live: no`: it is text in, text out and local files.

## Calls made without the maintainer

1. **It is iteration 7 though part is built early.** Numbering again would break the references to 2 to 6 in the issue, the decisions and the scenarios.
2. **`yamledit` is changed, not replaced by a new package.** Most writers call it already.
3. **The other edits by position in `update` are not rewritten, only checked.** The two checks and the save are what protects a file. Rewriting them would show an adopter nothing more.
4. **Secrets files are out.** `sops` writes them, and its own signature covers their values.
5. **7.4 is cut in two (the lead's review, 2026-12-29).** What an ordinary command does and what an old project meets at an update fail in different ways, and are reviewed apart.

## Left to the builder

- The names, and whether edits are values or calls on an open file.
- How an entry of a list is named: by its value, or by what its owner says makes two the same. No language of selectors.
- Whether the blank lines on both sides of a removed entry are joined.
