# One YAML module for the CLI

Status: approved 2026-12-29

Iteration 7 of [the plan](design.md#the-iterations), for [#1834](https://github.com/a-h-i/autark8s/issues/1834). What the code does today, and what was tried, is in [yaml-writes-findings.md](yaml-writes-findings.md). What the maintainer decided is in [questions.md](questions.md). Paths are below `cli/internal/`.

In short:

- **`yamledit` becomes the one owner** of encoding, editing and reading YAML in the CLI. Today 72 functions outside it do one of these.
- **7.1 is built:** edits by position in the text, with `vswitch cluster add` and `remove` on them.
- **7.2 to 7.14 are outlines, in order.** The writers with a known fault move first, and `admin remove` is the first of them.
- **Three known faults are fixed on the way,** each where its writer moves. The one of `cluster component add` is about order, not YAML. That the undo of `cluster add` can erase an edit saved meanwhile is [an accepted limit](#an-accepted-limit-the-undo-of-cluster-add).

## What the maintainer decided

Asked on 2026-12-29 whether the four faults found until then get issues and small fixes now, he said:

> One unified yaml module, which already exists. It becomes the owner. For encoding, editing and reading

**How the lead reads it:**

- No separate small fixes ahead of the module.
- The package the CLI already has becomes the one owner. Every writer and reader moves onto it.
- A fault is fixed in the iteration that moves its writer.

7.1 is built, and a comment directly above a removed cluster or signal goes with it. The fix of `admin remove` is backported to v0.2 if possible ([his answers](questions.md#decided)).

## The module today, and what moves

`yamledit` imports nothing of the CLI, so any package can use it. Beside [the edits by position](#71-built), it holds:

- **Reading:** `Read` and `Decode` give the node tree of every document.
- **Editing through nodes:** `Edit` and `Encode` write the whole file again, which is what loses blank lines and spacing. `EnsureMap` and `EnsureSeq` add what is missing.
- **Looking things up in a tree:** `Get`, `Key`, `Scalar`, `Deref`.
- **Places in the text:** `LineStart` and `EndOfMapping`.

**Outside it,** counted from the code of `main` at `0d2985d2` ([each file and function](yaml-writes-findings.md#every-place-outside-the-module)):

| What they do                                                | Functions |
| ----------------------------------------------------------- | --------- |
| Change nodes, then encode the whole file                    | 16        |
| Edit the text by position                                   | 10        |
| Encode a whole value or file                                | 13        |
| Decode bytes                                                | 36        |
| **Different functions,** as three are in two of these lines | **72**    |

That snapshot is from before #1842 (`d5d3b9a2`), so its two commands are not counted. 7.1 moves them. One reader came later too ([the list](yaml-writes-findings.md#every-place-outside-the-module)).

### What reading means here

- **Bytes in, a tree or a typed value out.** The caller opens the file, or hands over bytes it already has.
- **One set of decoder settings.** It is one already: no reader changes the library's defaults. An unknown field is refused by the schemas in `topology`, not by a decoder.
- **What differs today is the second document.** Of the 36, 28 read the first and ignore the rest, 4 refuse a second, and 4 read on. So the module has a read for each, and its name says which. A reader that moves keeps the one it has. Refusing more is iteration 4's, which [decides it for a project's files](design.md).
- **An error gives the line, and the library's own words apart from it.** Those can quote the file, and some files are secrets. Each caller keeps its message.

### Where the module stops

- **It judges no project rule.** `topology` keeps the checked reads, the schemas, the rules and the findings. `project` keeps the settings and every change to a project.
- **It saves no file for them.** A command keeps how it saves today.
- **Eight functions that decode a node, not bytes, stay.** Four are the hooks the library calls itself, `UnmarshalYAML`.
- **Starters stay templates.** Their comments are the point of them. Iteration 2 makes each string in them valid YAML, and the function that writes one string goes into the module.
- **Secrets files are encrypted by `sops`.** The module only turns values into YAML and back.
- **Out:** `RenameText` and the three-way merge of `update`, which work on any text and may write conflict markers. Shell, OpenTofu and the other Go modules can't import it. `cli/genflows` and `cli/tests/updatejourney` are not in the shipped CLI.

**Done when** no shipped code outside `yamledit` calls the library to encode or to decode bytes, or cuts YAML by position.

## Why edits by position

| Option                                              | A person's file after an edit                                                                       | Costs                                                                                                                                             |
| --------------------------------------------------- | --------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| **A. The encoder of today,** its faults fixed       | Reads back. Still loses blank lines and spacing                                                     | Little                                                                                                                                            |
| **B. Node edits with one shared rule for comments** | Reformatted: the encoder alone changes the reference project's `ci.yaml` by +4 and -36 of its lines | Little new code. Prettier writes the file differently, so the churn can come back at each edit                                                    |
| **C. Text edits by position** (chosen)              | Only the asked lines change                                                                         | More code than B, and some layouts are refused. A trial for every kind of file took 455 lines and left cases out. How much 7.1 needs is not known |
| **D. Another library**                              | `goccy/go-yaml` keeps blank lines, and still changes spacing and flow style                         | A second YAML parser that can read a file differently from the first, or a move of every reader                                                   |

- **What is not known:** how often an adopter's file would be refused. Two trials on the reference project show only that it can be done ([the trials](yaml-writes-findings.md#the-trials-of-text-edits)).
- **What would change this:** 7.1 shows that real files are refused often, or that the text code grows past what it replaces. Then the maintainer is asked again before 7.2.

## 7.1 Built

`yamledit.Apply` edits by position, and `vswitch cluster add` and `remove` are on it. How it works is in [the project model](../../the-project-model.md#how-the-vswitch-file-is-written). `hetzner vswitch sync` still writes the same file with the encoder, until [7.3](#73-the-save-of-hetzner-vswitch-sync).

The module's new code is about 1,000 lines, and replaces about 320. That is one of the signs named under [Why edits by position](#why-edits-by-position), so **the maintainer is asked again before 7.2.**

## The iterations after 7.1

Outlines: the scenarios of each are written when it is next. Each keeps behaviour, but for the fault it fixes and the layout of the file: lines nobody asked to change now stay. A layout the module can't keep is refused, with the place and what to do by hand.

**The rule for every iteration:** no caller gets a new refusal after its first write. A refusal halfway leaves a command half done, and `update` may then take the step for finished.

- **A shared function moves caller by caller.** `kustomization.Add`, `Remove` and `Replace` keep the way they write files today for every caller whose whole plan is not prepared first. The new edit, from text to text, stands beside them until the last caller has moved.
- **For `update` the unit is the step:** before its first write it prepares, for all clusters, every edit that can newly refuse. What else the step writes keeps today's path and behaviour until its own iteration.

| #    | What moves                                                          | Fault it fixes                             | Functions |
| ---- | ------------------------------------------------------------------- | ------------------------------------------ | --------- |
| 7.2  | `admin add` and `admin remove`                                      | The file no longer parses                  | see 7.6   |
| 7.3  | The save of `hetzner vswitch sync`                                  | The same, for `subnets`                    | 2         |
| 7.4  | Two steps of `update` that add a block at the end of a cluster file | A text at the end of the file is shortened | 2         |
| 7.5  | `cluster component add`                                             | It refuses after it has written            | 1         |
| 7.6  | The other edits of `autark8s.yaml`                                  | None known                                 | 1         |
| 7.7  | The kustomizations `cluster sync` plans                             | None known                                 | see 7.10  |
| 7.8  | `host remove`                                                       | None known                                 | 1         |
| 7.9  | `cluster signal` and `host pull`                                    | None known                                 | 5         |
| 7.10 | The steps of `update` that use the encoder                          | A half-done step is taken for done         | 10        |
| 7.11 | The steps of `update` that cut text                                 | None known                                 | 5         |
| 7.12 | Encoding whole files                                                | None known                                 | 13        |
| 7.13 | Reading the project's own files                                     | None known                                 | 18        |
| 7.14 | Reading everything else                                             | None known                                 | 14        |

7.2 to 7.5 come first because they hold the faults of the list. The one in 7.10 waits: it takes a project from before v0.2.0 with a `resources` that is not a list, which kustomize refuses to build. After 7.8, no everyday command reformats a file. An adopter still sees some of the rest: a refused layout, the comment that goes [with a removed signal](questions.md#3-does-the-comment-directly-above-a-removed-signal-go-too), and the repair in 7.10. 7.12 to 7.14 change nothing an adopter sees.

### 7.2 `admin add` and `admin remove`

- **Moves:** the edits of `admins` in `autark8s.yaml`. The other callers of `editProject` stay on it until 7.6.
- **Fixes:** with `admins: # on call` and one admin who has no age key, `admin remove` says `removed admins.ann`, and the next command can't read the file. The encoder writes `{}` at the start of the next line. It becomes `admins: {} # on call`.
- **Adds to the module:** setting one value, and a rule for aliases, which this file may hold and a vSwitch file may not. An alias that has nothing to do with the edit is no reason to refuse. One that points at an anchor inside the edited range is: taking the anchor out breaks the file, and changing it changes another value. The edit itself checks this.
- **Other documents of the file stay as they are.** The encoder keeps them today, and only the first is edited.
- **Its tests, among others:** a valid second document, an alias that has nothing to do with the edit, and one that depends on it.
- **Must not change:** the order of the checks and the secrets brought in line after it. No schema check is added, so `admin remove` still works on a file with another fault.
- **Afterwards:** [the backport to v0.2](questions.md#4-does-v02-get-the-fix-of-admin-remove-in-a-patch), if it is possible.

### 7.3 The save of `hetzner vswitch sync`

- **Moves:** the VLAN, the provider's ID and the list of subnets. From then on a vSwitch file is edited in one way.
- **Fixes:** the same fault with `subnets: # routes`, when Robot has no subnet left.
- **Adds to the module:** edits of a list that keep the comments of the entries that stay.
- **Must not change:** the guard, the checks before Robot is called, and what is saved after a cancellation. A layout that would be refused is found before the first change at Robot.

### 7.4 Two steps of `update`

- **Moves:** `stateSignals` and `stateCertificateIssuers`. Each adds a block at the end of a cluster file. The second has another branch, which puts `default_issuer` into a `certificates` block that is there, through the encoder. It moves too. `updateClusterIssuer` edits another file, and waits for 7.10.
- **Fixes:** both cut every line end at the end of the file first. A text there written with `|+` loses its own. In a file with Windows line ends, the block uses them too.
- **Must not change:** which clusters get which block. A refusal may not skip the step: `--continue` runs again only the steps with a `Continue`, and the one for the certificates has none. So it refuses with a plain error.
- **Refuses before the first write:** neither step can today. The one for the signals writes `autark8s.yaml` and the shared settings first, and both go cluster by cluster. This iteration makes the new text of every cluster file ahead of all that.
- **Stays:** what else the two steps write keeps today's path and behaviour until its own iteration: the generated files, the lists of the kustomizations, the settings, and the ConfigMap `updateClusterIssuer` edits. `kustomization.Add`, `Remove` and `Replace` stay for them until 7.10.
- **When:** `stateCertificateIssuers` runs in the update to v0.3.0, which has no tag yet. Built before that release, half of this fault never reaches anyone.

### 7.5 `cluster component add`

- **Moves:** what this command adds to kustomizations and to the Flux entry (`addFluxComponents`). A Flux entry holds several documents, and the edit is in one that is not always the first.
- **Fixes, but not by moving alone:** when the Flux entry has a `spec.components` that is not a list, the command refuses after `configs/kustomization.yaml` is changed. The layers are checked before the first write, the Flux entry is not. So this iteration also makes the new text of every layer and of the entry before it writes the first starter. An edit from text to text makes that easy, but the order is the command's.
- **Must not change:** `kustomization.Add` for its other callers, the plan of `cluster sync` and three steps of `update`. They keep it as it is.

### 7.6 The other edits of `autark8s.yaml`

- **Moves:** `repo set`, `observability set` and `unset`, and the settings `cluster add` writes. Then `editProject` goes.
- **Must not change:** the sorted order of `repo.known_hosts` with the comments of its lines, and where `observability unset` leaves a comment.
- **Refuses before the first write:** `cluster add` edits the settings after it wrote other files. Its new text is made ahead of them, by iteration 2's preparation or here.
- **Stays:** the undo of `cluster add`, with [its accepted limit](#an-accepted-limit-the-undo-of-cluster-add).

### 7.7 The kustomizations `cluster sync` plans

- **Moves:** the entries that plan adds, takes out and replaces, also for the other commands that use it, such as `cluster signal` and `observability set`.
- **Must not change:** which entries `cluster sync` takes out, and that the comment directly above goes with one.
- **Refuses before the first write:** the plan holds these edits as functions that run after the passwords are written. It holds the new texts instead, made while it plans.
- **Starts after [iteration 2](iterations/2-starters-scenarios.md) is on `main`** ([#1896](https://github.com/a-h-i/autark8s/pull/1896)). `cluster add` writes starters and settings before `cluster sync`'s plan is made, so a refusal there comes too late. Iteration 2 gives it a planned view of the project, and 7.7 makes the new texts from that, before the first write. Were it not so, `cluster add` keeps the old functions.
- **Stays:** the three functions, for the steps of `update`.

### 7.8 `host remove`

- **Moves:** the edit of a cluster file. Iteration 5 moves the same code into `project`, and either can be first.
- **Must not change:** the read-back against the plan and its message. It replaces a linked file with a file of its own, where `cluster signal` writes to the link's target. Each keeps what it does.

### 7.9 `cluster signal` and `host pull`

Two changes that don't need each other, and each can land alone.

- **Moves:** two editors that keep the other lines already, with the comparisons each has of its own. The two checks of 7.1 replace those.
- **Must not change:** what `cluster signal` takes today: an anchored entry nobody uses, U+2028, a lone CR, and a file the schema refuses.
- **Changes on purpose:** the comment directly above a removed signal goes with it, [as he decided](questions.md#3-does-the-comment-directly-above-a-removed-signal-go-too).

### 7.10 The steps of `update` that use the encoder

- **Moves:** seven functions, and the last callers of `kustomization.Add`, `Remove` and `Replace`. Then those three go, and so do `Edit` and `Encode` on nodes. `RepoBlock` can land alone.
- **Fixes, but not by moving alone:** `RepoBlock` creates a file and then adds it to a list. When the list is refused, a second run finds the file and says all is well. The step has to be prepared whole before its first write.
- **Its test:** a list is refused, the person corrects it, and a second run leaves exactly one entry for the automation.
- **Must not change:** what a step writes into a project of its old release. Today's schemas say nothing about those files.

### 7.11 The steps of `update` that cut text

- **Moves:** the pins, the raised versions, the resolvers, a renamed setting and the signature check.
- **Must not change:** the versions they write, and what they leave alone and say so. Only finding the place of a YAML value moves. The TOML and OpenTofu files, the choice of a version and the cutting of any text stay where they are.

### 7.12 Encoding whole files

- **Moves:** generated files, manifests, the inventory, access files, and the plain text of new secrets.
- **Must not change:** a byte of what they write. Two indents are in use: 4, the library's default, and 2. The inventory keeps its `!unsafe` tag.

### 7.13 and 7.14 Reading

- **7.13 moves** `topology`, `project`, `secrets`, `trustroots`, the inventory's settings and Hetzner's decoder. **7.14 moves** the derived files, bootstrap, the platform's source, the health answer and the steps of `update`.
- **Must not change:** which files are taken, what an empty file means, and the messages. Four readers refuse a second document and go on doing so.
- **Reading on stays lazy.** `readSource` and `readExistingSolvers` stop at the first match. Reading the whole file first would refuse one with a fault after it. `checkYAML` and `etcdHealthy` read to the end.
- **Empty input is each reader's own case:** `OneDocument` takes it, `decodeOne` refuses it.
- **The parser's own text goes into no new message.** `kubernetesCA` does that today ([#1900](https://github.com/a-h-i/autark8s/issues/1900)).
- **Iterations 5 and 6 take some of these readers away.** A reader that is gone needs no move.

## Outside this plan

### An accepted limit: the undo of `cluster add`

When `cluster add` fails after it wrote the settings, its undo puts `autark8s.yaml` back as it was. An edit someone saved since then goes with it. The maintainer accepted this on 2026-12-29 and closed [#1899](https://github.com/a-h-i/autark8s/issues/1899):

> I am fine with accepting that gap, people usually won't be editing autark8s.yaml at the same time they are running cluster add.

- **Why it is acceptable:** it takes a `cluster add` that fails, and an edit saved in the same short window.
- **What stays with iteration 2:** the settings are compared before they are written, and the undo leaves them alone when the command never wrote them ([scenario 7](iterations/2-starters-scenarios.md)).
- **What would reopen it:** someone loses an edit this way, or `cluster add` gets a slow step after it took the copy for the undo.

### Also left as it is

**How a file is saved stays as it is.** An edit made at the same moment as another command can be lost today, and the module doesn't change that. What a stricter save has to answer is [in the findings](yaml-writes-findings.md#what-a-stricter-save-has-to-answer).

**Iterations 2 to 6 don't wait.** Iteration 2 prepares what `cluster add` writes with the encoder of today, behind a function from text to text. 7.6 then changes only how the text is made.

## Calls made without the maintainer

1. **7.2 to 7.14 are outlines** (the lead, 2026-12-29). Their scenarios are written against the code as it is then.
2. **`hetzner vswitch sync` stays on the encoder in 7.1,** so one file has two ways of writing until 7.3.
3. **7.1 refuses one layout #1842 takes:** removing an entry with an explicit mapping key. We know of nobody who needs it, and have not asked.
4. **It is iteration 7, though it may be built before the others.** Numbering again would break the references to 2 to 6.
5. **Starters stay templates,** and `sops` goes on writing secrets files. "Encoding" is read as turning values into YAML.
6. **The half-done step of `RepoBlock` is repaired in 7.10.** It is no YAML fault, but the step moves there anyway.
7. **Reading is listed last.** None of the known faults is in a reader. It needs none of the writers, so it can come earlier.

## Left to the builder

The names, and whether edits are values or calls on an opened text.
