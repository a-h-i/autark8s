# One owner for each rule about a project: decisions

All were decided by the maintainer on 2026-12-28: the owners, the refusing rule and the order from an independent read-only review of `cli/` at `4b585e42`, and the names and the messages from the open questions of this plan.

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

### A bad file name is refused, and a person renames it

- **Decided (the maintainer, 2026-12-28):** a cluster or host file whose name breaks the rule, such as `Ci.yaml`, is refused, and the message says what a name may be. `update` renames nothing. A release note says to rename by hand, and what holds the name ([design.md](design.md#a-cluster-that-runs-under-a-refused-name)).
- **Applied (the lead, 2026-12-28):** to vSwitch files too, which share the grammar, and to every command, `host remove` included.
- **Why:** the name is also in folders, secrets, VMs and state, so a rename of the file alone breaks a cluster that runs.
- **Rejected:** a rename step in `update`. It can't change the names of VMs that run.

### A file that says another name is refused by every command

- **Decided (the maintainer, 2026-12-28):** `ci.yaml` with `name: other` is refused, by `host pull` and `host remove` for that host too. The message gives both names, and a release note says so.
- **Applied (the lead, 2026-12-28):** to every file a command takes a fact from, such as a cluster `host remove` reads, and, for names known when the command starts, before any state is read. A destination typed at the prompt is checked when it is typed.
- **Why:** either name may be the wrong one, and the way out is one line by hand.

### `host add` refuses `all`, `hosts` and `localhost`

- **Decided (the maintainer, 2026-12-28):** in iteration 2, from one list the inventory shares.
- **Why:** the inventory refuses the whole project once such a host exists ([inventory.go:31](https://github.com/a-h-i/autark8s/blob/b255d1f3/cli/internal/ansible/inventory.go#L31)).

## Refusing

### A command is refused for what it uses, and warned about the rest

- **Decided (the maintainer, 2026-12-28):**
  - A command states what it uses, and `topology` decides whether a finding blocks it.
  - A problem in what it uses refuses before anything is written.
  - A problem elsewhere gives one warning line that points at `autark8s check`.
  - Repair commands ask for the lenient read by name: `host remove`, `host pull`, the refresh in `hetzner vswitch sync`, `admin remove`, `repo set`, `observability unset` and `update`.
  - `check` lists every failure. Tab stays best effort.
- **Why:** a refusal for any problem anywhere locks out the person who is repairing the project. Silence writes files from a project nobody understood.
- **Rejected:** every command loads and checks the whole project first. Simpler for callers, but an unrelated mistake stops every command. Reopen for an explicit audit of a whole project.
- **Rejected:** a flag that skips validation. It says nothing about what is still checked.

### A misspelt section of `autark8s.yaml` blocks

- **Decided (the maintainer, 2026-12-28):** a section the schema does not know, such as `observabilty`, blocks every command that reads settings, except the repair commands.
- **Why:** it belongs to no section, so no command can say that it does not use it. Read as "no ingest", it is the fault [#1511](https://github.com/a-h-i/autark8s/issues/1511) describes.

### A project that passes `check` today may stop syncing

- **Decided (the maintainer, 2026-12-28):** accepted, with a release note, where `check` misses the problem, such as a cluster that lists a host with no file. This sets aside what #1511 asks to keep.
- **Why:** in a full sync, OpenTofu refuses that project later anyway ([outputs.tf:94](https://github.com/a-h-i/autark8s/blob/b255d1f3/tofu/modules/topology/outputs.tf#L94)). `--files-only` and `--check` pass it today, and will not.

### A finding gives the field, not the line

- **Decided (the maintainer, 2026-12-28):** the field is enough. The line that #1511 asks for is waived.
- **Why:** `check` itself gives a line only for a YAML error, and the field for the rest.
- **Rejected:** a line for every problem. The position of every value would have to be carried through the schema check.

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
