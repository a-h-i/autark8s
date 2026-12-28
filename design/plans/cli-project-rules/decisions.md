# One owner for each rule about a project: decisions

All five were decided by the maintainer on 2026-12-28, from an independent read-only review of `cli/` at `4b585e42`.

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
