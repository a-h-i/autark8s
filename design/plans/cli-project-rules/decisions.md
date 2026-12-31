# One owner for each rule about a project: decisions

Each entry has its date. Those of 2026-12-28 came from two places: the owners, the refusing rule and the order from an independent read-only review of `cli/` at `4b585e42`, and the names and the messages from the open questions of this plan.

## Owners

### Schemas own shape, `topology` owns names and checked reads, `project` owns settings and mutations

- **Decided (the maintainer, 2026-12-28):**
  - **The schemas** own the shape of each current file.
  - **`topology`** owns paths, names and identity, the checked read of a file (validate, then project the same bytes), and the rules across files. It is made of small parts, as files or functions inside `topology`, not packages: one file, one cluster with what it references, across the project. They return typed findings (file, field, what is wrong, kind), not true or false.
  - **`project`** owns settings (`autark8s.yaml`) and every mutation.
  - **Commands** check nothing about a project themselves.
  - **`hetzner`** keeps matching a host to a Robot server, and loses its own decoding.
- **Why:** the same name or file gets a different answer from two commands, and each new command copies a check or forgets it.
- **Rejected:** a check at the command line. Internal callers bypass it.
- **Rejected:** a package per part. They read the same files and change together.

## Names

Built, with their reasons: [the project model](../../the-project-model.md#names-of-clusters-hosts-and-vswitches).

## Refusing

### A command is refused for what it uses, and warned about the rest

- **Decided (the maintainer, 2026-12-28):**
  - A command states what it uses, and `topology` decides whether a finding blocks it.
  - A problem in what it uses refuses before anything is written.
  - A problem elsewhere gives one warning line that points at `autark8s check`.
  - Repair commands ask for the lenient read by name: `host remove`, `host pull`, the refresh in `hetzner vswitch sync`, `admin remove`, `repo set` and `update`.
  - `check` lists every failure. Tab stays best effort.
- **Why:** a refusal for any problem anywhere locks out the person who is repairing the project. Silence writes files from a project nobody understood.
- **Rejected:** every command loads and checks the whole project first. Simpler for callers, but an unrelated mistake stops every command. Reopen for an explicit audit of a whole project.
- **Rejected:** a flag that skips validation. It says nothing about what is still checked.

### `observability unset` is no repair

- **Decided (the maintainer, 2026-12-31):** "Refuse before any write". An unknown section of `autark8s.yaml` stops `observability unset`, as it stops `set`.
- **Why:** `unset` writes the files of every cluster from the settings, and a misspelt section could be one of those it reads.
- **Rejected:** a named repair that goes past the section with a warning line.

### A misspelt section of `autark8s.yaml` blocks

- **Decided (the maintainer, 2026-12-28):** a section the schema does not know, such as `observabilty`, blocks every command that reads settings, except the repair commands.
- **Why:** it belongs to no section, so no command can say that it does not use it. Read as "no ingest", it is the fault [#1511](https://github.com/a-h-i/autark8s/issues/1511) describes.

### The host plays refuse a project that has not moved to the ingest

- **Decided (the maintainer, 2026-12-31):** "Refuse and point to `autark8s update`, like the other commands". A project that still has `observability.base_remote_url` stops the host plays, and `host add`, which reads the address the same way.
- **Why:** one rule for every command that uses the ingest, and no second reading of an address the schema does not know.
- **Not refused:** a project whose cluster lists Alloy by hand and that states no ingest. Its hosts' address doesn't depend on that list.

### A project that passes `check` today may stop syncing

- **Decided (the maintainer, 2026-12-28):** accepted, with a release note, where `check` misses the problem, such as a cluster that lists a host with no file. This sets aside what #1511 asks to keep.
- **Why:** in a full sync, OpenTofu refuses that project later anyway ([outputs.tf:94](https://github.com/a-h-i/autark8s/blob/b255d1f3/tofu/modules/topology/outputs.tf#L94)). `--files-only` and `--check` pass it today, and will not.

### A finding gives the field, not the line

- **Decided (the maintainer, 2026-12-28):** the field is enough. The line that #1511 asks for is waived.
- **Why:** `check` itself gives a line only for a YAML error, and the field for the rest.
- **Rejected:** a line for every problem. The position of every value would have to be carried through the schema check.

### A host play is refused when the project changed after its dry run

- **Decided (the maintainer, 2026-12-31):** "Refuse and ask to run again; the real run only uses what the dry run showed". The plays read the project once, and after the person's yes the command compares the project with what the dry run read.
- **Variable folders (the lead, 2026-12-31):** anything changed under `group_vars` or `host_vars` refuses, a note included.
- **Limit (the lead, 2026-12-31):** an edit made after that comparison, while the play runs, is not caught. It is an edit by hand during a running command ([#1899](https://github.com/a-h-i/autark8s/issues/1899)).
- **Rejected:** a private copy of `group_vars` and `host_vars` for both runs, built only for that limit.
- **Rejected:** reading the project again for the real run, which could erase drives by a host file that no dry run showed.

## `cluster add` and its secrets

### The derived files are planned after the secrets and the writes

- **Decided (the maintainer, 2026-12-29):** "drop scenario 3". Iteration 2 does not have `cluster add` plan the files that follow from the topology before its first secret. A refusal there comes after the writes, and the undo takes them back.
- **Why:** the secrets of a refused run are never used, and the undo removes the files. Planning first needed a temporary copy of the project, or a change to 84 functions that read it.
- **Rejected:** the temporary copy, whole or of links, and reading the new files from memory in those functions.
- **Rejected:** only the check for a cluster on two vSwitches, moved ahead of the secrets.

## Order

### Six iterations, names first

- **Decided (the maintainer, 2026-12-28):** the order in [design.md](design.md#the-iterations): names, starters, names in settings, checked reads, merges that keep behaviour, settings readers.
- **Why:** names and starters fix commands that succeed today and leave an unusable result. Checked reads need one name rule first. The merges are safest once the reads they join are checked.

## Not done

### No generated schemas, no import lint, no typed name everywhere

- **Decided (the maintainer, 2026-12-28):** none of these is built.
- **Rejected:** Go models that generate the schemas. The editor schemas, examples, conditional rules and messages would all have to survive the generator, and nothing shows that it pays.
- **Rejected:** a lint of import boundaries, or tests that scan the source. They catch an import, not a second decoder.
- **Rejected:** a typed `ClusterName` in every signature in iteration 1. An unchecked string would not compile, but signatures change across the CLI for a rule that one lookup can hold.

## Merging

### The lead merges, and the maintainer sees the outcome

- **Decided (the maintainer, 2026-12-28):** the lead merges the pull requests of these iterations, after an independent review with no open finding and with the required checks green. The lead then shows the maintainer the outcome and architecture diagrams, not code.
- **Why:** this is the maintainer's approval in advance, which [AGENTS.md](../../../AGENTS.md#what-agents-merge) asks for on a fix or a feature. It covers these six iterations only.

## The YAML layer and the facade

For [iteration 7](yaml-writes.md). The maintainer's words, as the lead passed them on.

### One base layer on v4 of the library, a facade on top, then every command

- **Decided (the maintainer, 2026-12-30):**

  > We use v4. we use it in strategy 3 https://github.com/yaml/go-yaml/blob/main/docs/v3-to-v4-migration.md feature adoption. [...] I want this base layer. The next layer is a facade pattern on top of topology + yaml + project. Then I would like to see all the commands adopted.

  > Just yaml editing with one set of rules in one owner. Okay? These in memory representations can then by maniputaled by the commands. For example the command to add and remove clusters from a vswitch can use the facade's vswitch type to add and remove from it. Which writes the files and does the topology checks without overcomplicating or turning it into spaghetti, ok ?

- **It replaces** the call that every edit of a stated file is in `project`: the edits move to the facade. It carries out his decision of 2026-12-29: "One unified yaml module, which already exists. It becomes the owner. For encoding, editing and reading".
- **Kept:** `topology` owns validity and the rules, and no command refuses something new after its first write.

### Formatting and comments are not promised

- **Decided (the maintainer, 2026-12-30):**

  > Look guys, keeping formatting byte for byte identical is not a hill worth dying on at all

  > Don't worry too much about formatting, comments, etc.

- **Dropped with it:** "yes, no untouched line changes, unknown layouts refused", every rule and check that existed for it, and the rules on which comment a removed entry owns, beyond what the library does. A first edit may reformat a file, and a comment may move or go.

### No backport to v0.2

- **Decided (the maintainer, 2026-12-30):** "Drop the v0.2 backport." It was the fix of `admin remove`.

### The comparison of libraries is closed

- **Decided (the maintainer, 2026-12-30):** "ok stop the spikes. We use v4."

### The undo of `cluster add` may take back someone else's edit

When `cluster add` fails after it wrote the settings, its undo puts `autark8s.yaml` back as it was. An edit someone saved in between goes with it ([#1899](https://github.com/a-h-i/autark8s/issues/1899), closed).

- **Decided (the maintainer, 2026-12-29):** "I am fine with accepting that gap, people usually won't be editing autark8s.yaml at the same time they are running cluster add."
- **What would reopen it:** someone loses an edit this way, or `cluster add` gets a slow step after it took the copy for the undo.
