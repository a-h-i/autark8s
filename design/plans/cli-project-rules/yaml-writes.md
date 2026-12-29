# One way to write YAML

Status: draft

Iteration 7 of [the plan](design.md#the-iterations), for [#1834](https://github.com/a-h-i/autark8s/issues/1834). What the code does today, and what was tried, is in [yaml-writes-findings.md](yaml-writes-findings.md). What the maintainer decides is in [questions.md](questions.md).

In short:

- **The module is there already, and it is the cause.** `yamledit` parses a file and writes the whole of it again. No Go YAML library we tried can do that without changing lines nobody touched.
- **Recommended:** `yamledit` changes only the bytes of the entry a command names, and refuses a layout it can't change that way. Nine places in the CLI edit text by hand already.
- **First, a fix of its own.** `admin remove` can leave an `autark8s.yaml` that no command reads. That does not wait for the module.
- **Then four pull requests.** The first two come before iteration 2, the others when they fit.

## Goals

- A command that changes a file a person edits changes the lines it was asked to change, and no others.
- What is written always reads back, as the change that was asked for. Otherwise nothing is written.
- An edit made by someone else while the command ran is never overwritten.
- A new command that edits a file needs no code of its own for text, comments or saving.

## The options

| Option                                                             | A person's file after an edit                                                          | Costs                                                                                                                       |
| ------------------------------------------------------------------ | -------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| **A. Two fixes, no module.** Settle the comment before the encoder | Reads back. Still loses blank lines and spacing, and each removal keeps its own rule   | About 15 lines. The next command that removes an entry decides again which comments go                                      |
| **B. Node edits with one shared save**                             | Reformatted at its first edit: 36 of the 67 lines of the reference project's `ci.yaml` | The least new code. Comments are moved by hand in each command, because the library ties them to nodes. Prettier disagrees  |
| **C. Text edits by position** (recommended)                        | Only the asked lines change                                                            | About 450 lines in one place. Some layouts are refused. It replaces the 247 lines of the signal edit and the 103 of #1842's |
| **D. Another library**                                             | `goccy/go-yaml` keeps blank lines, and still changes spacing and flow style            | A second YAML parser that can read a file differently from the first, or a move of every reader.                            |

- **Why C over B:** B can't keep what the maintainer asked for. The library says so itself, and the comments it does keep are attached to whichever node it picks. Both faults of the day come from that.
- **Why C is not a gamble:** it was tried on the reference project, on every file of a kind the CLI edits. No edit changed more than one line that was there ([the trial](yaml-writes-findings.md#the-trial-of-text-edits)).
- **When A is the better choice:** if a first edit may reformat a file, and no more commands that edit a person's file are coming. Then the module buys tidiness only. Today the text edits are already written nine times, and #1842 added one while this was planned, which is why A is not recommended.
- **What would turn C down:** adopters whose files are laid out in ways it refuses, often enough that a refusal is worse than a reformat.

## The interface

A sketch: the names are the builder's.

```go
// Apply returns raw with the edits made, or an error and no text. It reads and writes no file.
out, err := yamledit.Apply(raw,
    yamledit.Set("ssh-ed25519 ...", "admins", "ann", "ssh_key"),
    yamledit.Remove("clusters", "ci"),
    yamledit.Append(entry, "resources"))

file, err := yamledit.Open(path) // file.Raw is what was read
err = file.Save(out, check)      // check judges the text before it replaces the file
```

A command says **which entry, by its path of keys, and what it becomes**. It never sees a node, a line number or a comment.

What the module guarantees:

- **Comments, order, quotes, blank lines and line ends** outside the entry stay as they are, byte for byte.
- **A removal** takes the comments beside, inside and directly above the entry. A comment with a blank line below it stays.
- **An emptied list or map** becomes `[]` or `{}` on the line of its key, before the comment there.
- **A new entry** follows its neighbours: their indent, and flow style where the list is written that way. In an empty `{}` or `[]` it starts a block.
- **It reads back as asked,** or it is refused: the text is parsed again and compared with the old values plus the change.
- **A refusal** names the file and the line, and says to edit it by hand. Nothing is written.
- **The save** calls `check`, looks that the file still holds what was read, and replaces it in one step with its permissions kept.

**The check is the caller's,** because `yamledit` knows no schema. It is `topology.Validate` for the settings and topology files, and none for a kustomization. A repair command refuses only what its edit adds: a fault that was in the old text stays, as [the goals](design.md#goals) say.

## Who owns it

| Owner           | Owns                                                                                      | Gives up                                                                 |
| --------------- | ----------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `yamledit`      | How a file is changed: finding the entry, the text, the comments, the read-back, the save | The encoder for files that exist, and handing nodes to callers to change |
| `project`       | Which edit a command makes to a file a person states, and the check it is saved with      | Its own save of vSwitch files, its own cut of lines                      |
| `topology`      | The schemas behind the check                                                              | `EditSignals`                                                            |
| `kustomization` | What an entry of a kustomization is, and when two are the same                            | Moving comments                                                          |

This keeps [the owners](design.md#the-owners): `project` still owns every edit. The mechanics can't sit there, because `kustomization` and `update` need them as well, and `project` imports `kustomization`.

## The fix that comes first

**An emptied list or map under a commented key,** as a `fix` on `main`, after #1842. The encoder writes `[]` or `{}` at the start of the next line, and the file no longer parses.

- It hits `admin remove` on the only admin, when that admin has no age key: the command says it worked, and the next one can't read `autark8s.yaml`. The same code is in v0.1.7 and v0.2.4, so it is a candidate for a backport. The command was run on `main` only.
- It hits `hetzner vswitch sync`, as #1834 says.
- **The fix:** put the key's comment on the empty value before encoding, in `yamledit.Encode`, and have the vSwitch save use `Encode`. This was tried and works.
- **Watch:** a read-back inside `Encode` changes the message of `host remove`, which has a test. It belongs in `Edit`.

The other fault, comments lost by `vswitch cluster remove`, is handled in #1842. `host remove` loses them the same way, and 7.3 mends that.

## The pull requests

Each ships alone, and takes the code it replaces with it.

1. **7.1 The module, with the vSwitch file.**
   - **Outcome:** `hetzner vswitch sync` and `vswitch cluster add` and `remove` change only their own lines.
   - **Holds:** `Apply`, `Open` and `Save`; the vSwitch file's writers on them. It removes the encoder from that file, the line cutting of #1842 and the save in `switch_file.go`.
   - **Watch:** the sync creates a vSwitch at Robot, then saves its ID. A layout that can't take the ID has to be refused before Robot is called, so the edit is tried with a stand-in ID first. The probe that the folder can be written stays before Robot too.
2. **7.2 `autark8s.yaml`.**
   - **Outcome:** `admin add` and `remove`, `repo set`, `repo host-keys`, `observability set` and `unset`, and `cluster add` keep the file as its owner wrote it, and never write one that its schema newly refuses.
   - **Holds:** the settings' edits as functions from text to text, and the save.
   - **Watch:** `repo.known_hosts` is a sorted list, so a new line may go in the middle. A project whose file has a fault elsewhere still has to be repairable.
3. **7.3 Cluster and host files.**
   - **Outcome:** `host remove` keeps the comments of what stays. `cluster signal add` and `remove`, and `host pull`, behave as today.
   - **Holds:** the signal edit and the edit of `host remove`, both moved into `project`; `host pull` takes the save and keeps its own block. It removes `signals_edit.go`, and takes that edit out of iteration 5. The signal plan stays there.
   - **Watch:** the signal edit takes some layouts the trial refused, such as the last entry of a list in brackets over several lines. Its tests pass unchanged.
4. **7.4 Kustomizations, the Flux entry and the steps of `update`.**
   - **Outcome:** `cluster component add`, `cluster sync` and `update` keep blank lines and spacing.
   - **Holds:** `kustomization`, `addFluxComponents` and the steps of `update` that use the encoder. `yamledit.Edit` goes, and `Encode` serves new text only.
   - **Watch:** a Flux entry holds several YAML documents, so an edit has to say which. A step of `update` meets files of old releases. One that a step can't change has to stop the update as a conflict does, not fail it halfway.

### Where they go in the order

**The fix, 1, 7.1, 7.2, then 2 and 3.** 7.3 comes before iteration 5. 7.4 comes any time after 7.1.

- **The code argues for 7.2 before 2.** Iteration 2 checks every byte before the first write, and `cluster add` edits `autark8s.yaml` on disk halfway through ([clusteradd.go:356](https://github.com/a-h-i/autark8s/blob/3f04c46d/cli/internal/project/clusteradd.go#L356)). It needs that edit as text in memory, which is what 7.2 makes. Built the other way round, iteration 2 makes its own and 7.2 replaces it.
- **It does not argue for all four before 2.** Nothing in 2 to 4 needs 7.3 or 7.4, and they would hold up refusals an adopter gains from.
- **7.1 before 7.2,** because one file with the strictest save shows whether the interface holds, before the settings of every command rest on it.

## How it is proven

- **One table test of `Apply`:** a text, the edits, the text after. A row for each guarantee above and each refusal, all written in the test.
- **One small test of `Save`:** a file that changed meanwhile, a check that refuses, permissions kept.
- **Each writer** keeps the tests of its command. Where an expected text changes, it is because a line now stays, and the pull request shows it.
- **No stubs, fixtures or live runs.** Everything new is text in and text out. `Proven live: no`, for that reason.

## Calls made without the maintainer

1. **It is iteration 7 in four pull requests, though two are built early.** Numbering again would break the references to 2 to 6 in the issue, the decisions and the scenarios.
2. **`yamledit` is changed, not replaced by a new package.** Most writers call it already.
3. **The text edits of `update` stay as they are:** pins, collections, resolvers and renamed settings. They keep every other line today, and moving them would show an adopter nothing.
4. **Secrets files are out.** `sops` writes them, and its own signature covers their values.

## Left to the builder

- The names, and whether edits are values or calls on an open file.
- How a path names an entry of a list: by its value, its `path` or its place.
- Whether the blank lines on both sides of a removed entry are joined.
