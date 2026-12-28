# One owner for each rule about a project: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** each rule about a project's files has one owner in the CLI, so two commands never disagree on the same file, and no command writes from a file it did not understand.

**Tracked by:** [#1779](https://github.com/a-h-i/autark8s/issues/1779). Iteration 1 settles it for the names of clusters, hosts and vSwitches.

**Where it stands (2026-12-28):** the owners, the refusing rule and the order are decided. The pages answer one independent review, and wait for the maintainer's yes. Nothing is built. [#1699](https://github.com/a-h-i/autark8s/pull/1699) and [#1763](https://github.com/a-h-i/autark8s/pull/1763) have merged. Iteration 1 starts when [#1756](https://github.com/a-h-i/autark8s/pull/1756) and then [#1766](https://github.com/a-h-i/autark8s/pull/1766) have merged too.

| File                         | Holds                                                                                      |
| ---------------------------- | ------------------------------------------------------------------------------------------ |
| [design.md](design.md)       | The two diagrams, the owners, when a command refuses, what it prints, the order, the calls |
| [findings.md](findings.md)   | Every place a name comes in, the rules with more than one owner, the settings readers left |
| [decisions.md](decisions.md) | What the maintainer decided, and what was turned down                                      |

## Open questions

All are the maintainer's. Questions 1 and 6 hold up iteration 1.

1. **A cluster or host file whose name breaks the rule, such as `Ci.yaml`: what is its adopter told in iteration 1?** `cluster patch add` and `cluster signal list` take it today, though `autark8s check` refuses the file.
   - **Recommended:** the refusal says what a name may be, and `update` renames nothing. A release note says what holds the name: the file and its `name`, the files that list it, `autark8s.yaml`, the cluster's folders and secrets, the VMs and the OpenTofu state. So renaming the file is enough only for one that was never built. One that runs stays on the release before until it is rebuilt under a new name.
2. **Should `host add` refuse `all`, `hosts` and `localhost`?** The inventory refuses the whole project once such a host exists ([inventory.go:31](https://github.com/a-h-i/autark8s/blob/e9b4f879/cli/internal/ansible/inventory.go#L31)).
   - **Recommended:** yes, in iteration 2, from one list the inventory shares.
3. **A misspelt section of `autark8s.yaml`, such as `observabilty`: does it block or warn?** It belongs to no section, so no command can say that it does not use it.
   - **Recommended:** it blocks every command that reads settings, except the repair commands. Read as "no ingest", it is the fault [#1511](https://github.com/a-h-i/autark8s/issues/1511) describes.
4. **[#1511](https://github.com/a-h-i/autark8s/issues/1511) asks that a project that passes `check` today syncs as it does today.** The decision to refuse a problem in use breaks that where `check` misses the problem, such as a cluster that lists a host with no file.
   - **Recommended:** accept it, with a release note. In a full sync, OpenTofu refuses that project later anyway ([outputs.tf:94](https://github.com/a-h-i/autark8s/blob/e9b4f879/tofu/modules/topology/outputs.tf#L94)). `--files-only` and `--check` pass it today, and would not.
5. **[#1511](https://github.com/a-h-i/autark8s/issues/1511) also asks for the line of a problem, "as `check` does". Is the field enough?** `check` gives a line only for a YAML error, and the field for the rest.
   - **Recommended:** yes, the field. It is what `check` prints, and it finds the place. Lines would need the position of every value carried through the schema check, for `check` too.
6. **A file that was renamed by hand, so that `ci.yaml` says `name: other`: may every command refuse it?** `cluster sync`, `cluster patch add` and `vswitch add --cluster` take it today by its file's name. `autark8s check` and the host plays refuse it.
   - **Recommended:** yes, `host pull` and `host remove` for that host included, because either name may be the wrong one. The message gives both names, and the way out is one line by hand. A release note says so.
