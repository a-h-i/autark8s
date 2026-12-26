# Decisions

## Asking for a name

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### Delivery goes through mise's `[completions]`

- **Decided (maintainer, 2026-12-26):** a project declares the completion in mise's `[completions]`. The minimum mise version rises, and `experimental` is turned on.
- **Objection (the planning session's lead):** what is experimental in mise may change or be removed in any release, and `[completions]` is 11 days old.
- **Rejected:** an enter hook in `.mise/autark8s.toml`. The lead and the spike recommended it, since it works at today's minimum version without `experimental`. Its costs: it runs a script of ours in the adopter's shell, and leaving the project does not undo it.
- **Rejected:** the `packslip:` backend. It needs signed release manifests and another backend for the CLI in every project.

### Delivery ships in a patch release, second

- **Decided (maintainer, 2026-12-26):** delivery is iteration 2 and ships in a patch release. Its release note names the new minimum mise version, 2026.12.18, as v0.2.0 did for 2026.12.5.
- **What it means:** an adopter with an older mise upgrades it before the project loads.
- **Raised and settled:** whether the higher minimum is a breaking change. The maintainer's reading is that it is a dependency update.

### autark8s owns the completion file

- **Decided (maintainer, 2026-12-26):** the new file in the project's `.mise/conf.d/`, which declares the completion, is autark8s's. `autark8s update` writes it whole each time, as it does `.mise/autark8s.toml`.
- **An adopter who wants it off** says so in `mise.toml`, which wins over it.
- **Rejected:** adding it once and leaving it to the adopter. A later fix to it would have to merge with their edits.

### bash without bash-completion shows an error on Tab

- **Decided (maintainer, 2026-12-26):** accepted. The set-up page and the release note name bash-completion.
- **Rejected:** leaving bash out of the completion file. bash users who have bash-completion would then get nothing.

### The release note is enough for an older mise

- **Decided (maintainer, 2026-12-26):** the note says to update mise first. `autark8s update` gets no check of mise's version, and no issue is filed for one.
- **What it means:** an update started with an older mise stops at `mise lock`. mise refuses the `--continue` and `--abort` commands it prints until mise is updated.

### `experimental` is accepted with what else it turns on

- **Decided (maintainer, 2026-12-26):** `experimental = true` stays, with [what it turns on by itself](findings.md#the-planned-file-in-containers). The release note gives the way out: `experimental = false` in `mise.toml`, which also turns this completion off.

### `cluster component add` takes the topology's clusters

- **Decided (maintainer, 2026-12-26):** like every other command, with a release note, in iteration 4.
- **Rejected:** a second kind for clusters that have a `kubernetes/` folder. "A cluster" would then have two meanings.
