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

### Delivery goes through mise

- **Decided (maintainer, 2026-12-26):** completion reaches the adopter through mise, as an iteration of its own. The route is [open](questions.md).
