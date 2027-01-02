# The release flow

For the people who release autark8s: what a release is made of, the script that prepares one, the workflow that publishes it, the gate a tag has to pass, and the release branches that every release is tagged on. ADI's parts are released apart, on tags of their own: [section 9](#9-adis-releases).

A release is a tag, `vX.Y.Z`, or `vX.Y.Z-rc.N` for a candidate. A candidate is a candidate for a version: it uses that version's notes, goes everywhere a release does, and its GitHub release is marked as a pre-release.

### Version targets

Release versions are decoupled from GitHub milestones. Milestones track outcomes; versions signal what shipped and what changed.

- **`v0.X.Y` (patch):** cut when a fix, security fix, dependency update or non-breaking feature is ready. Nothing [breaking](changes.md#what-it-says-about-itself).
- **`v0.X.0` (minor):** change-boxed. Cut when a coherent breaking change or user-facing capability is ready and proven live, with its release notes and an `autark8s update` snapshot if a project needs changes beyond moving pins.
- **`v1.0.0`:** cut when the stability bar is met, regardless of milestone number: CLI commands and project config format settled, and a full deploy and upgrade path covered across the supported setup.

## 1. What a release publishes

| Part                    | Where it goes                                                                                                                              | Built by                      |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------- |
| The `autark8s` CLI      | `autark8s-<version>-<os>-<arch>.tar.gz` on the GitHub release                                                                              | `scripts/build-release`       |
| Project tool pins       | Inside the CLI: the starter's `mise/autark8s.toml`, which `autark8s init` and `autark8s update` write to a project's `.mise/autark8s.toml` | `scripts/build-release`       |
| The host collection     | `autark8s-host-<version>.tar.gz` on the GitHub release                                                                                     | `scripts/build-release`       |
| The checksums           | `SHA256SUMS` on the GitHub release                                                                                                         | `scripts/build-release`       |
| The Kubernetes artifact | `ghcr.io/a-h-i/autark8s/kubernetes:<tag>`, a Flux artifact of `kubernetes/`, its links to `docs/latest/` pointed at the tag's minor        | `scripts/publish-oci`         |
| The OpenTofu modules    | `ghcr.io/a-h-i/autark8s/tofu:<tag>`, one module package of `tofu/modules/`                                                                 | `scripts/publish-oci`         |
| The update guide        | `docs/releases/vX.Y.Z.md` at the tag: the steps to take and every note                                                                     | `scripts/prepare-release`     |
| The description         | The GitHub release's description ([what it holds](#the-releases-description))                                                              | `scripts/release-description` |

## 2. The notes, and `scripts/prepare-release`

**Release notes are for adopters only:** people who run hosts and clusters with the platform. A note says what an adopter must know or do to take the release. Nothing about developing autark8s goes in them: tests, fixtures and CI, refactors, contributor docs, the dev platform, the tooling of this repository, or a fix to something no release has shipped. Adopters read the notes in the update guide, which the GitHub release links, and the notes are not a history of changes: git holds that.

- **A change gets a note when** an adopter must do something to take the release, or their project, hosts or clusters behave differently once they have.
- **A change gets no note when** an adopter would never meet it. The adopter test is: what would they do with the note? If the answer is nothing, leave it out.
- **A sponsor's thanks is the one exception.** A sponsor whose tier promises a thanks in the notes gets a note under `Notes` in the next release.

### A note is a file

Each note is its own YAML file in `docs/releases/unreleased/`, added in the same change. The file name is free text that names the change and ends in `.yaml`; no pull request number. A [backport](#8-backporting-a-fix) brings the file into the release branch's `unreleased/`, so a new note never conflicts. [changie](https://changie.dev), configured in `.changie.yaml`, collects the files into the release's notes.

```yaml
component: Breaking
kind: cli
body: |-
  The old names are gone. The names, before and now:

  | Before           | Now              |
  | ---------------- | ---------------- |
  | `autark8s add x` | `autark8s x add` |
custom:
  Title: |-
    Some `autark8s` commands have new names.
  Action: |-
    rename them in your scripts and CI.
```

| Field           | What it holds                                                                                                                                                                             |
| --------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `component`     | The heading: `Breaking`, `Added`, `Changed`, `Fixed` or `Notes`.                                                                                                                          |
| `kind`          | The area the adopter runs: `cli`, `host` or `cluster`. The part they run, not the folder the code lives in: `autark8s host install` is `host`. `general` is for a `Notes` note only.      |
| `custom.Title`  | One line that says what changes for the adopter, in bold in the notes.                                                                                                                    |
| `body`          | The detail, in the adopter's terms: the command, the setting, the file in their project. A sentence comes first, never a table, code fence, heading, list or quote. Optional.             |
| `custom.Action` | What the adopter must do, shown as `**What to do:**`. A `Breaking` note has one. A `Changed` or `Fixed` note may have one, for a step that does not make it breaking. No other note does. |
| `time`          | Orders the notes of one area; without it they follow the file names. Optional.                                                                                                            |

| Heading    | What goes under it                                                                         |
| ---------- | ------------------------------------------------------------------------------------------ |
| `Breaking` | A [breaking change](changes.md#what-it-says-about-itself), with the step the adopter takes |
| `Added`    | A component, command, setting or check they can now use                                    |
| `Changed`  | A default, a behaviour or a check's rule they will meet, different from before             |
| `Fixed`    | A fault of a published release that they could have hit, and what happens now              |
| `Notes`    | Anything else about the release the adopter should know, and a sponsor's thanks            |

- **Areas are the adopter-run `area/` labels** of [CONTRIBUTING.md](../../CONTRIBUTING.md#area-labels): `cli`, `host` and `cluster`. Never `ci`, `docs` or `dev-platform`: an adopter does not run them; never `adi`: ADI's parts are released on their own tags, with notes of their own ([section 9](#9-adis-releases)); never the cross-cutting topic labels `networking`, `talos` or `storage`: they cut across the parts. A `Notes` note that belongs to no part, a sponsor's thanks for one, has the kind `general`, listed last; it is allowed under `Notes` only. The list is in `.changie.yaml`.
- **The `release-notes` check** refuses a file that is not `*.yaml` in `unreleased/`, a key outside the table above, another heading or area, the kind `general` outside `Notes`, no title or a title of more than one line, a `Breaking` note with no action, an action on an `Added` or `Notes` note, and a body that opens with a table, code fence, heading, list or quote. It reads the folders `docs/releases/vX.Y.Z/` too.

### Preparing a release

```sh
scripts/prepare-release vX.Y.Z
```

- **What it does:** it moves the note files of `docs/releases/unreleased/` into `docs/releases/vX.Y.Z/`, which stays in the repo, and writes `docs/releases/vX.Y.Z.md`, built by changie from that folder and formatted with Prettier: the headings in the order Breaking, Added, Changed, Fixed, Notes, each with its areas, and a [Versions section](#the-versions-section). With no note files at all, the file holds the title and Versions. A [`steps.md`](#the-announcement-and-the-steps) of the version goes under the title. It also moves the update journey's scripts from `tests/update-journey/unreleased/` to `tests/update-journey/vX.Y.Z/` ([update-journey.md](update-journey.md#4-a-releases-manual-steps)).
- **Run again for the same version,** it moves the notes written since and rebuilds the whole file from the folder, so the notes written between two candidates reach it, and `unreleased/` is empty after each run. To change a note's text before the tag, edit its file in `docs/releases/vX.Y.Z/` and run again, never the built file: the next run replaces it. A run with nothing new changes nothing.
- **What it refuses:** a version that is not `vX.Y.Z`, a version that is already tagged, and uncommitted changes outside `docs/releases/` and those two folders of the journey, so a note can be edited and the script run again without a commit between.
- **What it lists:** for a `vX.Y.0`, each of the version's notes that has an `Action`, with its file, area and title, to check `steps.md` against. It compares nothing itself.
- **What it leaves to you:** it commits and tags nothing. It prints the `git add`, `git commit` and `git tag -s` commands, the tag signed: the next candidate's number, or the version itself for the release.

The commit goes to `main` like any other. `release/vX.Y` is then created at it or moved up to it ([section 7](#7-release-branches)), and the tag waits: [Cutting a release](cut-a-release.md#4-tag-it) puts it on the commit of `release/vX.Y` once its CI is green; the workflow reads the notes from the tag's commit.

### The announcement and the steps

A minor release has two readers: someone new reads an announcement of about one screen, and someone updating reads the update guide. Two files written by hand in `docs/releases/vX.Y.Z/` serve them, and `prepare-release` needs neither:

| File              | What it holds                                              | Where it shows                                                 |
| ----------------- | ---------------------------------------------------------- | -------------------------------------------------------------- |
| `announcement.md` | What the release brings, for someone new. About one screen | The GitHub release's description                               |
| `steps.md`        | What someone updating must do, in order                    | The top of the update guide, under its title, as it is written |

Edit `steps.md` and run `prepare-release` again to rebuild the guide. A link in `announcement.md` is a full URL: the description is not a file in the repository.

### The release's description

`scripts/release-description <tag>` prints it:

| The tag's version has            | The description                                              |
| -------------------------------- | ------------------------------------------------------------ |
| An `announcement.md`             | A link to the update guide at the tag, then the announcement |
| None, and the tag is a candidate | One line that links to the notes at the tag                  |
| None, and the tag is a patch     | The notes file                                               |
| None, and the tag is `vX.Y.0`    | Refused: the release needs its announcement                  |

An empty `announcement.md` counts as none. It also refuses a tag that is not a version, one whose `docs/releases/vX.Y.Z.md` is missing, and a description over 125,000 characters, the most GitHub takes.

### The Versions section

It lists what an adopter runs that was added, removed or changed since the highest published full release below the version, in three groups: `In your clusters`, `On your hosts` and `Among your project's tools`. It ends with a link to the comparison of the two tags, which stands for the rest.

- **The folder of a pin's file says its group.** `group()` in `scripts/prepare-release` names the folders of each, and those that are ours: CI, builds, tests, docs, Go modules, and the parts with notes of their own.
- **A pin in a folder no group covers stops the script,** which names the file. Add the folder to `group()`.
- **A name is the last part of the pin's address,** with `provider` added for an OpenTofu provider and `chart` for a Helm chart, whose version is not the program's. Where the last part says too little, `plain` in the script gives the name.
- **A group with nothing to list is left out,** and so is the section.
- **An update that matters by itself,** such as a security fix or a changed default, still has its [note](#a-note-is-a-file).

A patch made of cherry-picks is prepared the same way on its line's branch:

- **The branch has its own `docs/releases/unreleased/`.** A cherry-pick brings the fix's file with it, and `scripts/prepare-release` runs on the branch.
- **The patch's notes also land on `main`,** so `main` holds every release's notes. The release workflow opens the pull request ([section 4](#4-the-release-workflow)). It adds the patch's notes file and also brings the patch's `docs/releases/vX.Y.Z/` and `tests/update-journey/vX.Y.Z/` folders, so it merges as it is. For a patch of the newest line, it also deletes from `main`'s `docs/releases/unreleased/` the files of the same names, and from `tests/update-journey/unreleased/` the scripts whose copy on `main` matches the released one. For an older line's patch they stay: the newer line's next release has yet to carry them. A note that was backported and reverted before the release is not in the folder, so it stays.
- **The next minor's notes and Versions are relative to the last patch,** not to the line's first release: `prepare-release` compares against the highest release below the version.

## 3. The gate

The release workflow first checks that the tag's commit was tested, with [scripts/release-gate](../../scripts/release-gate). It refuses the release unless all of these hold, counting only the runs of the tag's release branch, never `main`'s, but for `macos`:

- **The tag's commit is on `release/vX.Y`,** the branch of the tag's own minor. A tag `v0.1.2` on `release/v0.0` is refused, and so is one on a commit that only `main` has.
- **The workflow runs on the tag.** A run started by hand must be started on the tag itself.
- **The tag is signed by a release signing key.** It is an annotated tag, signed with OpenPGP by a key in `.github/release-signing-keys/` on `main` (see [Release signing keys](#release-signing-keys)).
- **Every push run on the tag's commit succeeded,** whatever the workflow, except the `adi-live-*` workflows: ADI has versions of its own.
- **`check` ran on that commit.** It has no path filter, so every push to the branch starts one, on the last commit pushed.
- **For `host-vm` and `install-vm`, the newest run at or before the tag's commit succeeded.** Their path filters skip most commits, so the run that counts is often on an earlier commit.
- **The newest run of `macos` on the tag's commit succeeded.** Any branch's run of that commit counts, since it proves the same: the daily run on `main`, or one started by hand. The job runs on no push, so a release branch gets its run by hand: [cutting the branch](#what-starts-on-the-branch) starts it, and after moving the branch up, a cherry-pick or a reset:

  ```sh
  gh workflow run macos.yaml --ref release/vX.Y
  ```

A red `macos` run is a fault in what ships to an adopter's Mac. **The maintainer can release without it,** as when GitHub has no macOS runner to give: by starting the release by hand on the tag, with `without_macos`. The gate then prints a warning in place of the refusal:

```sh
gh workflow run release.yaml --ref <tag> -f tag=<tag> -f publish=true -f without_macos=true
```

To ask the gate the same before the tag is pushed: `WITHOUT_MACOS=true scripts/release-gate <tag>`.

"Newest" means the last run started, and only that one run is judged. A failed run on the tag's commit is not rescued by a green run on the commit before it. A failed or cancelled push run on the tag's commit itself is rerun: no other run replaces it there. What replaces any other failed newest run is a newer one that passes:

- a later push that starts the workflow;
- a rerun of the failed run that turns it green;
- for `host-vm` and `install-vm`, a run started by hand on the branch, which counts like a push run:

  ```sh
  gh workflow run host-vm.yaml --ref release/vX.Y
  ```

  Start it with no inputs. `host-vm` takes a `base` input, and the gate cannot see a base chosen by hand.

**What the gate does not see:** the workflows that run on `main` only, such as `rpm-publish` and `deb-publish` ([packaging/README.md](../../packaging/README.md#release-a-package)). When the release needs a package version that was just merged, see that its publish is green before you tag.

### Release signing keys

Each `*.asc` file in `.github/release-signing-keys/` is the public key of one person who may tag a release. The gate reads the folder, and `scripts/verify-release-tag`, as they stand on `main`, not at the tag's commit.

- **Adding a signer:** commit their exported public key as `.github/release-signing-keys/<github-login>.asc`:

  ```sh
  gpg --armor --export --export-options export-minimal <key-id> > .github/release-signing-keys/<github-login>.asc
  ```

- **Removing a signer:** delete their file. From then on their key counts for no new release, whatever commit the tag is on.
- **Checking a tag before pushing it:** the same check the gate runs, with no key of your own needed:

  ```sh
  scripts/verify-release-tag vX.Y.Z .github/release-signing-keys
  ```

## 4. The release workflow

`.github/workflows/release.yaml` starts when a tag `v*` is pushed. Its jobs run in this order, and each needs the one before it:

| Job                | What it does                                                                                                                                                                                                                                        |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `commit-ci`        | The gate of section 3.                                                                                                                                                                                                                              |
| `script-tests`     | Every script test and the [update journey](update-journey.md), with no stored result: the gate accepts a `check` that may hold replayed passes.                                                                                                     |
| `host-vm`          | The upgrade test from the highest published full release below the tag to the tag. With no full release yet, it runs nothing.                                                                                                                       |
| `notes`            | Fails if the tag is not a version, `docs/releases/vX.Y.Z.md` is missing, or [the release's description](#the-releases-description) is refused.                                                                                                      |
| `build`            | Builds the release's archives and checksums from the tag.                                                                                                                                                                                           |
| `smoke`            | Uses what was built as an adopter would: the CLI initializing a fresh project, the collection installed from a URL. Pushes both OCI artifacts to a throwaway registry and pulls them back.                                                          |
| `release`          | Attests the archives, creates a draft GitHub release with them and its description, pushes the two OCI artifacts under `sha-<commit>` and signs each digest with cosign as this workflow. Then it gives them the version and publishes the release. |
| `website`          | Tells the website's repository that a release was published.                                                                                                                                                                                        |
| `notes-to-main`    | For a published release whose notes `main` doesn't have, a patch of cherry-picks: opens a pull request into `main` that adds the notes and the patch's update-journey scripts.                                                                      |
| `reference-update` | For a published release or candidate not below the highest published full release: opens a pull request into `main` that moves `examples/reference` to it with its own `autark8s update`.                                                           |

- **The Latest marker stays on the highest release.** A tag below the highest published full release is created and published with `--latest=false` ([scripts/release-latest](../../scripts/release-latest)), so a patch to an older line doesn't take the marker from a newer one.
- **`notes-to-main` never merges.** [scripts/notes-to-main](../../scripts/notes-to-main) pushes a branch `release-notes/vX.Y.Z` from `main`'s tip, with one commit that adds `docs/releases/vX.Y.Z.md` as it is at the tag and adds the note files in `docs/releases/vX.Y.Z/` and the update journey's scripts in `tests/update-journey/vX.Y.Z/` as they are at the tag, and opens the pull request. When no newer line has a `release/vX.Y` branch, the commit also deletes from `docs/releases/unreleased/` the files of the same names, and from `tests/update-journey/unreleased/` the scripts that `main` hasn't changed since. It opens none for a candidate, or when `main` already has the file: a minor's notes, and those of a patch by fast-forward, are prepared there. When the branch exists it pushes nothing, and opens its pull request if it has none, so a rerun of a job that failed after the push repairs it. The pull request goes through `main`'s ruleset like any other.
- **`notes-to-main` uses the release GitHub App's token,** made for this repository only, with `contents: write` and `pull-requests: write`. A pull request opened with the workflow's own token would start no workflow, so `main`'s required CI would never run on it.
- **A failure of `notes-to-main` leaves the release published.** Open the pull request by hand ([Cutting a release](cut-a-release.md#a-patch-by-cherry-pick)).
- **`reference-update` moves the reference project as an adopter's project moves.** [scripts/update-reference](../../scripts/update-reference) downloads the tag's CLI from the release, verifies its build attestation by this workflow on the tag, and runs its `autark8s update --to <tag>` in `examples/reference`, on `main`'s tip. It pushes the commits `update` made as a branch `reference-update/<tag>` and opens the pull request, with the same app token as `notes-to-main`, and never merges it. The pull request's CI is the first run of `update` on a real project with a real release.
  - **When `update` reaches the tag, the job formats what it wrote,** in a commit of its own after `update`'s, with this repository's `mise run format` for YAML, JSON and Markdown. `update` keeps the settings of a file it rewrites, not its layout, and an adopter with a formatter runs it too.
  - **A candidate's pull request is not merged.** It is for its CI, and for fixing `update` before the release. The full release's pull request is the one that merges, so `main`'s reference project pins only releases.
  - **If `update` stops** for a file it could not merge or a step for the operator, the job commits what `update` left, conflict markers included, without formatting them, and opens the pull request as a draft with `update`'s output in its body. The same when `update` ends before the tag, at a version deployed on its own.
  - **A failure of `update` that is not a stop** pushes nothing and fails the job, with `update`'s output in its log. So does a failed attestation, and an `update` that succeeds and leaves a change uncommitted, such as a new file.
  - **It opens none** when the reference project is already on the tag. When the branch exists, it pushes nothing, and opens its pull request, as a draft, if it has none.
  - **A patch below the highest full release** gets no pull request: `main`'s reference project is already on a newer release.

- **The order of the last step is deliberate.** The OCI artifacts get their version only after they are signed, and the GitHub release is published last. A failure before that is fixed by running the workflow again.
- **A published release is never withdrawn.** A broken release is followed by a patch release.

### The website's docs

The website builds its docs from published full releases only: one set per minor line, from the line's newest patch. The newest line is `latest`. A candidate never reaches it, and neither does `main`: a docs change shows on the website with the first release that holds it.

- **A patch to an older line rebuilds that line's docs.** With v1.0.2 out, v0.0.5 replaces the v0.0 docs with v0.0.5's; `latest` stays v1.0.2.
- **Each set is built from its own tag:** its pages and its `@AUTARK8S_TAG@`.
- **The releases page is not part of a set.** It lists every published full release and links each to its GitHub release.
- **The `website` job starts the rebuild,** and the website also rebuilds once a day, so a release whose job failed still reaches it.

### A dry run

```sh
gh workflow run release.yaml --ref <tag> -f tag=<tag>
```

Started by hand with `publish` off, the workflow runs the gate, builds, runs the smoke test and makes the draft release, then deletes the draft. It pushes nothing to the registry and tells the website nothing.

## 5. Releasing, step by step

[Cutting a release](cut-a-release.md) has the commands, and the order for a patch made of cherry-picks.

1. Prepare the notes on `main`, for a candidate or for the release.
2. Create `release/vX.Y` at that commit, or move it up to it, and wait for the branch's CI. When it finds a fault, fix it on `main` and move the branch up again.
   Check that the last `host-vm-nightly` run on `main` is green. It tests the host upgrade from the last release, which the gate tests only after the tag; if it is red or predates a host change, start one with `gh workflow run host-vm-nightly.yaml --ref main` and wait for it.
   Read the last `scan-cluster-images` run on `main`. It checks the cluster images, the ADI bridge and the newest released driver images, and fails when an image cannot be scanned, its findings cannot be parsed, its newest tag cannot be looked up for an image with a critical finding (including an unreadable `renovate.json` or invalid `allowedVersions` pattern), or a newer image clears a critical finding: take a newer image in this release, or leave it for the next. It never blocks the release.
3. Tag the commit with a signed tag, using a key in `.github/release-signing-keys/`, and push the tag.
4. Watch the `release` workflow. If it fails, after a fix make a new tag.
5. Once the release is published, `reference-update` opens its pull request into `main`.
   - **A candidate's:** read its CI. A failure there, or a stop, is a problem of `update` or of the release: fix it on `main`, move the branch up and tag the next candidate. Then close the pull request, unmerged.
   - **A release's:** if it is a draft, make the fix on its branch, as the body's output says, then mark it ready. Merge it once its CI passes, like any other.
   - **If the job failed,** open the pull request by hand, from a checkout of `main` signed in with `gh`: `scripts/update-reference vX.Y.Z`.

## 6. A snapshot for `autark8s update`

`autark8s update` takes a project through each release between its pin and the target. A release that needs more than its pins moved has a snapshot: the steps `update` runs for that version, in `cli/internal/update/snapshot.go`.

- **Most releases have none.** A version with no snapshot gets the pseudo snapshot, which moves the pins and nothing else. Add one when an adopter's project needs a change to a file it owns, and the release notes would otherwise tell them to make it by hand.
- **A snapshot is registered under its version,** in `registered`, and is never changed once that version is released: it is what reaching that version meant. A later fix is a step in a later version's snapshot.
- **The steps available:**

  | Step             | What it does                                                                                                                                                           |
  | ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
  | `pinStep`        | Unexported; runs automatically before `Steps` and moves every pin to the version.                                                                                      |
  | `AddFile`        | Adds a file the project lacks, from content the snapshot carries; a project that has the file keeps it.                                                                |
  | `SignatureCheck` | The model for a block written in place: it adds a missing block to a structured file by its keys, and leaves everything else alone.                                    |
  | `MiseSetting`    | Adds a missing key to `mise.toml`'s `[settings]`, with its comment; a project that has the key keeps it.                                                               |
  | `Merge`          | Merges a file three ways, from the base of the release the project comes from to the file as the version ships it, both carried; a merge it can't do stops the update. |

  Other existing step types (such as `RenameText`, `StateDefault`, `VolumeRule`, `GeneratedFolder`, `ClusterResolvers`, `ModuleDigest` and `RenameHostSetting`) are documented on their types in `cli/internal/update/` and registered in `cli/internal/update/snapshot.go`. A new kind of step is added when none of these fits, with its own tests: an `Apply` that changes only what the release needs, returns the files it changed, and changes nothing in a project that already has the change.

- **A `Merge` carries a base for every release before its version:** the base of a release is the newest at or before it. A release that ships the file differently from the one before it, a patch too, has a base of its own, and a step under its version that brings the file. Tests over the registered snapshots fail when a release in `docs/releases/` before the version has no base, or a base's release has no such step, so both stop the pull request, not an adopter's update.
- **`update` runs a patch's step on the way to any later version,** of the same line or a newer one, when the target is v0.2.1 or later. An earlier target's CLI skips an older line's patch:
  - **The step is registered once,** under the patch's version, on `main`, and is cherry-picked to the release branch as it is. The next minor's snapshot doesn't repeat it.
  - **It works whether or not the change is already there,** as every step does: an adopter may have made it by hand.
  - **Every step registered under a patch's version is on the release branch before the tag,** or projects on that patch never get it: they update to it with the patch's CLI, built on the branch, and a later update starts after it.
  - **A patch of an older line released after the newer minor,** v0.1.4 after v0.2.0, never reaches a project already on that minor. Its step, and its `DeployAlone` mark, also go into the newer line's next patch.
- **A change of tool layout** is a field of the snapshot, not a step, because it must land before `mise lock` runs. `EmbeddedTools: true` writes the CLI's pins file to `.mise/autark8s.toml`, makes `mise.toml` include it in place of the platform's `include`, and removes the tools archive. Later versions inherit it, so every update writes the file again, and `update` verifies the archive only when the version it ends on still ships one. One CLI holds one set of pins: an update that takes several such versions gives each commit the target's.
- **A tool the pins file no longer holds** leaves a project with the next update. A tool the project pins in its own `mise.toml` stays.
- **Raising core part versions in project files** is a field of the snapshot, `RaisesVersions: true` (set on v0.2.1), inherited by later targets (`Snapshots.raisesVersions` in `cli/internal/update/snapshot.go`). It runs on the target's commit only (or in `update --continue` once a stopped target commit's files are fixed), raising the Ansible collections and Mimir's `yq` image to what a new project gets without lowering them. It also moves the collections from Ansible Galaxy to GitHub, with the `ansible-deps` task, and sets the OpenTofu providers of the clusters' modules to those in the CLI's lock file. A patch release of a line whose CLI lacks that (v0.2) must not move a provider. Nor may a release marked `DeployAlone`, unless its notes say to run `update --to` it first: an update to a later target ends at it without this step.
- **A pre-pin gate** is `Snapshot.PreCheck` (`func(root string) (string, error)`). It runs before verifying or branching when its version is the first step, and in `proceed` when `st.Pending == nil` before creating `Pending` or running `pinStep`. A non-empty message refuses the run when no earlier version was committed, or ends the update cleanly at the last committed version, through the same `o.finish` as any other ending, so the operator can finish a required migration before running `update` again.
- **A version deployed on its own** is marked `DeployAlone: true` in its snapshot. Mark it when its release can't be skipped: a Kubernetes migration the next release builds on, or a layer that must move before another, such as `tofu apply` before Flux. `update` commits that version and ends there, even when the target is later, and tells the adopter to merge the branch, deploy by the notes and run `update` again. The release's notes say what to deploy.
- **Content a snapshot carries is frozen with it,** and ships with a test that compares it to what `autark8s init` or `autark8s cluster component add` writes at that release: a file, or the block in a cluster's `OCIRepository`. A pull request that changes such a template also changes the unreleased snapshot, or the test fails. Once the version is released, remove the comparison: the templates on `main` move on, and the snapshot does not.
- **A real `update` can't run a step before its release exists:** `update` refuses a target that GitHub does not list (`chooseTarget` in `cli/internal/update/update.go`). Its tests prove it until then, and the pull request that adds it puts the live run on the release's checklist issue ([Cutting a release](cut-a-release.md#1-while-you-work)): `autark8s update` on a throwaway project made at the last release, on the first candidate. The `reference-update` job does not stand in for it when `examples/reference` already has the change.
- **The update journey finds a step that is missing:** it updates a project of the oldest supported release and compares it with a new one ([update-journey.md](update-journey.md)). A note that asks the adopter to change a file gets a script there.
- **The notes and the snapshot agree.** A change a snapshot makes for the adopter is a note that says `autark8s update` makes it, and for whom.

## 7. Release branches

Every platform release, a candidate, a minor or a patch, is tagged on its minor line's branch, `release/vX.Y`. Merges to `main` don't touch the branch, so none cancels the CI of a release.

- **The branch comes before the tag.** [scripts/cut-release-branch](../../scripts/cut-release-branch) creates it at a commit of `main`, for the minor's first tag.
- **It is moved up to `main`** for each later tag, as long as `main` holds nothing the release can't carry. After that it takes cherry-picks.
- **An admin creates it and moves it.** The rulesets let no other person create a `release/*` branch, or push to one without a pull request.
- **A fix lands on `main` first,** and, unless the branch is fast-forwarded, is copied to the branch with `git cherry-pick -x` ([section 8](#8-backporting-a-fix)). A `main` pull request is squash-merged, so it is cherry-picked as its one `main` commit.
- **If `main` has rewritten the code,** the fix is made on the branch, in a pull request that names the `main` pull request or issue.
- **A patch carries** fixes, security fixes, and on the newest minor line also dependency updates and new features that are not breaking. Nothing breaking, nothing an adopter must do beyond a step in the notes.
- **The label `backport/vX.Y`** on a `main` pull request marks it as a candidate for that line, and has the backport workflow cherry-pick it. The newest line gets no label while its patches are [fast-forwards](#a-patch-by-fast-forward).
- **The newest minor line gets everything a patch may carry.**
- **While on `v0.x`, the previous minor line** gets security fixes and fixes for data loss until the minor after it ships or 90 days after the newest minor's first release, whichever comes first. Older `v0.x` lines get none.
- **From `v1.0`, an older line** gets security fixes and fixes for data loss until 90 days after the next minor shipped. After that it gets none.
- **Upstream sets a ceiling.** A line gets an upstream fix only while upstream still patches the version the line uses. A fix that needs a version the line cannot take, a new minor of a component for one, ships in a newer line.
- [SECURITY.md](../../SECURITY.md#supported-versions) states these rules for adopters.
- **Cherry-picks are made by the backport workflow,** and by hand if it can't make one, by the steps of section 8.
- **CI runs on `release/**`** from the first push, as on `main`, and the gate counts only the branch's runs ([section 3](#3-the-gate)).
- **What stays on `main` only:** Renovate, publishing the RPM and deb packages (a push to `release/**` or a pull request into it starts no package check or publish test), and the scheduled scans. A dependency bump on the branch is normally a cherry-pick of `main`'s. When a bump `main` has merged cannot be cherry-picked as one commit (several bumps since the line's version, a conflict, a workflow change, or a larger change), or for an upstream patch when `main` is already on a later minor or major of the dependency, the dependency round opens the bump on the branch itself (`.agents/skills/renovate-prs/SKILL.md`, "Patch the release lines").
- **The notes:** the branch has its own `docs/releases/unreleased/`, and the notes prepared on it land on `main` too ([section 2](#2-the-notes-and-scriptsprepare-release)): by the release workflow's `notes-to-main` job, or by hand if it fails.

### A patch by fast-forward

The newest minor line's patches are released from `main` until a breaking change lands there: `release/vX.Y` is fast-forwarded to `main`, and the patch is tagged on the branch.

- **Everything on `main` since the line's last release ships,** so all of it must be something a patch may carry.
- **A breaking change on `main` ends it.** From then until the next minor ships, the line's patches are cherry-picks. Hold a breaking pull request until the line can do without `main`.
- **Nothing is merged into the branch,** and no pull request gets the line's `backport/vX.Y` label: a commit of the branch's own stops the fast-forward.
- **A branch with commits of its own can be reset to `main` once,** by an admin, when `main` has the change of each of them and no release is tagged on them. Otherwise the line's patches stay cherry-picks.
- **The notes are already on `main`,** so `notes-to-main` has nothing to do.

[Cutting a release](cut-a-release.md#a-patch-by-fast-forward) has the steps.

### What starts on the branch

- **Creating it** starts the workflow with no path filter, `check`. The others start only when the commit itself changes a path they watch, so `scripts/cut-release-branch` starts `host-vm` and `install-vm`, and `macos`, which no push starts.
- **Moving it up** starts `check`, and each workflow that watches a path changed since the commit the branch was on. Start `macos` by hand.
- **Resetting it** compares with the commit it was on in the same way, so what both sides hold starts nothing, though the gate no longer counts the runs on the commits thrown away. Start `host-vm`, `install-vm` and `macos` by hand.

## 8. Backporting a fix

1. **Label the `main` pull request** `backport/vX.Y` when its fix belongs in the line's next patch, before or after it is merged. Not for the newest line while its patches are [fast-forwards](#a-patch-by-fast-forward): the next patch has the fix already.
2. **Once it is merged, the backport workflow opens the pull request into `release/vX.Y`.** `.github/workflows/backport.yaml` cherry-picks the `main` commit with `git cherry-pick -x` and `merge.directoryRenames=false`, onto a branch `backport/<number>-to-release/vX.Y` from `release/vX.Y`, and opens the pull request under the same title. It comments on the `main` pull request with a link to it.
   - **It uses the release GitHub App's token,** with `contents: write` and `pull-requests: write`, so the pull request's CI runs as on a pull request into `main`.
   - **A label added after the merge** backports to that label's line only.
   - **A pull request from a fork gets no backport:** its run has no secrets. Backport it by hand.
3. **Squash-merge the backport pull request** once its CI passes, with the cherry-pick's message, which keeps the `(cherry picked from commit …)` line.
4. **If the workflow comments that it could not cherry-pick,** or its run failed, make the cherry-pick by hand, onto a branch from `release/vX.Y`, named `<type>/<summary>` like any other:

   ```sh
   git fetch origin
   git switch -c fix/<summary> origin/release/vX.Y
   git -c merge.directoryRenames=false cherry-pick -x <main-commit>
   ```

   `-x` adds `(cherry picked from commit <main-commit>)` to the message. `merge.directoryRenames=false` keeps a new release note in `unreleased/`: a branch that has prepared a patch moved its notes away, which Git otherwise takes for a renamed folder and reports as a conflict. Then open the pull request into `release/vX.Y`:

   ```sh
   git push -u origin fix/<summary>
   gh pr create --base release/vX.Y --fill
   ```

   A backport that changes a file in `.github/workflows/` is always made by hand: the app has no `workflows` permission, and GitHub refuses its push.

5. **If the cherry-pick doesn't apply** because `main` has rewritten the code, make the fix on the branch instead, in a pull request into `release/vX.Y` that names the `main` pull request or issue.

## 9. ADI's releases

ADI's bridge and each of its drivers have versions of their own, apart from autark8s's: a fix to a driver doesn't wait for a platform release, and a project takes only the drivers it names.

| Tag                           | Publishes                                                                                                                                                                        |
| ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `adi/bridge/vX.Y.Z`           | `ghcr.io/a-h-i/autark8s/adi-bridge:X.Y.Z`, and a GitHub release of the tag                                                                                                       |
| `adi/drivers/<driver>/vX.Y.Z` | `ghcr.io/a-h-i/autark8s/adi-driver-<driver>:X.Y.Z`, and a GitHub release of the tag with `autark8s-dns-<driver>-X.Y.Z-<os>-<arch>.tar.gz` for linux and darwin, and `SHA256SUMS` |

### ADI's notes

Each part keeps its notes in its own folder, as the platform does, under the rules of [section 2](#2-the-notes-and-scriptsprepare-release): for adopters only, one YAML file per note, the same headings and fields.

| Part     | Notes to come                                    | A release's notes                                                          |
| -------- | ------------------------------------------------ | -------------------------------------------------------------------------- |
| Bridge   | `docs/releases/adi/bridge/unreleased/`           | `docs/releases/adi/bridge/vX.Y.Z.md`, and its notes in `vX.Y.Z/`           |
| A driver | `docs/releases/adi/drivers/<driver>/unreleased/` | `docs/releases/adi/drivers/<driver>/vX.Y.Z.md`, and its notes in `vX.Y.Z/` |

- **A note has no `kind`:** a part is one thing an adopter runs. [docs/releases/adi/changie.yaml](../releases/adi/changie.yaml) is the configuration all the parts share, and the `release-notes` check holds the folders to it.
- **The 0.1.0 releases of the bridge and of the `azure`, `google`, `rfc2136` and `route53` drivers have no notes file.** Their tags run the gate they were made with, which needs none; any other tag needs one.
- **The notes are the GitHub release's description,** followed by the image's reference and digest. A platform release never reads them.

### How it releases

- **The tags are the Go module tags** of `adi/bridge` and `adi/drivers/<driver>`. An image is for linux/amd64 and linux/arm64.
- **The workflow,** [adi-release.yaml](../../.github/workflows/adi-release.yaml), checks the tag's signature as section 3 does, then runs [scripts/adi-release-gate](../../scripts/adi-release-gate): the tag's commit is on `main` and holds the part's notes for the version, and the newest push run, or run started by hand, of the part's live test on exactly that commit succeeded. That is `adi-live-bridge` for the bridge and `adi-live-<driver>` for a driver.
- **It builds the image once, into a registry of the job's own,** scans it there for each platform with trivy, and stops on a finding with a fixed version; a driver's image must also answer `version` with the tag's version. Then it copies that same image to ghcr.io under its digest, signs it with cosign as the workflow, attests its provenance, and only then gives it the version. A driver's archives are attested too.
- **An ADI GitHub release is never marked Latest,** which stays on autark8s's highest release.
- **A run that failed is finished by re-running it.** Without the version on ghcr.io, the re-run builds, scans and signs its own image. With it, the re-run releases that digest, never moving the version, and only when [scripts/adi-published-image](../../scripts/adi-published-image) verifies that this workflow signed it on this tag, at the tag's commit. A tag whose release is published stops it; a draft release, left by a run that failed while uploading, is deleted first.
- **"cosign did not verify that adi-release.yaml signed it":** re-run it first, as cosign also fails when a server or the registry doesn't answer. If it fails again, keep the version and find out who put it there: the message names its digest, and cosign's own reason. Delete it from the package only once you know that it isn't this workflow's, then re-run.
- **It runs on the tag only.** Started by hand on another ref, the gate refuses it, as the signature would name that ref.

To release one:

1. **Prepare its notes,** and merge the commit to `main` like any other. The script batches the part's `unreleased/` into its version file, and prints the commit; with no notes, the file holds the title only.

   ```sh
   scripts/prepare-adi-release adi/drivers/rfc2136/v0.2.0
   ```

2. **Wait for the part's live test on that commit:** merging the notes starts it. To tag a later commit instead, start one on `main`'s tip:

   ```sh
   gh workflow run adi-live-rfc2136.yaml --ref main
   ```

3. **Tag that commit once the run is green,** signed, and push the tag:

   ```sh
   git tag -s adi/drivers/rfc2136/v0.2.0 -m "autark8s-dns-rfc2136 v0.2.0" <commit>
   git push origin adi/drivers/rfc2136/v0.2.0
   ```

**To build and scan a published tag again,** for a new advisory, start the workflow on it with `publish` off. It publishes nothing.

```sh
gh workflow run adi-release.yaml --ref adi/drivers/rfc2136/v0.1.0 -f tag=adi/drivers/rfc2136/v0.1.0
```

**The gate takes only commits of `main`,** so a patch goes to a part's newest line. ADI has no release branches yet for an older one.

### The module for drivers outside this repo

The schema and the SDK are the Go module `github.com/a-h-i/autark8s/adi`. Its version is the tag alone: no workflow runs on it, and it has no notes and no GitHub release.

- **Tag it when a driver outside this repo needs what changed** in `adi/proto` or `adi/sdk`. The bridge, the CLI and the drivers here take the SDK from their own commit, whatever its version.
- **While at `v0.x`,** a change that a driver's author must follow raises the minor version, and any other the patch.
- **Nothing checks the tag,** so tag a commit of `main` whose runs all passed (`gh run list --commit <commit>`), signed:

  ```sh
  git tag -s adi/v0.1.0 -m "autark8s ADI v0.1.0" <commit>
  git push origin adi/v0.1.0
  ```

- **A pushed version can't be taken back:** Go's module proxy keeps it. A wrong one is followed by the next.
