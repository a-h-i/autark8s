# The update journey

What proves that `autark8s update` gives a project the files a new one gets, how to read its failure, and what to add then. For anyone who changes a starter file, an update step or a release's notes.

## 1. What it does

`mise run update-journey` does what an adopter does, on files only:

1. The released CLI of the oldest supported version makes a project. [tests/update-journey/oldest-supported](../../tests/update-journey/oldest-supported) names that version.
2. An adopter's files and edits are added. The kinds are in `cli/tests/updatejourney/edits.go`, and a seed picks which, where and with what words. An alert of ours is changed by a patch, and one of the adopter's own is in a file of its own, as [the adopter's page](../project/kubernetes.md#an-alert) says. A comment always goes where a release adds an alert, so a merge conflicts. Some files that the releases rewrite are also written another way ([below](#files-written-another-way)).
3. A copy of the project goes each way an adopter may take to your checkout, which stands for the version in progress:
   - **By way of the latest release:** one update to that release, then one to your checkout.
   - **In one update:** from the oldest version to your checkout, as adopters do once it is released.
4. After each update its conflicts are resolved, and the manual steps of each version it passed are run. When an update in one go ends cleanly at an intermediate release (such as the `v0.2` stop before `v0.3.0`), `arrive` verifies the expected stop message and absent `.git/autark8s-update/`, runs the manual steps up to that intermediate release using the latest released CLI (`latest.cli`), commits them, and runs `update` again to reach the checkout.
5. The project is then compared with a new one of the version it arrived at that has the same edits. A difference at your checkout fails the run on either way, and so does an edit that is lost at any arrival. The report on the latest release blocks nothing: a released version is frozen.

### Files written another way

The seed picks a file for each of these, among those that are not the same in every version's new project:

| Variation         | Where it can go                                                    |
| ----------------- | ------------------------------------------------------------------ |
| No last newline   | Any of them                                                        |
| A second document | A YAML file under `kubernetes/` that is not a `kustomization.yaml` |
| Other quotes      | A YAML or TOML file with a value to quote another way              |
| CRLF line ends    | A file the releases do not all ship alike, outside `tofu/`         |
| A missing file    | `ansible/requirements.yml`, when the adopter wrote nothing in it   |

The new project gets the same changes, and the two are compared as for any other file. A file the update did not rewrite is as the variation wrote it. In one it rewrote, the data and comments count, not the spacing, blank lines, line ends or quoting. A refusal or a stop of the update fails the journey, which names the files written another way.

Before a leg your checkout runs, the journey also puts the platform's three OpenTofu providers of every root on version 0.0.1, in `versions.tf` and the lock file, and commits that. The new project has the versions and the lock file `cluster add` writes, so the run fails unless `update` moves both files.

The missing file and the CRLF line ends are made only before a leg your checkout runs, since a released CLI lacks the fix for them: that update says it wrote the missing file anew, and names each CRLF file it rewrote, which has LF then.

- **It runs in CI** as the part `journey` of `check`. `mise run check`, `mise run test` and the pre-push hook leave it out, since the first run on a machine downloads gigabytes. Each night on `main`, and before a release is published, it runs with no stored result.
- **A pass is replayed** while nothing it reads has changed, in seconds and without a new seed ([section 2](#2-when-a-pass-is-replayed)).
- **It keeps its tools and providers** in `autark8s-update-journey` in your cache folder: about 5 GB, most of them mise's. A run takes about two minutes once they are there.
- **It is kept from DNS providers, buckets and clusters in two ways.** The scripts run only commands that stay on the files. As a second guard, the commands get a proxy that passes only the hosts in `cli/tests/updatejourney/machine.go`, and a request for another host fails the run by name. A program that ignores the proxy settings would get past it. The tasks `releases` and `clis` do not use it: they ask GitHub alone.

## 2. When a pass is replayed

`mise run update-journey` runs three tasks of `mise-tasks/update-journey/`, one after the other:

| Task       | Does                                                                          | Runs                                                                               |
| ---------- | ----------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `releases` | Writes the tags of the published releases to `.cache/update-journey/releases` | Every time                                                                         |
| `clis`     | Downloads the CLIs of the oldest and the latest release, beside the list      | When the list, the oldest version or a release's `docs/releases/*.md` file changes |
| `run`      | Makes, updates and compares the projects                                      | When the list, a CLI or a file it reads changes                                    |

- **A new release changes the list, so the journey runs.** The downloads may be replayed because a published release never changes.
- **The journey depends on neither task,** and lists their files as its sources. A dependency that always runs would leave it without a key. mise computes a task's key when the task starts, so the order is enough. Started alone without the files, it fails and names the command.
- **With `--seed` or `--keep` it always runs,** and nothing is stored. `mise run -f update-journey:run` draws a new seed.
- **The tools and providers are in no key.** The projects pin the tools. A provider's newer version, or a registry that no longer answers, shows only when the journey runs.

## 3. When it fails

Each line of the report starts with the file. The projects stay on disk, in the folder the run names. `--seed` with the number it printed makes the same edits again.

| The report says                                         | Do                                                                                                                               |
| ------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `only new`, for a starter file you changed              | Add a step under the version in progress ([Release flow](release-flow.md#6-a-snapshot-for-autark8s-update))                      |
| `only new`, for something a note asks the adopter to do | Add the note's step as a script ([section 4](#4-a-releases-manual-steps))                                                        |
| `only updated`, with the last release's version         | `update` left a pin behind: it is a bug in `update`                                                                              |
| A difference on one way only                            | A step or a script counts on the order of the updates: the message names the way                                                 |
| No update met a conflict                                | The edit beside a release's change no longer meets one: give `edits.go` another place                                            |
| An edit was lost                                        | The step overwrote what an adopter wrote: narrow it                                                                              |
| Something asked for a host the journey does not reach   | A download from a new place: add its host. A provider: the script or command must stay on the files, such as with `--files-only` |

The Ansible collections, the `yq` image and the providers of the OpenTofu modules need no step: `update` sets them to what the starters pin.

## 4. A release's manual steps

A note that asks the adopter to change a file of the project gets a script in `tests/update-journey/unreleased/`, such as `01-rename-commands.sh`. The folder stands for the version in progress, as `docs/releases/unreleased/` does for its notes. `scripts/prepare-release` moves its scripts to `tests/update-journey/vX.Y.Z/`. The journey runs the scripts of each version it passed, in the order of their names.

- **A script does only what a note or the runbook it links to asks.** One that does more hides what the notes leave out. Nothing checks this but review.
- **It runs in the project's folder,** with the project's tools and the arrival's CLI on `PATH`. `inputs.sh` has what the scripts share.
- **A script of the version in progress runs with the latest release in the project's `mise.toml`,** as `update`'s own commands do, since mise cannot download a version that is not released. The pin is put back afterwards, and what else the script changed in the file stays. A script must not change that pin: the journey fails when it did.
- **A command that changes gets a new script of the same name in `unreleased/`.** A script that stands in for a command, such as `05-delete-dns-tf.sh` for the takeover of `cluster sync`, does what that version's command does. An update that passes several versions runs the newest script of a name, in the place of the first: an adopter has only the command they arrived with. So reuse a name only for the same command, and don't count on an earlier script of the same version in one that replaces another. Leave the released version's script as it is, so the way by the latest release still shows whether `update` cleans up after the older command.
- **It does nothing where its step does not apply,** and leaves out what a step does on a cluster, a host or at a provider.
- **A script that fails, a file that is not executable, or a folder for a version that is neither released nor in progress fails the journey,** which names it.

## 5. A new component, or a new way to make a project

`tests/update-journey/make/<version>` makes a project with that version's commands, and serves every later version until a newer script is there. Add a component that ships with the platform to the newest one. Add a script when a release's CLI no longer runs the last one.

## 6. Why it is built this way

- **No list of what `update` may leave behind.** Only what is random in every project is left out of the comparison: key material, certificates, secret values, and the time and digest of a tool's lock. A list of exceptions would hide the next gap.
- **The project has no Forgejo,** since a starter app's version in a project's files is the adopter's.
- **A released CLI makes the older project,** not files kept in this repository, which someone would have to trust and renew. Its archive is downloaded over HTTPS, and no checksum is checked.
- **It is a part of `check`, in a job of its own.** As a matrix part of `check`, it shares the workflow's stored results, nightly run, and uncached release run, and `fail-fast: false` lets the other parts finish when a download fails.
- **`scripts/prepare-release` does not run it.** `check` runs it on the commit before the tag, and the release's workflow runs it again at the tag before anything is published. A third run would repeat `check`'s, on a machine that may have to download gigabytes first.
- **The project goes both ways** because an update step and a manual step can meet in another order on each. With only the way by the latest release, the update an adopter makes in one go would first run after the release is out.
- **Your checkout is used twice.** `cluster add` verifies its CLI's release on GitHub, so the new project comes from your source stamped as the latest release. `update` runs as the version in progress, on releases the program answers for, with digests no release has. A pin that `update` leaves on the latest release's digest is named. Each project's own version counts as the same in the comparison, so a pin on any other version shows.

## 7. What it can't show

- What a step does on a cluster, a host or at a provider.
- A project that is not on github.com, or that uses a mirror.
- How a released CLI hands the update in one go over to the newer CLI: the journey starts it with your checkout's.
- What `update` does when a file other than `ansible/requirements.yml` is gone.
- Whether `update` meant to write a CRLF file: one it only converts to LF, and names, passes.
- A project of a version between the oldest and the latest. The tests in `cli/internal/update/` and `cli/tests/update/` cover each version's steps.
