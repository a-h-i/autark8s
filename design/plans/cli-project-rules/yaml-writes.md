# One YAML layer for the CLI

Status: draft

Iteration 7 of [the plan](design.md#the-iterations), for [#1834](https://github.com/a-h-i/autark8s/issues/1834). What the code does today and what was measured is in [yaml-writes-findings.md](yaml-writes-findings.md). What the maintainer decided, and the two open questions, are in [questions.md](questions.md). Paths are below `cli/internal/`.

In short:

- **`yamledit` becomes a layer that only reads YAML, holds it in memory and writes it.** It knows nothing of autark8s. `topology` keeps validation and the rules, and `project` keeps which change a command makes.
- **One promise:** what was not changed is written back byte for byte, and what was changed is written in one style.
- **How:** the file is held as the pieces of its own text, and the nodes own pieces. Writing joins the pieces. Nothing is searched for or cut by position at an edit.
- **A spike proves it:** 2,186 of the reviewer's 2,187 readable layouts come back byte for byte, and the last is UTF-16, which is refused.
- **7.1 is the layer with `admin remove`,** the smallest caller and the one with a fault people can meet today. The other callers follow in the decided order.

## Why it is designed again

7.1 was built in [#1913](https://github.com/a-h-i/autark8s/pull/1913), as the plan before this one had it: edits by position in the text. The maintainer turned that design down on 2026-12-30:

> Look first we implement a layer that is just about reading, representing in memory / code / interfaces and writing yaml. That's all it does. WE don't need any special cases? We don't need any concern of what is valid for autark8s. This only cares about yaml. autark8s schema validation is owned by topology.

What the code of #1913 shows:

- **The interface was one caller's.** `Apply` took one change of many keys, `Put` refused a key that is there, `CheckText` existed for the order of one command's errors, and each error told an adopter what to write by hand.
- **Nothing held the file.** Each edit found its place in the text again, forwards and backwards, and two checks then guarded the result. Two reviews each found layouts it got wrong. One is still in its last commit: text of an `obsolete: |2` value stays behind as a comment.
- **The size was not the fault.** Most of its 1,017 lines know YAML, and the layer needs about as many ([size](#size-and-depth)). What changes is where they are: behind a small interface, used by every caller.

## The interface

```go
// Parse reads a YAML text with any number of documents.
func Parse(text []byte) (*File, error)

// Docs returns the root of each document. An empty file has one, with nothing written in it.
func (f *File) Docs() []*Node

// Bytes returns the text: what was not changed as it was read, and what was changed in the layer's style.
func (f *File) Bytes() ([]byte, error)

// Get returns the value under the keys, or nil. Every method takes a nil Node as a value that is not there.
func (n *Node) Get(keys ...string) *Node

// Kind says whether the value is a map, a list, a scalar, an alias or not there.
func (n *Node) Kind() Kind

// Key returns the key the value is under, or nothing for an item of a list.
func (n *Node) Key() string

// Items returns the values a map or a list holds, in order.
func (n *Node) Items() []*Node

// Decode puts the value into v, as yaml.v3 does.
func (n *Node) Decode(v any) error

// Set puts the value under the keys, or in the place of n without keys, and makes the maps that are missing.
func (n *Node) Set(value any, keys ...string) error

// Append puts the value at the end of the list under the keys, and makes the list when it is missing.
func (n *Node) Append(value any, keys ...string) error

// Remove takes n out of its map or list, with its key and its comments. A value that is not there is no error.
func (n *Node) Remove() error

// Comment returns the comments n owns, without their marks.
func (n *Node) Comment() string

// SetComment puts the text above n, in the place of the comments that are there.
func (n *Node) SetComment(text string) error
```

| Part                     | What it hides                                                                                                           |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------- |
| `Parse`                  | Where each node ends: quotes, text over several lines, block text and its indicators, anchors, tags, `?` keys, brackets |
| `Bytes`                  | That there are pieces, and the last check of the result                                                                 |
| `Set`, `Append`          | Indent, commas, brackets or lines, quotes, line ends, the last line of the file, turning `{}` into a block              |
| `Remove`                 | Which comments go, which comma goes, the line that is left empty, and what an emptied map looks like                    |
| `Get`, `Items`, `Decode` | The library, and which text a value has                                                                                 |
| `Comment`, `SetComment`  | Which comments belong to a node                                                                                         |

- **A node stays good after a change.** A caller can walk the items and remove some.
- **It reads and writes no file.** The guard of a vSwitch file, links and modes stay with the callers.
- **An error is about YAML,** with the line: `line 4: resources is not a list`. The caller adds the file and what to do.
- **Each method comes with its first caller.** 7.1 has `Parse`, `Docs`, `Bytes`, `Get` and `Remove`.

### Three callers

`vswitch cluster add` and `remove`, in `project`:

```go
for _, c := range added {
    if err := root.Set(map[string]any{"addresses": []any{}}, "clusters", c); err != nil {
        return err
    }
}
```

```go
for _, c := range removed {
    if err := root.Get("clusters", c).Remove(); err != nil {
        return err
    }
}
text, err := file.Bytes() // then topology.Validate, Prepare and replace, as today
```

`admin remove`. With `admins: # on call` and one admin it leaves `admins: {} # on call`. The caller doesn't know that this case exists:

```go
if err := root.Get("admins", name).Remove(); err != nil {
    return AdminRemoved{}, err
}
text, err := file.Bytes()
```

A step of `update` that adds an entry to a list, when the list may be missing, in brackets or level with its key:

```go
if err := root.Append(entry, "components"); err != nil {
    return fmt.Errorf("%s: %w", path, err)
}
text, err := file.Bytes()
```

They ran in the spike, but for making a missing list. None says anything of commas, brackets, indent or comments.

## How the round trip is exact

```text
text ──► yaml.v3 ──► values, and where each one starts
  │                        │
  └──► one pass over the text, led by those places
                           │
                           ▼
     pieces:  "clusters" ":" " " "# group" "\n" "  " "ci" ":" " " "{" "}" "\n"
     nodes:   each owns its first to its last piece
                           │
     Remove unlinks pieces, Set and Append link new ones in
                           │
                           ▼
     Bytes joins them
```

- **Every byte is in one piece, once.** So a file nobody changed is the same bytes by construction, not by a check.
- **`yaml.v3` stays the only parser.** It says what the text means and where each value starts. Our pass finds where each one ends, going forwards only. It has to arrive at each start `yaml.v3` gives, or `Parse` fails there and then. So the two can't disagree unnoticed, and no edit works from a wrong place.
- **Ownership is settled by the pieces.** A comment, a comma and a blank line are pieces of their own, so taking an entry out can't take what stands between it and its comma.
- **What is added goes through the same reader.** Its text is made, parsed and linked in.
- **`Bytes` reads its result once and compares the values** with those in memory. A difference is an error, so a fault in the layer never reaches a file. It is one check for every kind of change, and no caller sees it.

### What the spike shows

Throwaway code, about 1,150 lines, not committed. [The findings](yaml-writes-findings.md#the-spike-of-the-layer) have the method, every row and the limits.

| Read, then written with no change        | Files | `yaml.v3` reads | The layer reads | Identical |
| ---------------------------------------- | ----- | --------------- | --------------- | --------- |
| The reviewer's corpus                    | 2,188 | 2,187           | 2,186           | 2,186     |
| Its two later sets                       | 576   | 576             | 576             | 576       |
| Every YAML file of this repository       | 1,428 | 1,428           | 1,428           | 1,428     |
| The YAML project's own test suite        | 402   | 265             | 261             | 261       |
| Files changed at random that still parse |       | 612,946         | 612,347         | 612,347   |

| Edits, judged on values, lines and comments | Edits  | Right  | Refused | Wrong |
| ------------------------------------------- | ------ | ------ | ------- | ----- |
| The corpus and its later sets               | 7,922  | 7,912  | 10      | 0     |
| #1913 on the same                           | 7,922  | 7,346  | 344     | 232   |
| Each entry of this repository's files       | 61,987 | 61,863 | 124     | 0     |

- **Five random edits in a row on one file in memory,** 80,255 times: each time the values were the wanted ones, and the text was the same as when the file is read again after each edit.
- **The refusals** are eight edits that would break an alias, and UTF-16, in the corpus. In our files all 124 are aliases.
- **Of the 232 wrong ones of #1913,** 32 leave a removed value's text in the file. The rest give a comment to a neighbour or leave a line of spaces.
- **On the test suite it is not finished:** 24 of 1,298 edits come out wrong and two panic, on keys with no `:`, keys over two lines, empty keys and a line of tabs. In 7.1 each is right or an error.
- **The judge is ours too.** It takes its values from `yaml.v3` and its comment rules from the decisions, not from the spike's code.

## What the layer decides once

The maintainer asked whether special cases are needed. **For autark8s, none.** YAML leaves four things open, and the layer has one rule for each. They hold for every file and every caller.

**1. Which comments belong to an entry,** and go with it:

| The comment is                                                          | It belongs to                                                                                       |
| ----------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| On the lines directly above an entry, with no blank line between        | That entry ([decided](questions.md#2-does-the-comment-directly-above-a-removed-cluster-go-with-it)) |
| Beside it, on the line it ends on                                       | The last entry that ends there                                                                      |
| Inside it                                                               | What it stands in                                                                                   |
| Anywhere else: after a blank line, below the last entry, beside the key | The map or list, and it stays                                                                       |

**2. How an added entry is written.** It goes after the last one, at its column. In brackets it goes inside them, with a comma. Its value is on one line when the value before it is, and a block otherwise. The indent is two, strings are quoted when YAML needs it, and text of several lines is in quotes: a `|` block could take in a comment that stays below it. A value that is replaced keeps its quotes, and one that is the same already changes nothing.

**3. What an emptied map or list looks like:** `{}` or `[]` behind its key, before the comment there. An empty one that is given an entry becomes a block, unless it stands inside brackets or holds a comment or a line of its own.

**4. What an alias protects.** A change to a value that an alias elsewhere reads is an error. Otherwise the other place changes too, or loses its anchor.

Blank lines are never added, joined or removed, except inside a value that goes.

### What disappears from #1913

These were products of cutting text at each edit:

- Its refusals of mixed line ends, a lone carriage return, a Unicode line break, a `?` key, a second document and a key that is there twice elsewhere. All of these are edited now.
- The search for a comma, for braces and for the end of an entry, and the sorting and joining of cuts.
- The three checks on each edit.
- Deciding ownership for all removed keys together. The nodes keep their pieces, so the order of calls changes nothing.
- Looking at the line ends before the addresses, and `CheckText`.

### What it can't represent

Each is an error with its line, and the file is as it was:

| Input                                                                                               | Error from |
| --------------------------------------------------------------------------------------------------- | ---------- |
| Not UTF-8, UTF-16 too                                                                               | `Parse`    |
| Not YAML for `yaml.v3`                                                                              | `Parse`    |
| Four texts of the test suite, such as `[?x]`, where `yaml.v3` gives another start than the text has | `Parse`    |
| A change to what an alias elsewhere reads                                                           | The change |
| An entry below a `\|` or `>` text that ends the file without a line end: the text would gain one    | The change |
| A second key in `[a: b]`, a pair without braces                                                     | The change |
| `Set` below something that is no map, `Append` to something that is no list                         | The change |

## Where the layer stops

- **`topology`** keeps the checked reads, the schemas, the rules and the findings. The layer refuses no unknown field.
- **`project`** and the other callers keep which change is made, in which order, and what is said to the adopter.
- **How a file is saved stays as it is** ([what a stricter save has to answer](yaml-writes-findings.md#what-a-stricter-save-has-to-answer)).
- **Starters stay templates.** `sops` goes on writing secrets files.
- **Out:** `RenameText` and the three-way merge of `update`, which work on any text and may write conflict markers. Shell, OpenTofu and the other Go modules can't import it.

**Done when** no shipped code outside `yamledit` calls the library to encode or to decode bytes, or cuts YAML by position ([the 72 functions](yaml-writes-findings.md#every-place-outside-the-module)).

## Size and depth

**About 1,000 to 1,200 lines,** tests aside. The spike has 475 lines that read and 672 that edit, without the comment methods and the last check, and with parts written twice. This is an estimate, not a limit.

- **It is no smaller than #1913.** Reading YAML's layouts takes this much, whoever does it.
- **It is deep:** 13 functions and three types stand before it, and [none tells a caller about layout](#the-interface). #1913 had as much behind an interface that served two commands and let layout through, as refusals and advice.
- **Callers lose code.** The functions that 7.1 to 7.11 move are in about 1,700 lines, with the rules of each command among them.
- **Errors are defined away:** a missing key, an emptied map, a comma, a file with Windows line ends and a list that is not there are no cases for a caller.
- **It is general because that is simpler.** `Remove` has no idea of clusters, so nothing in it changes when a command does.

### The alternatives

| Option                                                      | For                                                                                       | Against                                                                                                                                                                                                                                                                             |
| ----------------------------------------------------------- | ----------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Pieces of the text, led by `yaml.v3`** (chosen)           | Exact by construction. One parser. No new dependency                                      | About 1,000 lines that are ours to keep                                                                                                                                                                                                                                             |
| **The library `yamldoc`** 0.10.3, behind the same interface | Makes the same promise, with nearly the same comment rules. We estimate 150 lines of ours | A second parser, stricter than the one that validates: it refuses 1,200 of the corpus's 2,187 layouts, nearly all for a closing brace at its key's column. 35,800 lines by one author, five months old, before 1.0. [Measured](yaml-writes-findings.md#what-the-libraries-can-keep) |
| **A parser of our own**                                     | Knows every end itself                                                                    | YAML's whole grammar, and a second opinion on what a file means                                                                                                                                                                                                                     |
| **The encoder of today, or a cut at each edit**             |                                                                                           | Turned down by the maintainer: the first changes lines nobody touched, the second is #1913                                                                                                                                                                                          |

**What would change the choice:** `yamldoc` reads what `yaml.v3` reads, reaches 1.0 and has a second maintainer. Or the pass that finds the ends keeps growing after 7.4. The interface hides the choice, so changing it later touches no caller. It is [question 1](questions.md#open).

## 7.1 The layer, with `admin remove`

- **Outcome:** `admin remove` never leaves a file that can't be read, and changes only the lines of the admin it removes.
- **Holds:** `Parse`, `Docs`, `Bytes`, `Get` and `Remove`, with all of the reading, and `RemoveAdmin` on them. `AddAdmin`, `SetRepo`, `SetIngest` and `writeCluster` stay on `editProject`.
- **Fixes:** with `admins: # on call` and one admin with only an SSH key, the command says `removed admins.ann` and the next one can't read the file.
- **Must not change:** the order of the checks, and the secrets brought in line after it. No schema check is added, so it still works on a file with another fault. Other documents of the file stay.
- **New for an adopter:** the comment directly above the admin goes, as today, and one that stands apart now stays. An alias that reads the removed admin is an error before anything is written.
- **Shown by:** the command on a copy of the reference project, with the difference it makes.
- **Watch:** the check for an alias looks at the whole document, also at an anchor name used twice.
- **Afterwards:** [the backport to v0.2](questions.md#4-does-v02-get-the-fix-of-admin-remove-in-a-patch), by hand, if it qualifies.

**Its proof is the layer's promise,** as tests that stay:

- **Unchanged is identical:** for each file of a corpus kept with the tests, made from the reviewer's generators, and each YAML file of `examples/reference`. A Go fuzz test asks the same of any text `yaml.v3` reads: identical, or an error from `Parse`.
- **A removal** of each entry of each of those files: the values are the old ones without it, the comments that are not its own stay, and no other line changes. The same with several in a row on one file.
- **A table of texts** with the exact text after, for each rule above and each row of what it can't represent.

`Proven live: no`: it is text in, text out and one local file.

## The iterations after 7.1

Outlines: the scenarios of each are written when it is next. Each keeps behaviour, but for the fault it fixes and the lines nobody asked to change, which now stay.

**The rule for every iteration:** no caller gets a new refusal after its first write. `Bytes` is called for every file before the first is written. Until a caller can do that, it keeps the way it writes today. For `update` the unit is the step.

| #    | What moves                                                                               | Fault it fixes                             | Adds to the layer                         | Functions |
| ---- | ---------------------------------------------------------------------------------------- | ------------------------------------------ | ----------------------------------------- | --------- |
| 7.1  | `admin remove`                                                                           | The file no longer parses                  | Reading, `Remove`                         | see 7.6   |
| 7.2  | The vSwitch file: the save of `hetzner vswitch sync`, `vswitch cluster add` and `remove` | The same, for `subnets`                    | `Set`, `Append`, `Items`, `Decode`        | 2         |
| 7.3  | `admin add`                                                                              | An admin called `123` fails the schema     |                                           | see 7.6   |
| 7.4  | Two steps of `update` that add a block at the end of a cluster file                      | A text at the end of the file is shortened | `SetComment`                              | 2         |
| 7.5  | `cluster component add`                                                                  | It refuses after it has written            |                                           | 1         |
| 7.6  | The other edits of `autark8s.yaml`                                                       | None known                                 | Putting an item before another, `Comment` | 1         |
| 7.7  | The kustomizations `cluster sync` plans                                                  | None known                                 |                                           | see 7.10  |
| 7.8  | `host remove`                                                                            | None known                                 |                                           | 1         |
| 7.9  | `cluster signal` and `host pull`                                                         | None known                                 |                                           | 5         |
| 7.10 | The steps of `update` that use the encoder                                               | A half-done step is taken for done         |                                           | 10        |
| 7.11 | The steps of `update` that cut text                                                      | None known                                 |                                           | 5         |
| 7.12 | Encoding whole files                                                                     | None known                                 | Encoding a value                          | 13        |
| 7.13 | Reading the project's own files                                                          | None known                                 | Reading one document                      | 18        |
| 7.14 | Reading everything else                                                                  | None known                                 |                                           | 14        |

After 7.8, no everyday command reformats a file. 7.12 to 7.14 change nothing an adopter sees.

### 7.2 The vSwitch file

- **Moves:** the document of `Declaration` in one change, because its three commands share it. The node edits, the encoder in `switch_refresh.go`, the cut of lines in `switch_clusters.go` and all of `switch_keeps.go` go.
- **Fixes:** with `subnets: # routes` and none left at Robot, the save writes `[]` on a line of its own, and the next read fails.
- **Must not change:** the guard, the checks before Robot is called, what is saved after a cancellation, the order of the checks of `cluster add` and `remove`, and the schema check of the bytes that are written.
- **`sync` changes the document after Robot answered.** So the edits it may make are tried on the opened file before the first change at Robot.
- **The tests of #1842 stay.** Where an expected text changes, a blank line, an indent or a line end now stays.

### 7.3 `admin add`

- **Fixes:** `admin add 123` writes the key without quotes, and the file then fails `topology-schema` ([findings.md](findings.md#faults-found-and-not-fixed)). The layer writes every key as a string.
- **Must not change:** the order of the checks and the secrets brought in line after it.

### 7.4 Two steps of `update`

- **Moves:** `stateSignals` and `stateCertificateIssuers`, with the branch that puts `default_issuer` into a block that is there. `updateClusterIssuer` edits another file, and waits for 7.10.
- **Fixes:** both cut every line end at the end of the file first, so a text there written with `|+` loses its own.
- **Must not change:** which clusters get which block. A refusal may not skip the step: `--continue` runs again only the steps with a `Continue`, and the one for the certificates has none. So it refuses with a plain error.
- **Before the first write:** the step for the signals writes `autark8s.yaml` and the shared settings first, and both go cluster by cluster. The new text of every cluster file is made ahead of all that.
- **When:** `stateCertificateIssuers` runs in the update to v0.3.0, which has no tag yet. Built before that release, half of this fault never reaches anyone.

### 7.5 `cluster component add`

- **Moves:** what it adds to kustomizations and to the Flux entry (`addFluxComponents`), which holds several documents.
- **Fixes, but not by moving alone:** with a `spec.components` that is not a list, the command refuses after `configs/kustomization.yaml` is changed. The new text of every layer and of the entry is made before the first starter is written.
- **Must not change:** `kustomization.Add` for its other callers.

### 7.6 The other edits of `autark8s.yaml`

- **Moves:** `repo set`, `observability set` and `unset`, and the settings `cluster add` writes. Then `editProject` goes.
- **Must not change:** the sorted order of `repo.known_hosts` with the comments of its lines, and that `observability unset` leaves the comment above what it takes out. It reads the comment and puts it back, because that is its choice and not the layer's.
- **Before the first write:** the text `cluster add` writes is made ahead of its other files, by iteration 2's preparation or here.
- **Stays:** the undo of `cluster add`, with [its accepted limit](#an-accepted-limit-the-undo-of-cluster-add).

### 7.7 The kustomizations `cluster sync` plans

- **Moves:** the entries that plan adds, takes out and replaces, also for `cluster signal`, `observability set` and the others that use it.
- **Must not change:** which entries `cluster sync` takes out.
- **Before the first write:** the plan holds these edits as functions that run after the passwords are written. It holds the new texts instead.
- **`cluster add` keeps the old functions.** It writes before that plan is made, and iteration 2 [gives it no planned view of the project](decisions.md#the-derived-files-are-planned-after-the-secrets-and-the-writes).

### 7.8 `host remove`

- **Moves:** the edit of a cluster file. Iteration 5 moves the same code into `project`, and either can be first.
- **Must not change:** the read-back against the plan and its message. It replaces a linked file with a file of its own, where `cluster signal` writes to the link's target. Each keeps what it does.

### 7.9 `cluster signal` and `host pull`

Two changes that don't need each other.

- **Moves:** two editors that keep the other lines already, with the comparisons each has of its own.
- **Must not change:** what `cluster signal` takes today: an anchored entry nobody uses, U+2028, a lone CR, and a file the schema refuses. The layer takes all four.
- **Changes on purpose:** the comment directly above a removed signal goes with it, [as he decided](questions.md#3-does-the-comment-directly-above-a-removed-signal-go-too).

### 7.10 The steps of `update` that use the encoder

- **Moves:** seven functions, and the last callers of `kustomization.Add`, `Remove` and `Replace`. Then those three go, and so do `Edit`, `Encode` and the other functions on library nodes. `RepoBlock` can land alone.
- **Fixes, but not by moving alone:** `RepoBlock` creates a file and then adds it to a list. When the list is refused, a second run finds the file and says all is well. The step is prepared whole before its first write.
- **Its test:** a list is refused, the person corrects it, and a second run leaves exactly one entry for the automation.
- **Must not change:** what a step writes into a project of its old release.

### 7.11 The steps of `update` that cut text

- **Moves:** the pins, the raised versions, the resolvers, a renamed setting and the signature check.
- **Must not change:** the versions they write, and what they leave alone and say so. The TOML and OpenTofu files and the choice of a version stay where they are.

### 7.12 Encoding whole files

- **Moves:** generated files, manifests, the inventory, access files, and the plain text of new secrets.
- **Must not change:** a byte of what they write. Two indents are in use: 4, the library's default, and 2. The inventory keeps its `!unsafe` tag.

### 7.13 and 7.14 Reading

- **7.13 moves** `topology`, `project`, `secrets`, `trustroots`, the inventory's settings and Hetzner's decoder. **7.14 moves** the derived files, bootstrap, the platform's source, the health answer and the steps of `update`.
- **Must not change:** which files are taken, what an empty file means, and the messages. Of the 36 readers, 28 read the first document and ignore the rest, 4 refuse a second, and 4 read on. Each keeps what it does.
- **Reading on stays lazy.** `readSource` and `readExistingSolvers` stop at the first match, and would otherwise refuse a file with a fault after it.
- **The parser's own text goes into no new message.** It can quote a secret, as `kubernetesCA` does today ([#1900](https://github.com/a-h-i/autark8s/issues/1900)).
- **Iterations 5 and 6 take some of these readers away.** A reader that is gone needs no move.

## What becomes of #1913

We propose to close it without merging once this plan is approved. None of its code in `yamledit` is kept.

**Its cases are,** as rows of the layer's table with the exact text after:

- **7.1:** the comments an entry owns, removals in a block and in brackets, anchors, a byte order mark, line ends, blank lines inside braces, a comma on a line of its own, a brace inside a comment, and an entry to the end of its value. Its refusals for a layout turn into rows that succeed, but for UTF-16.
- **7.2:** entries put after the others, the first entry of a block and of `{ name: ingress, clusters: {} }`, a trailing comma, and an entry beside a `?` key.
- **The reviewer's generators** become the corpus.
- **Dropped:** the tests of its checks, its cuts, `CheckText` and its messages.

**Outside `yamledit`,** the help of the two commands, the release note and the page about the project model are written again with 7.2. Its text is a start.

## Outside this plan

### An accepted limit: the undo of `cluster add`

When `cluster add` fails after it wrote the settings, its undo puts `autark8s.yaml` back as it was. An edit someone saved since then goes with it. The maintainer accepted this on 2026-12-29 and closed [#1899](https://github.com/a-h-i/autark8s/issues/1899):

> I am fine with accepting that gap, people usually won't be editing autark8s.yaml at the same time they are running cluster add.

- **What stays with iteration 2:** the settings are compared before they are written, and the undo leaves them alone when the command never wrote them ([the project model](../../the-project-model.md#files-the-commands-start)).
- **What would reopen it:** someone loses an edit this way, or `cluster add` gets a slow step after it took the copy for the undo.

### Iterations 2 to 6 don't wait

Iteration 2 prepares what `cluster add` writes with the encoder of today, behind a function from text to text. 7.6 then changes only how the text is made.

## Calls made without the maintainer

1. **7.1 moves `admin remove`, not `vswitch cluster`.** It needs less of the layer, and by the code its fault is in v0.2.5. The two vSwitch commands reformat a file and are in no release yet.
2. **The save of `sync` and the two cluster commands move together** in 7.2, because they share one document in memory.
3. **`admin add` is an iteration of its own,** for its fault with a name like `123`.
4. **`Bytes` checks its result and can fail.** Without the check a fault in the layer would be saved. It costs one more read of a small file.
5. **A comment beside several entries belongs to the last of them.** #1842 and #1913 kept it.
6. **The package keeps the name `yamledit`.** Renaming it touches every caller and hides nothing more.
7. **7.2 to 7.14 are outlines,** and reading is listed last: none of the known faults is in a reader.
8. **The half-done step of `RepoBlock` is repaired in 7.10.** It is no YAML fault, but the step moves there anyway.

## Left to the builder

The names, how the pieces are kept, and how the rows of the corpus are stored.
