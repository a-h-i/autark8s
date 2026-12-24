Status: approved 2026-12-24

# Two projects never share a cluster's files

Iteration 2 of [the plan](../design.md#2-two-projects-never-share-a-clusters-files).

## Scenarios

**Two projects with a cluster of the same name each keep their own files**

- **Given** two projects in different folders, both called `my-project`, each with a cluster `demo`
- **When** I make a kubeconfig for `demo` in one, then in the other, with or without `--oidc`
- **Then** each project has its own file, and the first still reaches the first project's `demo`

**A folder says which project it belongs to**

- **Given** a project at `/home/user/my-project` with a cluster `demo`
- **When** a command makes the folder for `demo`'s files
- **Then** the folder is `autark8s/my-project/<path-hash>/demo`, and `project.txt` under `<path-hash>` holds `/home/user/my-project`

## How they are shown

Each outcome fits in a line, so no separate acceptance test is written: the builder's unit tests in `cli/internal/runtimedir` state it, and review reads them against the scenarios. `Cluster` runs whole, with `base` swapped ([decided](../decisions.md#unit-tests-show-it-and-no-live-run)). `Proven live: no`, and the reason names these tests.

| Test                                        | What it holds                                                                                                                           |
| ------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `TestTwoProjectsNeverShareAClustersFolder`  | Two roots with the same last part and one cluster name give two folders. So does one link, pointed at one project and then at the other |
| `TestTheFolderNamesItsProject`              | The whole path of the folder, and `project.txt` with the project's resolved path and a newline                                          |
| `TestEveryLevelOfTheFolderIsTheOwnersAlone` | Every level, there with 0755 before, is 0700 afterwards, and `project.txt` is 0600                                                      |
| `TestTheProjectNameIsSafeInAPath`           | The pure rule for the name: a `-`, a space, a `:`, a `;`, a comma, letters outside ASCII, and more than 64 bytes                        |
| `TestThePathHashIsTheStartOfThePathsSHA256` | The pure rule for the hash: a known path gives its known 16 digits                                                                      |

## An adopter's old files

The update leaves the files in `autark8s/<cluster>/` as they are, and the new CLI no longer reads them. A shell opened before the update goes on using the old file until its `eval` or `export` is run again. The `Fixed` note gives the steps ([the design](../design.md#an-adopter-who-upgrades)). There is no code for it, so review reads the note against the design.

## Not covered

- **`--oidc`** has no test of its own for the levels: it uses the same rule, and review reads it.
- **The tmpfs check and the RAM disk on macOS** do not change, and keep their tests.
