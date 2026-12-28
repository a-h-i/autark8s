# Decisions

## Asking for a name

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`.

## Flag values

Open, for the maintainer, with the approval of [the scenarios](iterations/5-flag-values-scenarios.md).

### Does a repeated flag offer a name again?

- **The question:** after `cluster add mon --host atlas --host`, does Tab still offer `atlas`? It concerns `cluster add --host`, `vswitch add --cluster`, and `check --only` and `--skip`.
- **Recommended:** no. `cluster add` and `vswitch add` refuse a name given twice, and `host configure` already offers no host twice.
- **Its cost:** a few lines in the completion package and one unit test. `host remove --move` and `--destroy` still offer a VM again, so flags differ until those follow.
- **The alternative:** offer every name each time. It saves those lines, and offers what the command then refuses.

### Are `--degraded` and `--storage-pool` completed?

- **The question:** the project's files know both values: the drives of the host's system array, and the volume groups of the first `--host`.
- **Recommended:** no, both are named exceptions. `--degraded` is typed once after a drive fails, and `--storage-pool` has a default, `vms`.
- **Its cost:** a drive's long id, such as `ata-EXAMPLE_HDD_6TB_S0000002`, is still copied by hand from the host file.
- **The alternative:** complete them. A drive's id has capitals and underscores, which the filter on offered names refuses, so it needs a second pattern. `--storage-pool` has to read another flag first.
- **What would change it:** someone who misses it while replacing a drive. `--degraded` would then come first.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### The completion file's name

- **Decided (maintainer, 2026-12-26):** `.mise/conf.d/autark8s-completion.toml`.
- **Rejected:** `.mise/conf.d/autark8s.toml`. It shares its name with the tools' file, and reads as the place for any later setting.
