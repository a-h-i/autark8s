# One owner for each rule about a project: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** each rule about a project's files has one owner in the CLI, so two commands never disagree on the same file, and no command writes from a file it did not understand.

**Tracked by:** [#1779](https://github.com/a-h-i/autark8s/issues/1779), which is iteration 1.

**Where it stands (2026-12-28):** the owners, the refusing rule and the order are decided. The pages wait for the maintainer's yes. Nothing is built. [#1699](https://github.com/a-h-i/autark8s/pull/1699) has merged. Iteration 1 starts when [#1756](https://github.com/a-h-i/autark8s/pull/1756) and then [#1766](https://github.com/a-h-i/autark8s/pull/1766) have merged too. [#1763](https://github.com/a-h-i/autark8s/pull/1763) changes `hetzner/host.go` too, and whichever comes second brings `main` in.

| File                         | Holds                                                                           |
| ---------------------------- | ------------------------------------------------------------------------------- |
| [design.md](design.md)       | The two diagrams, the owners, when a command refuses, what it prints, the order |
| [decisions.md](decisions.md) | What the maintainer decided, and what was turned down                           |

## Open questions

All are the maintainer's. None holds up iteration 1 except the first.

1. **A cluster or host file whose name breaks the rule, such as `Ci.yaml`: what is its adopter told in iteration 1?** `cluster patch add` and `cluster signal list` take it today, though `autark8s check` refuses the file.
   - **Recommended:** the refusal says what a name may be, and a release note says to rename the file and its `name`. `update` renames nothing: the name is also in folders, VM names and state.
2. **An `autark8s.yaml` that already holds a refused cluster name, such as `1ci`: what is it told in iteration 3?** No such cluster can exist, because its topology file fails the schema.
   - **Recommended:** the commands that use that section, and `check`, name the key, the rule and the way out: `autark8s observability set --cluster <name>` or `observability unset` for the ingest, a hand edit for `clusters.<name>`. Both commands must work on such a file. No step in `update`.
3. **Should the rule also refuse a name that is no DNS label:** one that ends in a dash, or is longer than 63 characters? The topology schemas allow both, and a cluster may have one.
   - **Recommended:** not in this plan. The ingest's cluster meets both rules, because its name becomes a host name. Tightening the schemas can refuse a running cluster.
4. **Should `host add` refuse `all`, `hosts` and `localhost`?** The inventory refuses the whole project once such a host exists ([inventory.go:31](https://github.com/a-h-i/autark8s/blob/f73f9e49/cli/internal/ansible/inventory.go#L31)).
   - **Recommended:** yes, in iteration 2, from one list the inventory shares.
5. **A misspelt section of `autark8s.yaml`, such as `observabilty`: does it block or warn?** It belongs to no section, so no command can say that it does not use it.
   - **Recommended:** it blocks every command that reads settings, except the repair commands. Read as "no ingest", it is the fault [#1511](https://github.com/a-h-i/autark8s/issues/1511) describes.
6. **[#1511](https://github.com/a-h-i/autark8s/issues/1511) asks that a project that passes `check` today syncs as it does today.** The decision to refuse a problem in use breaks that where `check` misses the problem, such as a cluster that lists a host with no file.
   - **Recommended:** accept it, with a release note. OpenTofu refuses that project later in the same sync ([outputs.tf:94](https://github.com/a-h-i/autark8s/blob/f73f9e49/tofu/modules/topology/outputs.tf#L94)).
