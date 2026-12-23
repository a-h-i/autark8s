# Design

Status: approved 2026-12-23

## Goals

- A change to a starter file reaches existing projects, or a test fails and names the file.
- The test names no version and no starter file: it lists the snapshots, the components and the files itself.
- A release whose `init` and `update` disagree is found before its tag is pushed.

## The comparison

1. An older CLI makes a project with every component.
2. The version under test updates it.
3. The version under test makes a fresh project with the same input.
4. The files of the two are compared, but for a list of exceptions, each with its reason.

The working tree is compared on every change. A release is compared once, when it is cut.

## Iterations

1. **Links:** the host alerts' runbook links open the website, in new and existing projects.
   - **Holds:** the starter, the reference project and the fixture; a step in the next minor's snapshot; the comparison with v0.2.0's snapshot goes, as the release flow says it should once that version is out.
   - **Shown by:** [the scenarios](iterations/1-links-scenarios.md).
2. **Working tree:** the comparison for the version in progress.
   - **Holds:** the file that states the oldest version, the comparison, its exceptions, and the steps that repair what v0.2.0's update left behind. It replaces the tests of single merges it covers.
   - **Shown by:** a starter file changed without a step fails the test, which names the file.
   - **Watch:** the DNS files v0.2.0's notes leave to the adopter; the CI job fetches tags at depth 1.
3. **Releases:** the comparison with released CLIs.
   - **Holds:** a run in `scripts/prepare-release` and in the release's gate, and one run over the existing tags.
   - **Shown by:** a release prepared with a missing step is refused.
   - **Watch:** v0.1 and v0.2 name their commands differently.
