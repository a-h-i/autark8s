# One `autark8s` command: decisions

The design's decisions are in [design.md](design.md); this file keeps the alternatives it rejected.

## Rejected alternatives

- **One command per script:** rejected. It moves the scripts' names into the CLI and keeps the flows as long as they are.
- **Verb first (`autark8s add cluster`, `autark8s sync cluster`):** rejected. The verbs multiply as the scripts move in, and nothing lists what can be done to one cluster.
- **The Git host's keys in a file of their own (`kubernetes/settings/git-known-hosts`) beside a hand-edited `repo-vars.yaml`:** rejected. Two files, and no single owner of the repository's settings.
- **`init` writing GitHub's keys into the project:** rejected. A rotation of GitHub's keys would break every project until each is edited; the release's copy stays current.
- **A state backend as a `backend:` field beside flat fields:** rejected. Which fields are valid would depend on another field's value.
- **State only per cluster, with no project default:** rejected. Most projects use one bucket, and every cluster would ask again.
- **The tool list embedded in the CLI, or the CLI checking the tools' versions itself:** rejected. The first rebuilds what mise does; the second loses `mise.lock`.
- **The scripts kept as scripts the CLI runs:** rejected. Their dependencies, flags and errors stay separate from the CLI's.

- **Inlining the dependency pins in every project:** rejected. A release-pinned include lets the updater move one reference while preserving project overrides.

## Host unlock and inventory

[`host unlock`](../../../cli/internal/unlock/unlock.go) uses a Go PTY to run SSH. The Python helper has been retired.

For generated inventory, keep the temporary directory and let Go write `hosts.yaml`. A playbook stand-in can inspect it without adding a public command. Share cluster validation with `check --only topology-schema` so both paths reject duplicate VM names across pools in the same cluster. The old inventory could silently omit both control planes. Different clusters can reuse a node name.

## Hetzner auction support

[Decision on #444](https://github.com/a-h-i/autark8s/issues/444#issuecomment-7898298677) (2026-12-21). Choosing a server is part of provisioning for Hetzner adopters. The quickstart already recommends the watcher and we maintain it. Shipping it separately would add setup work for adopters without removing that maintenance. Keep the feature in the CLI when the archive goes away.

## Archive retirement

The CLI pins its own release. Development init alone accepts an explicit repository root with `--checkout`. The CLI owns the versions of the tools it runs, in the starter's `mise.toml.tmpl` alone, and they win over a project's deliberate changes; the project's own tools and settings stay. Renovate moves a tool shared with this repository's `mise.toml` in both, in one pull request, so projects run what we build and test with. The v0.2.0 snapshot owns the move with `EmbeddedTools`, and every later release inherits it. The updater asks the snapshots for each step’s layout before locking, and for the actual branch endpoint’s before requesting a legacy archive. It removes the starter’s comments about the archive, rewrapped or lightly edited ones too, and leaves any comment that says something else. Earlier v0.2.0 candidates run their own verified CLI when targeted and never occur as intermediate steps. Migrating removes the complete obsolete tool definition even when customized. Conflicting live pins still block the update.

Keep the Bash network comparator in repository helpers because it independently checks per-VM addresses. Keep the sample and userscript together in `cli/internal/hetzner/auction/`. Documentation links use release tags, so older links still resolve in the original releases.
