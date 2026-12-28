# The other names: build plan

The builder's working file for [the scenarios](6-other-names-scenarios.md).

## Steps

1. **Refusals of `sync` and `delete`** move to `hetzner.CheckSyncable` and `hetzner.CheckDeletable` (refactor, held by a test of the commands' messages written first).
2. **The filter** in `completion.offer` widens; `TestOnlyNamesTheSchemasAllowAreOffered` becomes `TestOnlyNamesNoShellReadsAsCodeAreOffered`.
3. **Admins and roots:** `completion.Admin`, `completion.Root`, `tofu.Roots`.
4. **vSwitches:** `completion.Switch`, `SyncableSwitch`, `DeletableSwitch`, `topology.VSwitchNames`.
5. **Signals:** `completion.AddSignals`, `RemoveSignals`, `topology.SignalNames`.
6. **The walk** over every argument of every usage line, in `cli/autark8s/cmd/`.
7. **Pages:** the project model, a release note; the plan's iteration 6 cut.

## What could bite

- A broken file: its name is left out, and `delete` offers none (step 4). A broken cluster file offers no signal (step 5).
- `tofu/` missing, `.terraform/` full of module copies (step 3).
- A cluster named `logs`; a signal already typed (step 5).

## Choices this plan makes

- A symlinked folder under `tofu/` is not offered: the walk follows no link below `tofu/`.
