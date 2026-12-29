# Decisions

## Asking for a name

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### The completion file's name

- **Decided (maintainer, 2026-12-26):** `.mise/conf.d/autark8s-completion.toml`.
- **Rejected:** `.mise/conf.d/autark8s.toml`. It shares its name with the tools' file, and reads as the place for any later setting.
