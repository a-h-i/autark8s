# The update journey

What proves that `autark8s update` gives a project the files a new one gets, how to read its failure, and what to add then. For anyone who changes a starter file, an update step or a release's notes.

## 1. What it does

`mise run update-journey` does what an adopter does, on files only:

1. The released CLI of the oldest supported version makes a project. [tests/update-journey/oldest-supported](../../tests/update-journey/oldest-supported) names that version.
2. An adopter's files and edits are added. The kinds are in `cli/updatejourney/edits.go`, and a seed picks which, where and with what words. One alert always goes where a release adds its own, so a merge conflicts.
3. The project is updated to the latest release, its conflicts resolved, and the manual steps of each version it passed are run.
4. It is compared with a new project of that release that has the same edits. This report blocks nothing: a released version is frozen.
5. Steps 3 and 4 are repeated with your checkout as the version in progress. A difference fails the run, and so does an edit that is lost at either arrival.

- **It runs in CI** as the job `update-journey`, which `gate` requires, when a file it depends on changes. It needs the network, so it is neither a script test nor in the pre-push hook.
- **It keeps its downloads** in `autark8s-update-journey` in your cache folder: about 5 GB, most of them mise's. A run takes about two minutes once they are there.
- **It contacts no DNS provider, bucket or cluster.** Every command goes through a proxy that passes only the hosts in `cli/updatejourney/machine.go`, and another host fails the run by name.

## 2. When it fails

Each line of the report starts with the file. The projects stay on disk, in the folder the run names. `--seed` with the number it printed makes the same edits again.

| The report says                                         | Do                                                                                                                               |
| ------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `only new`, for a starter file you changed              | Add a step under the version in progress ([Release flow](release-flow.md#6-a-snapshot-for-autark8s-update))                      |
| `only new`, for something a note asks the adopter to do | Add the note's step as a script ([section 3](#3-a-releases-manual-steps))                                                        |
| `only updated`, with the last release's version         | `update` left a pin behind: it is a bug in `update`                                                                              |
| An edit was lost                                        | The step overwrote what an adopter wrote: narrow it                                                                              |
| Something asked for a host the journey does not reach   | A download from a new place: add its host. A provider: the script or command must stay on the files, such as with `--files-only` |

The Ansible collections and the `yq` image need no step: `update` raises them to what the starters pin.

## 3. A release's manual steps

A note that asks the adopter to change a file of the project gets a script in `tests/update-journey/<version>/`, such as `01-rename-commands.sh`. The journey finds the folder and runs its scripts in the order of their names.

- **A script does only what a note or the runbook it links to asks.** One that does more hides what the notes leave out. Nothing checks this but review.
- **It runs in the project's folder,** with the project's tools and the arrival's CLI on `PATH`. `inputs.sh` has what the scripts share.
- **It does nothing where its step does not apply,** and leaves out what a step does on a cluster, a host or at a provider.
- **A script that fails, a file that is not executable, or a folder for a version that is neither released nor in progress fails the journey,** which names it.

## 4. A new component, or a new way to make a project

`tests/update-journey/make/<version>` makes a project with that version's commands, and serves every later version until a newer script is there. Add a component that ships with the platform to the newest one. Add a script when a release's CLI no longer runs the last one.

## 5. Why it is built this way

- **No list of what `update` may leave behind.** Only what is random in every project is left out of the comparison: keys, certificates, secrets, and the time and digest of a tool's lock. A list of exceptions would hide the next gap.
- **The project has no Forgejo,** since a starter app's version in a project's files is the adopter's.
- **A released CLI makes the older project,** not files kept in this repository, which someone would have to trust and renew. Its archive is downloaded over HTTPS, and no checksum is checked.
- **Your checkout is used twice.** `cluster add` verifies its CLI's release on GitHub, so the new project comes from your source stamped as the latest release. `update` runs as the version in progress, on releases the program answers for. Each project's own version counts as the same in the comparison, so a pin on any other version shows.

## 6. What it can't show

- What a step does on a cluster, a host or at a provider.
- A project that is not on github.com, or that uses a mirror.
- A project that goes from the oldest version to your checkout in one update: the first update ends at the latest release, with that release's CLI. The tests in `cli/internal/update/` cover the older versions' steps.
