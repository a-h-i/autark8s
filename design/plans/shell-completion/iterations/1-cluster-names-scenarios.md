Status: approved 2026-12-26

# Cluster names: scenarios

Iteration 1 of [the plan](../design.md#iterations).

**The commands:** `cluster talosconfig`, `cluster runtime-folder`, `cluster kubeconfig`, `cluster tofu`, `cluster sync`, `cluster bootstrap`, `cluster patch add` and `cluster prove public-reply`.

## Scenarios

**Tab offers the project's clusters**

- **Given** a project with the clusters `ci` and `production`
- **When** I press Tab where one of these commands takes its cluster
- **Then** I am offered `ci` and `production`, and no file names
- **Level:** the test of the built command, for each of the eight

**Tab offers the clusters the command would act on**

- **Given** I am in one project, and `--project` on the line names another
- **When** I press Tab where the cluster belongs
- **Then** I am offered the other project's clusters
- **Level:** the same test

**Tab outside a project is silent**

- **Given** a folder that is in no project
- **When** I press Tab where the cluster belongs
- **Then** I am offered nothing, and see no error
- **Level:** the same test

**Tab only looks**

- **Given** a project whose tools are pinned with mise
- **When** I press Tab where the cluster belongs
- **Then** no tool is run, and no runtime folder is made
- **Level:** the same test, with a `mise` that notes a call and an empty folder as the runtime folder

## How they are shown

- **One Go test of the built command** (`cli/autark8s/main_test.go`), which asks `autark8s __complete` as a shell does, in a fixture project.
- **A unit test of the package:** past the cluster, and when the names can't be listed, no name is offered. The lister, `topology.Clusters`, exists and has its own.
- **No separate acceptance test.** Each outcome fits in a line, and review reads the builder's test against the scenarios.
- **No live run:** everything new is computed by our own code, and the test runs it for real.
- **At acceptance:** `source <(autark8s completion bash)` in a project, then Tab after `autark8s cluster sync`.

## Not covered

- **What a command takes, prints and refuses:** it does not change, and the existing tests hold it.
- **What the shell does with the names,** such as narrowing them to what is typed: Cobra's scripts do that.
- **Flags before and after the name:** Cobra's, and [run for the plan](../findings.md#flags-work-in-every-position).
- **`cluster component add`:** [iteration 4](../design.md#iterations).
- **Loading completion into the shell:** delivery is its own iteration.
