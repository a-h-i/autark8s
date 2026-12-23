# Design

Status: approved 2026-12-23

## Goals

- An adopter on the oldest supported version reaches the latest release, and then `main`, with the files a new project has.
- A change to a starter file reaches existing projects, or a test fails and names the file.
- A release's manual steps are run, so notes that are wrong or incomplete are found.

## The adopter's journey

1. The released CLI of the oldest supported version makes a project.
2. Random adopter files and edits are added: the kinds of edit are written down, the seed picks which, where and with what values. The run prints its seed, and some edits always land beside lines that differ between the versions, so that merges conflict.
3. The project is updated to the latest release. Conflicts are resolved and continued, and the release's manual steps are run from a script kept beside its notes.
4. It is compared with a fresh project of that release holding the same adopter changes, and every difference is reported.
5. Steps 3 and 4 are repeated with a build of the working tree.

No difference is excused. Keys, certificates, secrets and the tools' lock files are random in every project: they have to exist, and secrets have to decrypt. YAML is compared as data, and its comments apart from it, since the order of entries follows the order of the commands.

The report on the released version blocks nothing, since that version is frozen. The report on the working tree has to be clean.

## Iterations

2. **The journey:** from the oldest supported version to the working tree.
   - **Holds:** the file that states the oldest version, the journey, v0.2.0's manual steps as a script, `update` raising the versions a starter pins, and the steps that repair what v0.2.0's update left behind. It replaces the tests of single merges it covers.
   - **Shown by:** a starter file changed without a step fails the test, which names the file.
   - **Watch:** a manual step counts for what it does to the project's files; its live part is left out. A walk by hand comes first. `update` refuses a version GitHub does not list. `host_alert_links_test.go` makes its older projects from today's starter: the journey replaces it.
3. **Releases:** the journey as a gate when a release is cut.
   - **Holds:** a run in `scripts/prepare-release` and in the release's gate.
   - **Shown by:** a release prepared with a missing step is refused.
