Status: approved 2026-12-26

# Delivery: scenarios

Iteration 2 of [the plan](../design.md#delivery-through-mise). What it rests on was [run in containers](../findings.md#the-planned-file-in-containers).

**The completion file:** every project gets one new mise config file, in its `.mise/conf.d/` folder. mise reads it by itself, and it is what makes Tab work:

```toml
[settings]
experimental = true

[completions]
autark8s = "autark8s completion {shell}"
```

`min_version` in the project's `.mise/autark8s.toml`, the file that pins the tools, rises with it to 2026.12.18.

## Scenarios

**Tab works in a new project, with nothing to set up**

- **Given** a project that `autark8s init` made, with the clusters `ci` and `production`, and a shell that activates mise and has no line about autark8s in its files
- **When** I go into the project, type `autark8s cluster sync` and press Tab
- **Then** I am offered `ci` and `production`
- **Level:** a podman container test with the real mise, at the project's minimum version, and a real Tab in bash, zsh and fish

**An existing project gets it from `autark8s update`**

- **Given** a project on an earlier release
- **When** I run `autark8s update`
- **Then** the project has the completion file and the raised `min_version`, as a new project has
- **Level:** the [update journey](../../../../docs/contributing/update-journey.md), as it is. It compares an updated project with a new one, and fails on any difference in their files

## How they are shown

- **One new test,** the container's. It takes the completion file from what `autark8s init` wrote, never from a copy of its own. It uses the CLI built from the checkout, since the release a new project pins may not complete cluster names yet.
- **No unit test:** nothing is newly computed. `init` writes the completion file with fixed content, and `update` [writes it whole](../decisions.md#autark8s-owns-the-completion-file).
- **No separate acceptance test.** Each outcome fits in a line, and review reads the tests against the scenarios.
- **No live run on a host or a cluster:** nothing there changes, and the container runs the real mise and the real shells.
- **At acceptance:** the container test's output for the three shells, and the release note.

## What ships with it, without a scenario

- **A release note** under `Changed`, since [the higher minimum is no breaking change](../decisions.md#delivery-ships-in-a-patch-release-second). It names mise 2026.12.18, says to update mise before taking the release, on every machine and in CI, says that bash needs bash-completion, and says that `experimental` is on and [how to turn it off](../decisions.md#experimental-is-accepted-with-what-else-it-turns-on).
- **The note on cluster names** (`docs/releases/unreleased/cluster-name-completion.yaml`) tells the adopter to load the script themselves. That paragraph goes if both ship in one release.
- **The pages:** the minimum version and what each shell needs in [setting up a workstation](../../../../docs/runbooks/set-up-a-workstation.md), and the exception for the completion file in [mise.md](../../../mise.md).

## Not covered

- **An older mise is refused:** mise does that from `min_version`, as it does today. `update` already stops at `mise lock` and goes on with `--continue`, and [the release note is enough](../decisions.md#the-release-note-is-enough-for-an-older-mise).
- **bash without bash-completion:** the error on Tab is [accepted](../decisions.md#bash-without-bash-completion-shows-an-error-on-tab).
- **What mise does with the completion file,** such as following the project's version and dropping the completion outside the project: mise's.
- **Which names Tab offers:** iteration 1's tests.
- **Shims without `mise activate`:** nothing completes there. The set-up page gives the command to run once.
- **macOS:** no run here has shown it. The container test runs on Linux only.
- **The whole `autark8s update` started with an older mise:** the journey runs with one that is new enough.
