Status: proposed

# `cluster component add`: scenarios

Iteration 4 of [the plan](../design.md#iterations). The [open questions](#questions-for-the-maintainer) are the maintainer's; the scenarios are written as if each recommendation is taken.

## Scenarios

**Tab offers the clusters**

- **Given** a project with the clusters `ci` and `production`
- **When** I press Tab after `autark8s cluster component add`
- **Then** I am offered `ci` and `production`, and not `settings`
- **Proof:** the existing test of the built command, which [finds the command itself](#a-cluster-command-without-completion-fails-the-test)

**Tab offers the components after the cluster**

- **Given** the same project, and `autark8s cluster component add ci` typed
- **When** I press Tab for the next argument
- **Then** I am offered the components that `--help` lists, each with its summary
- **Proof:** a unit test that the second argument gets the second kind and a third gets none, and one line in the test of the built command that finds `app:zot` with its summary

**A folder that is no cluster is refused, and nothing is written**

- **Given** a folder under `kubernetes/` with no topology file: `settings`, or a cluster's own folder
- **When** I add a component to it
- **Then** the command fails, says that the project has no such cluster and which topology file it looked for, and leaves every file as it was
- **Proof:** a unit test of adding a component, which compares the folder before and after. It fails today.

## A cluster command without completion fails the test

The test of the built command takes the `cluster` commands from the command tree by their usage line, `<cluster>`, and leaves `cluster component add` out by name. It changes to the form it has for hosts:

- **Every command under `cluster` that runs must offer the clusters,** unless the test names it as an exception, with the reason. `cluster add`, which takes a new name, is the only one.
- **`cluster component add` is no exception any more,** and joins the commands that must be among those found.
- **A command added later without completion fails,** also one whose usage says `<name>`, which the test misses today.

## What the command takes today

Run on 2026-12-27 with the CLI built from `main` at `c5d3954b`, in a copy of `fixture-projects/forgejo`. The usage is `autark8s cluster component add <cluster> <component>`: exactly two arguments, the cluster first.

**The cluster** is any path that exists below `kubernetes/` (`cli/internal/project/component.go:53`). The other `cluster` commands take the files `topology/clusters/<cluster>.yaml`.

| `<cluster>`                            | Today                                              | In this iteration         |
| -------------------------------------- | -------------------------------------------------- | ------------------------- |
| A topology file and a folder           | adds the component                                 | the same                  |
| A folder and no topology file          | adds the component                                 | refused                   |
| `settings`, `../topology`, `ci/apps`   | writes seven files for `app:zot`, then fails       | refused, nothing written  |
| A topology file and no folder          | refused: no `kubernetes` folder                    | the same                  |
| Neither                                | refused: no `kubernetes` folder                    | refused: no such cluster  |
| A topology file that is not valid YAML | adds the component, unless it reads the data disks | refused, as by the others |

**The component** is one of the 13 names the CLI carries (`component.List()` in `cli/internal/component/component.go`), such as `app:zot`. `--help` lists them with a summary each. They are compiled in, so offering them opens no file of the project and no secret.

## Questions for the maintainer

1. **Does completing the component belong in this iteration?** Recommended: yes. The names are harder to remember than a cluster's, and the approved design has them here. A trial build took about 15 lines: `completion.Names` takes one kind per position, and one new kind lists the components. Leaving it for later saves that, and leaves Tab offering file names after the cluster.
2. **Does Tab show each component's summary beside its name?** Recommended: yes. It costs one line, and a name such as `app:radar` says little. In bash the list then takes a line per component. Cluster and host names have no summary to show.
3. **Does Tab offer components the cluster already has?** Recommended: yes, all 13. Leaving them out means opening the cluster's files on Tab, which no completion does. Adding one again changes nothing, and the command says so.
4. **Is the refusal the one other commands give?** Recommended: yes, `the project has no cluster settings (<project>/topology/clusters/settings.yaml)`. A name with neither file nor folder gets it too, in place of today's `the project has no kubernetes folder for cluster ...`. A topology file that can't be read is refused as well.
5. **What of a real cluster with a layer that has no `kustomization.yaml`?** It also ends half-written: with `controllers/kustomization.yaml` deleted, adding `infra:cloudnative-pg` to `ci` changed `configs/` and then failed. Refusing non-clusters does not cure this. Recommended: not here, but an issue of its own, and #1439 closes with this iteration. The adopter must have removed a file that `cluster add` writes, and the error names it. The cure is to check every layer before the first write.

## How they are shown

- **No new test file, stub, fixture, container or live run.** `cli/autark8s/main_test.go`, `cli/autark8s/cmd/completion/completion_test.go` and `cli/internal/project/component_test.go` each grow. Nothing here changes what a host, VM or cluster runs.
- **No separate acceptance test.** Each outcome fits in a line, and review reads the builder's tests against the scenarios. Nothing enforces that beyond the review.
- **Tried in the trial build:** in bash 5.3 with bash-completion, Tab offered the clusters, then the components, and completed `infra:en` to `infra:envoy-gateway`, though bash splits words at `:`. zsh and fish were not tried.
- **At acceptance:** Tab after `autark8s cluster component add`, after the cluster and after `infra:e`, in a project; then `settings`, refused with a clean `git status`.
- **The release note** says, under `Changed`, that a cluster with no topology file is refused and that the adopter adds the file. Tab is a note under `Added`.

## Not covered

- **What earlier iterations built and their tests hold:** finding the project, silence outside one, that Tab runs no tool, and no names after `--`.
- **What the command does for a cluster:** the files it writes, an unknown component, one that needs another first. None of it changes.
- **Which components fit the cluster.** Tab offers one the command then refuses, such as `infra:openbao` without a data disk, as it does for hosts.
