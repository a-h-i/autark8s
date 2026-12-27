# Decisions

## Asking for a name

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`.

## Which names are offered

### The `hetzner host` commands offer every host

- **Decided (maintainer, 2026-12-27):** they offer every host of the project, as the `host` commands do.
- **Why:** "a host" then means one thing in every command, Tab opens no file, and the command says why it refuses one.
- **Rejected:** only the hosts in a `.hetzner` region.

### After `--`, no names are offered

- **Decided (maintainer, 2026-12-27):** one rule for every command, also for one that would take a name there, such as `host passphrase -- <host>` or `cluster sync -- <cluster>`.
- **Rejected:** still offering names in the commands that pass nothing on.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### The completion file's name

- **Decided (maintainer, 2026-12-26):** `.mise/conf.d/autark8s-completion.toml`.
- **Rejected:** `.mise/conf.d/autark8s.toml`. It shares its name with the tools' file, and reads as the place for any later setting.

### `cluster component add` takes the topology's clusters

- **Decided (maintainer, 2026-12-26):** like every other command, with a release note, in iteration 4.
- **Rejected:** a second kind for clusters that have a `kubernetes/` folder. "A cluster" would then have two meanings.
