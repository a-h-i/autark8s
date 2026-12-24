# Design

Status: approved 2026-12-23

## Goals

- An adopter on the oldest supported version reaches the latest release, and then `main`, with the files a new project has, but for the versions that are the adopter's.
- A change to a starter file reaches existing projects, or a test fails and names the file.
- A release's manual steps are run too, and one that is missing shows as a difference.

The journey that shows this is built: [update-journey.md](../../../docs/contributing/update-journey.md).

## Iterations

4. **Releases:** the journey as a gate when a release is cut.
   - **Holds:** a run in `scripts/prepare-release` and in the release's gate.
   - **Shown by:** a release prepared with a missing step is refused.
