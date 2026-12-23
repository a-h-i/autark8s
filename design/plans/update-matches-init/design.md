# Design

Status: approved 2026-12-23

## Goals

- An adopter on the oldest supported version reaches the latest release, and then `main`, with the files a new project has, but for the versions that are the adopter's.
- A change to a starter file reaches existing projects, or a test fails and names the file.
- A release's manual steps are run too, and one that is missing shows as a difference.

## The adopter's journey

1. The released CLI of the oldest supported version makes a project.
2. Random adopter files and edits are added: the kinds of edit are written down, the seed picks which, where and with what values. The run prints its seed, and some edits always land beside lines that differ between the versions, so that merges conflict.
3. The project is updated to the latest release. Conflicts are resolved and continued, and the scripts of every version it passed are run, in the order of the versions and then of their names.
4. It is compared with a fresh project of that release holding the same adopter changes, and every difference is reported.
5. Steps 3 and 4 are repeated with a build of the working tree.

A starter app's version in a project's own files counts as the adopter's, so an older one is not a difference.

No difference is excused. Keys, certificates and secrets are random in every project: they have to exist, and secrets have to decrypt. So are two values of the tools' locks: `exclude-newer` in `uv.lock`, and that file's digest in `mise.lock`. The rest of every lock file is compared, OpenTofu's providers included. YAML is compared as data, and its comments apart from it, since the order of entries follows the order of the commands.

The report on the released version blocks nothing, since that version is frozen. The report on the working tree has to be clean.

### The working tree's arrival

No release exists for the working tree, and `cluster add` verifies its CLI's release on GitHub. So the same source is used twice:

- **Updated project:** `update` runs as the version in progress, with the tests' fake releases, which answer the real digests of the released version the project pins.
- **Fresh project:** a CLI built from the same source and stamped as the latest release.

First, each project's release tag, archive names and digests are checked against the version it is meant to be on. Only the values that pass are masked for the comparison, so an `update` that leaves a pin behind still fails. The walk was done this way (`findings.md`).

## The manual steps' scripts

- They are in `tests/update-journey/<version>/`, for the journey only: adopters are not given them.
- Each runs in the project's folder with the arrival's CLI on `PATH`, does nothing when its step does not apply, and contacts nothing live.
- A script that fails, a file that is not executable, or a folder named for a version that is neither released nor in progress fails the journey.
- Only v0.2.0 is backfilled: v0.1.1 to v0.1.3 have no manual step.

## Iterations

2. **Versions:** `update` raises the versions of the platform's core parts in a project's files, and never lowers them.
   - **Holds:** the Ansible collections and `yq`, read from the starters the CLI embeds.
   - **Shown by:** a project from v0.1.0 has a new project's collections and `yq` after `update`.
   - **Watch:** a version that is a range, or an image from another registry, is the adopter's and stays.
3. **The journey:** from the oldest supported version to the working tree.
   - **Holds:** the file that states the oldest version, the journey, v0.2.0's manual steps as scripts, and the steps that repair what v0.2.0's update left behind. It replaces the tests that update an unedited project. A test of an adopter's threshold, alert, link or conflict stays, since the seed does not promise those cases.
   - **Shown by:** a starter file changed without a step fails the test, which names the file.
   - **Watch:** a manual step counts for what it does to the project's files; its live part is left out. `update` refuses a version GitHub does not list. `host_alert_links_test.go` makes its older projects from today's starter: its test of an unedited project goes, and those of an adopter's edits stay.
4. **Releases:** the journey as a gate when a release is cut.
   - **Holds:** a run in `scripts/prepare-release` and in the release's gate.
   - **Shown by:** a release prepared with a missing step is refused.
