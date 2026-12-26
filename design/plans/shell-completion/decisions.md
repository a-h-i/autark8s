# Decisions

## How a command gets its completion

### A closure over typed kinds, set as `ValidArgsFunction`

- **Decided (maintainer, 2026-12-26):** a shared package builds the function from typed kinds, and the command sets it: `ValidArgsFunction: completion.Names(completion.Cluster)`.
- **Known weakness:** no other code can read which kind an argument is. The iteration that turns the question for a forgotten name into a choice from the list adds a readable value, not before.
- **Rejected:** the kind in `cmd.Annotations`, or inferred from the command's name. Both are strings: a misspelled kind compiles and completes nothing.
- **Rejected:** one declaration that sets the usage, the count, the completion and the check together. It is more layer than the need.

### The count stays in Cobra's `Args`

- **Decided (maintainer, 2026-12-26):** each command keeps its `Args`. Cobra gives the completion the arguments typed so far, so nothing declares a count a second time.

### The usage, the question and the refusal are not shared

- **Decided (maintainer, 2026-12-26):** the `Use` strings, `clusterName` and the refusal of a missing cluster stay untouched.
- **Why:** for clusters a shared check would refuse nothing that reading the file does not refuse already.

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### The first is the package and cluster names

- **Decided (maintainer, 2026-12-26):** the package with the cluster kind and its lister, and one `ValidArgsFunction` line on each of the eight cluster commands. Hosts, nodes, flag values and the rest are later iterations.

### Delivery goes through mise's `[completions]`

- **Decided (maintainer, 2026-12-26):** a project declares the completion in mise's `[completions]`. The minimum mise version rises, and `experimental` is turned on.
- **Objection (the planning session's lead):** what is experimental in mise may change or be removed in any release, and `[completions]` is 11 days old.
- **Rejected:** an enter hook in `.mise/autark8s.toml`. The lead and the spike recommended it, since it works at today's minimum version without `experimental`. Its costs: it runs a script of ours in the adopter's shell, and leaving the project does not undo it.
- **Rejected:** the `packslip:` backend. It needs signed release manifests and another backend for the CLI in every project.

### Delivery ships in a patch release, second

- **Decided (maintainer, 2026-12-26):** delivery is iteration 2 and ships in a patch release. Its release note names the new minimum mise version, 2026.12.18, as v0.2.0 did for 2026.12.5.
- **What it means:** an adopter with an older mise upgrades it before the project loads.
- **Raised and settled:** whether the higher minimum is a breaking change. The maintainer's reading is that it is a dependency update.

### `cluster component add` takes the topology's clusters

- **Decided (maintainer, 2026-12-26):** like every other command, with a release note, in iteration 4.
- **Rejected:** a second kind for clusters that have a `kubernetes/` folder. "A cluster" would then have two meanings.
