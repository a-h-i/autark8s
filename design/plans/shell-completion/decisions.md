# Decisions

## Asking for a name

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`.

## Flag values

### A repeated flag offers no name again

- **Decided (maintainer, 2026-12-28):** after `cluster add mon --host atlas --host`, Tab offers `borealis` and not `atlas`. The flag itself is still offered. It holds for `cluster add --host`, `vswitch add --cluster`, and `check --only` and `--skip`.
- **Why:** `cluster add` and `vswitch add` refuse a name given twice, and `host configure` already offers no host twice.
- **Its cost:** `host remove --move` and `--destroy` still offer a VM again, so flags differ until those follow.
- **Rejected:** offering every name each time. Tab would offer what the command then refuses.

### `--degraded` and `--storage-pool` are not completed

- **Decided (maintainer, 2026-12-28):** `host prove mirror --degraded` and `cluster add --storage-pool` are named exceptions, although the project's files know both values.
- **Why:** `--degraded` is typed once after a drive fails, and `--storage-pool` has a default, `vms`.
- **Its cost:** a drive's long id, such as `ata-EXAMPLE_HDD_6TB_S0000002`, is still copied by hand from the host file.
- **Rejected:** completing them. A drive's id has capitals and underscores, which the filter on offered names refuses, so it needs a second pattern. `--storage-pool` has to read another flag first.
- **What would change it:** someone who misses it while replacing a drive. `--degraded` would then come first.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### The completion file's name

- **Decided (maintainer, 2026-12-26):** `.mise/conf.d/autark8s-completion.toml`.
- **Rejected:** `.mise/conf.d/autark8s.toml`. It shares its name with the tools' file, and reads as the place for any later setting.
