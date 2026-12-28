# Decisions

## Asking for a name

### A name that is asked for is still required

- **Decided (maintainer, 2026-12-26):** the name is required. Asking for it in a terminal is a convenience for a forgotten one.
- **Later:** the question may become a choice from the list, of several for `host configure`.

## `cluster component add`

### Tab offers the component too, with its summary

- **Decided (maintainer, 2026-12-27):** in iteration 4, together with the cluster. The components are compiled into the CLI, so Tab opens no file for them.
- **Rejected:** the cluster alone. Tab would offer file names where the component belongs.
- **Rejected:** names without the summary. A name such as `app:radar` says little.

### Every component is offered

- **Decided (maintainer, 2026-12-27):** also one the cluster already has. Adding it again changes nothing, and the command says so.
- **Rejected:** leaving out what the cluster has. Tab would have to open the cluster's files, which no completion does.

### It refuses as the other `cluster` commands do

- **Decided (maintainer, 2026-12-27):** `the project has no cluster settings (<project>/topology/clusters/settings.yaml)`, also for a name with no folder under `kubernetes/`. A topology file that can't be read is refused as well.

### A layer with no `kustomization.yaml` is fixed on its own

- **Decided (maintainer, 2026-12-27):** in [#1612](https://github.com/a-h-i/autark8s/issues/1612), not in iteration 4. #1439 closes with iteration 4.

## The iterations

### Small, and each ships alone

- **Decided (maintainer, 2026-12-26):** each iteration is shippable on its own in a patch release, and none holds another up.

### The completion file's name

- **Decided (maintainer, 2026-12-26):** `.mise/conf.d/autark8s-completion.toml`.
- **Rejected:** `.mise/conf.d/autark8s.toml`. It shares its name with the tools' file, and reads as the place for any later setting.

### `cluster component add` takes the topology's clusters

- **Decided (maintainer, 2026-12-26):** like every other command, with a release note, in iteration 4.
- **Rejected:** a second kind for clusters that have a `kubernetes/` folder. "A cluster" would then have two meanings.
