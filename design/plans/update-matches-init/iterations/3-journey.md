# Iteration 3: the builder's plan

Working file of the builder, removed before the merge. The scenarios are in [3-journey-scenarios.md](3-journey-scenarios.md).

## Files

| File                                               | Holds                                                                                                                                                                                                                                                       |
| -------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `tests/update-journey/oldest-supported`            | `v0.1.0`, the one statement of the oldest supported version                                                                                                                                                                                                 |
| `tests/update-journey/make/<version>`              | An executable that makes the project in that version's commands. A version uses the newest one at or below it, so `make/v0.2.0` serves v0.2.0 and the working tree. Version-specific commands and the components chosen are here, not in the journey's code |
| `tests/update-journey/inputs.sh`                   | The values both `make` files and the steps use: names, zone, state bucket, dummy credentials                                                                                                                                                                |
| `tests/update-journey/v0.2.0/NN-*.sh`              | The manual steps, one script per note that changes files                                                                                                                                                                                                    |
| `cli/updatejourney/`                               | The program, beside `gendocs` and `genflows`: `internal/update` and its fake releases can only be driven from inside `cli/`. Parts: versions and folder guards, edits, conflict resolution, pins, comparison, network guard                                 |
| `cli/internal/update/`                             | The repair steps under v0.2.1, with their tests                                                                                                                                                                                                             |
| `mise.toml`                                        | `mise run update-journey [--seed <n>]`                                                                                                                                                                                                                      |
| `.github/workflows/update-journey.yaml`, `ci.yaml` | The job, called by path like the others, and required by `gate`                                                                                                                                                                                             |

## How it works

- **Versions.** Published releases come from GitHub. The latest is the highest one whose notes are in `docs/releases/`, so a release branch does not aim at a newer line. In progress is every registered snapshot above it, or else the next patch.
- **Project.** Three clusters: one at Route 53 with nearly every component, one at Azure DNS, one with no provider. The repository is on github.com. No Forgejo.
- **Edits.** Each kind is a rule for finding a place, not a file name: an own app, a patch, a changed value, a comment, an own alert, an own tool, an own text file. The seed picks kinds, places and values. The places beside changed lines are found by diffing the two versions' untouched projects. One own list item always goes where a release inserts an item in a file it merges, so the first leg conflicts. The run prints its seed, its edits and its conflicts.
- **Conflicts** are resolved by one rule: the release's side, plus the lines the adopter added. The fresh project gets its edits by each edit's own rule, never from the resolved file, so a wrong resolution shows as a difference.
- **First leg:** the released CLI runs `update --to <latest>`, which hands off to the latest release's CLI, as for an adopter.
- **Second leg:** `update.Run` from the working tree, as the version in progress, with fake releases that answer the real digests of the latest release. `mise lock` runs for real, with the unreleased CLI's pin swapped for the latest release's while it runs.
- **Pins.** On each side only that side's own version and digests become a placeholder. A pin left behind keeps its old value and shows as a difference, so nothing is masked before it is checked.
- **Comparison.** YAML and TOML as data, comments as a sorted list, everything else by bytes. Secrets: both decrypt, with the same keys and recipients. Excused: the random values `design.md` lists. No image version is excused: the project has no starter app that pins its own, so a new pin `raise.go` does not know is a difference.
- **Network guard.** Every command runs behind a local proxy that lets through only the hosts needed to download and verify. A call to any other host, a DNS provider above all, is refused and fails the journey with the host's name. `cluster sync` is run with `--files-only` or `--check` as well.
- **Cache.** `~/.cache/autark8s-update-journey`, on disk and under `$HOME`: release archives, mise's data, OpenTofu's providers. Only the tools the project needs to be made and updated are installed, not all 5.5 GB. CI keys it on the lock files and `oldest-supported`.

## Steps

Each ends in a commit.

1. `oldest-supported`, `make/`, the network guard and the older project. Without network and cache it says the older project could not be made.
2. The first leg with v0.2.0's scripts and the folder guards. The report on v0.2.0 matches the walk's list.
3. The second leg and the comparison. It fails on exactly what v0.2.0 left behind.
4. The repair steps, test first, until the working tree's arrival is clean.
5. Edits and conflicts by seed. Three seeds pass, and one seed twice gives the same edits.
6. The CI job.
7. Break it on purpose, as the table says. Then remove the replaced test.
8. The pages, and the plan cut to iteration 4.

## The repair steps, under v0.2.1

Each replaces only text exactly as a release shipped it, so an edited line stays, and changes nothing the second time.

- `AGENTS.md`: the shipped links to v0.1's docs.
- `autark8s.yaml`, `mise.toml`: the shipped comments. `outputs.tf`: the shipped description.
- `repo.known_hosts`: written from the CLI's embedded keys, only when `repo.url` is on github.com and the key is missing.
- **The unused providers:** in a root without `dns.tf`, remove the shipped `aws` or `azurerm` block and its lock entry, only when the block is as shipped, no other file of the root names the provider, and the root calls no module but the platform's.

## How each scenario is shown

| Scenario                         | Shown by                                                                                                               |
| -------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| Oldest to main                   | the run, locally and in CI                                                                                             |
| The adopter's work survives      | the comparison with a fresh project holding the same edits, at both arrivals; the run's conflict count is at least one |
| A failed run can be repeated     | one seed twice, the edit lists and edited trees equal; a unit test of the edits                                        |
| A starter changes without a step | a new alert in a starter, run by hand: the file is named                                                               |
| The step is added                | the same with a step: passes, no test edited                                                                           |
| A version is raised              | a raised collection: passes                                                                                            |
| Manual steps are found           | the output lists v0.2.0's scripts in order; a unit test on a folder                                                    |
| A manual step is forgotten       | one script removed: reported at v0.2.0, and the journey fails if it is still there at main                             |
| A script fails                   | unit tests, and a run by hand; the same for a non-executable file and a folder for no version                          |
| No network, no cache             | a run with the proxy refusing everything and an empty cache                                                            |

## What could bite

- The unreleased CLI is not on GitHub, so `mise lock` can't resolve it. The swap above is the least proven part, and step 3 tries it first.
- `mise.lock` may differ by when a tool was locked, not only by version. Then I stop and say so; I excuse nothing new.
- GitHub's rate limit: the token is passed on, never printed.
- A project inside this checkout would inherit its `mise.toml`, so projects are made in the cache folder.

## Tests it replaces

Only one today: `TestAnUneditedProjectUpdatedToV021HasANewProjectsHostAlerts`. The first leg runs the _released_ v0.2.0 CLI, so the journey never runs the working tree's copy of the steps for v0.2.0 and before. Their tests (`host_alerts_merge_test.go`, `lgtm_merge_test.go`, `dashboards_test.go`) stay.

## Not covered

- A project that goes from v0.1.0 straight to the working tree in one update.
- A project that leaves `dns.tf` after its update to v0.2.1 keeps the unused provider: that belongs in `cluster sync`.

## Pages

`design/` gets how the journey works, with its decisions. `docs/contributing/`: `testing.md`, `test-writing-guide.md`, `release-flow.md` (section 6), `layout.md`. A release note for what v0.2.1's `update` now repairs.
