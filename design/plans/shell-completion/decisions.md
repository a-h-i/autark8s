# Decisions

## Asking for a name

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`.

## The other names

### One filter on names, for every kind

- **Decided (maintainer, 2026-12-28):** the filter of #1649 is widened to letters of both cases, digits, `-`, `_`, `.`, `@` and `/` at any depth. None of them means anything to a shell.
- **Why:** an admin may be `Ada` or `bob@example.org`, and a root `net/edge_1`. One filter stays the one place that keeps shell code out of Tab.
- **Its cost:** it no longer checks a name against the schemas. A cluster file named `Ci.yaml` is offered. Some commands refuse it, and `cluster signal list` and `cluster patch add` take it, as they do when it is typed.
- **Rejected:** a rule for each kind. Shell code would then be kept out in several places. Also rejected: the filter as it was, which leaves out `Ada` without a word.

### A root has a `state.sops.yaml`

- **Decided (maintainer, 2026-12-28):** Tab offers only the folders under `tofu/` that have the file.
- **Why:** `autark8s tofu` refuses any other folder.
- **Its cost:** a new root is offered once it has the file.
- **Rejected:** every folder under `tofu/`, such as `clusters` and `modules`.

### Only the vSwitches and signals that fit

- **Decided (maintainer, 2026-12-28):** the `hetzner vswitch` commands offer the vSwitches they would take, `cluster signal add` the signals the cluster does not send yet, and `cluster signal remove` those it sends. Tab reads the project's files for it, and never Robot or a secret.
- **Its cost:** Tab opens the vSwitch or cluster file, and a broken one offers nothing. Hosts and components are still offered whether they fit or not, so the kinds differ.
- **Rejected:** every vSwitch and signal, as for hosts and components. Tab would offer what the command then refuses or leaves alone.

### `admin add` offers no names

- **Decided (maintainer, 2026-12-28):** its `<name>` is a named exception, as a new name.
- **Why:** it also takes an admin who gets a second kind of key, but offering the admins would suggest that the name has to exist.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### The completion file's name

- **Decided (maintainer, 2026-12-26):** `.mise/conf.d/autark8s-completion.toml`.
- **Rejected:** `.mise/conf.d/autark8s.toml`. It shares its name with the tools' file, and reads as the place for any later setting.
