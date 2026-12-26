Status: draft

# Delivery: scenarios

Iteration 2 of [the plan](../design.md#delivery-through-mise). What it rests on was [run in containers](../findings.md#the-planned-file-in-containers).

## Scenarios

**Tab works in a new project, with nothing to set up**

- **Given** a project that `autark8s init` made, with the clusters `ci` and `production`, and a shell that activates mise and has no line about autark8s in its files
- **When** I go into the project, type `autark8s cluster sync` and press Tab
- **Then** I am offered `ci` and `production`
- **Level:** a podman container test with the real mise, at the project's minimum version, and a real Tab in bash, zsh and fish

**An existing project gets it from `autark8s update`**

- **Given** a project on an earlier release
- **When** I run `autark8s update`
- **Then** the project has what a new one has for completion
- **Level:** the [update journey](../../../../docs/contributing/update-journey.md), as it is. It compares an updated project with a new one, and fails when a file is only in the new one

## How they are shown

- **One new test,** the container's. It takes the file from what `autark8s init` wrote, never from a copy of its own. It uses the CLI built from the checkout, since the release a new project pins may not complete cluster names yet.
- **No unit test:** nothing is newly computed. `init` writes one more fixed file, and `update` adds it with a step it already has.
- **No separate acceptance test.** Each outcome fits in a line, and review reads the tests against the scenarios.
- **No live run on a host or a cluster:** nothing there changes, and the container runs the real mise and the real shells.
- **At acceptance:** the container test's output for the three shells, and the release note.

## What ships with it, without a scenario

- **A release note** under `Changed`, since [the higher minimum is no breaking change](../decisions.md#delivery-ships-in-a-patch-release-second). It names mise 2026.12.18, says to update mise before taking the release, on every machine and in CI, and says that `experimental` is on.
- **The note on cluster names** (`docs/releases/unreleased/cluster-name-completion.yaml`) tells the adopter to load the script themselves. That paragraph goes if both ship in one release.
- **The pages:** the minimum version and what each shell needs in [setting up a workstation](../../../../docs/runbooks/set-up-a-workstation.md), and the exception for this file in [mise.md](../../../mise.md).

## Not covered

- **An older mise is refused:** mise does that from `min_version`, as it does today. `update` already stops at `mise lock` and goes on with `--continue`.
- **What mise does with the file,** such as following the project's version and dropping the completion outside the project: mise's.
- **Which names Tab offers:** iteration 1's tests.
- **Shims without `mise activate`:** nothing completes there. The set-up page gives the command to run once.
- **macOS:** no run here has shown it. The container test runs on Linux only.
- **The whole `autark8s update` started with an older mise:** the journey runs with one that is new enough.

## Open, for the maintainer

1. **bash without bash-completion: is an error on Tab acceptable?** Today Tab offers file names there. With this file it first prints `_get_comp_words_by_ref: command not found`, for `autark8s` in a project.
   - **Recommended:** yes. The set-up page and the release note say to install bash-completion.
   - **Instead:** leave bash out of the file with mise's `shells`. Then bash users who have bash-completion get nothing.
2. **Who owns the new file after it is written?**
   - **Recommended:** autark8s. `update` writes it whole, as it does `.mise/autark8s.toml`, and the file's comment says so. An adopter who wants it off sets that in `mise.toml`, which wins over this file.
   - **Instead:** `update` adds it once, and it is the adopter's. A later fix to it then has to merge with their edits.
3. **Is the release note enough for an adopter who updates with an older mise?** `update` stops with the release uncommitted. mise then refuses every command in the project, and that includes both commands `update` prints, `mise exec ... --continue` and `--abort`. After `mise self-update`, or an update through their package manager, `--continue` works as today. Once the update is merged, everyone else and CI meet the same refusal.
   - **Recommended:** yes, with "update mise first" as its action. v0.2.0 did the same.
   - **Instead:** `update` checks mise's version before it changes anything. That is worth a change of its own if adopters get stuck, since it helps at every later minimum.
4. **Is `experimental = true` acceptable with what else it turns on?** On Linux and macOS, what acts by itself is completion for other tools of the project that mise's registry knows, and mise may resolve a tool's short name to an experimental backend. The other experimental features wait until the project's config or a command asks for them. On native Windows it also changes mise's install folders, and autark8s doesn't run there.
   - **Recommended:** yes. The release note says it and gives the way out: `experimental = false` in `mise.toml`, which also turns this completion off.
   - The tools autark8s pins resolve as before: [`mise.lock` stays the same](../findings.md#the-planned-file-in-containers). A tool the adopter pins themselves was not tried.
