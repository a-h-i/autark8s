# The release flow

For the people who release autark8s: what a release is made of, the script that prepares one, the workflow that publishes it, and the gate a tag has to pass.

A release is a tag, `vX.Y.Z`, or `vX.Y.Z-rc.N` for a candidate. A candidate is a candidate for a version: it uses that version's notes, goes everywhere a release does, and its GitHub release is marked as a pre-release.

## 1. What a release publishes

| Part                    | Where it goes                                                                                                                       | Built by                  |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------- | ------------------------- |
| The `autark8s` CLI      | `autark8s-<version>-<os>-<arch>.tar.gz` on the GitHub release                                                                       | `scripts/build-release`   |
| The tools               | `autark8s-tools-<version>.tar.gz` on the GitHub release                                                                             | `scripts/build-release`   |
| The host collection     | `autark8s-host-<version>.tar.gz` on the GitHub release                                                                              | `scripts/build-release`   |
| The checksums           | `SHA256SUMS` on the GitHub release                                                                                                  | `scripts/build-release`   |
| The Kubernetes artifact | `ghcr.io/a-h-i/autark8s/kubernetes:<tag>`, a Flux artifact of `kubernetes/`, its links to `docs/latest/` pointed at the tag's minor | `scripts/publish-oci`     |
| The OpenTofu modules    | `ghcr.io/a-h-i/autark8s/tofu:<tag>`, one module package of `tofu/modules/`                                                          | `scripts/publish-oci`     |
| The notes               | The GitHub release's description, from `docs/releases/vX.Y.Z.md`                                                                    | `scripts/prepare-release` |

## 2. The notes, and `scripts/prepare-release`

The notes tell an adopter what a release changes for them. They are not a history of changes: git holds that.

- **A change gets a line when** an adopter must do something to take the release, or their project, hosts or clusters behave differently once they have.
- **A change gets no line when** an adopter would never meet it: tests, fixtures and CI, a refactor, the wording of a page, what a failure prints, a fix to something no release has shipped, the tooling of this repository.
- **In doubt, ask what the adopter would do with the line.** If the answer is nothing, leave it out.

The line goes into `docs/releases/next.md` in the same change, under one of five headings:

| Heading       | What goes under it                                                             |
| ------------- | ------------------------------------------------------------------------------ |
| `## Breaking` | Something the adopter must do before or after the upgrade, with the step       |
| `## Added`    | A component, command, setting or check they can now use                        |
| `## Changed`  | A default, a behaviour or a check's rule they will meet, different from before |
| `## Fixed`    | A fault of a published release that they could have hit, and what happens now  |
| `## Notes`    | Anything else about the release the adopter should know                        |

A line says what changes for the adopter and what to do about it, in their terms: the command, the setting, the file in their project. It does not say how the change was made.

```sh
scripts/prepare-release vX.Y.Z
```

- **What it writes:** `docs/releases/vX.Y.Z.md`, from the sections of `next.md` as written, plus a Dependencies section: the pins added, removed or changed since the highest published full release below the version, or `First release.` when there is none. It then empties `next.md`.
- **Run again for the same version,** it appends the new lines of `next.md` to the file's sections and rebuilds Dependencies. That is how notes written between two candidates reach the version's file.
- **What it refuses:** a version that is already tagged, uncommitted changes, and a `next.md` with a heading other than the five, or with none of them on the first run.
- **What it leaves to you:** it commits and tags nothing. It prints the `git add`, `git commit` and `git tag -s` commands, the tag signed, with the next candidate's number.

The commit goes to `main` like any other, and its CI runs. The tag goes on that commit or a later one of `main`, whose CI is green: the workflow reads the notes from the tag's commit.

## 3. The gate

The release workflow first checks that the tag's commit was tested, with [scripts/release-gate](../../scripts/release-gate), on the tag's branch:

- **`main`** when the commit is on `main`;
- **else `release/vX.Y`,** for the tag's own minor, when the commit is on that branch;
- **else none:** the tag is refused. A tag `v0.1.2` on `release/v0.0` is refused.

It refuses the release unless all of these hold, counting only runs on the tag's branch:

- **The workflow runs on the tag.** A run started by hand must be started on the tag itself.
- **The tag is signed by a release signing key.** It is an annotated tag, signed with OpenPGP by a key in `.github/release-signing-keys/` on `main` (see [Release signing keys](#release-signing-keys)).
- **Every push run on the tag's commit succeeded,** whatever the workflow.
- **`check` ran on that commit.** It has no path filter, so every commit has a run.
- **For `bsd-userland`, `host-vm` and `install-vm`, the newest run at or before the tag's commit succeeded.** Their path filters skip most commits, so the run that counts is often on an earlier commit.

"Newest" means the last run started, and only that one run is judged. A failed run on the tag's commit is not rescued by a green run on the commit before it. What replaces a failed newest run is a newer one that passes:

- a later push that starts the workflow;
- a rerun of the failed run that turns it green;
- for `bsd-userland`, `host-vm` and `install-vm`, a run started by hand on the tag's branch, which counts like a push run:

  ```sh
  gh workflow run host-vm.yaml --ref main
  ```

  Start it with no inputs. `host-vm` takes a `base` input, and the gate cannot see a base chosen by hand.

A run on `main` never stands in for a release branch's. So when a release branch is cut, start the three workflows on it by hand, or a tag whose branch no push has run them on is refused:

```sh
gh workflow run bsd-userland.yaml --ref release/vX.Y
gh workflow run host-vm.yaml --ref release/vX.Y
gh workflow run install-vm.yaml --ref release/vX.Y
```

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

| Job         | What it does                                                                                                                                                                                                                    |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `commit-ci` | The gate of section 3.                                                                                                                                                                                                          |
| `host-vm`   | The upgrade test from the highest published full release below the tag to the tag. With no full release yet, it runs nothing.                                                                                                   |
| `notes`     | Fails when the tag is not a version, or `docs/releases/vX.Y.Z.md` is missing.                                                                                                                                                   |
| `build`     | Builds the release's archives and checksums from the tag.                                                                                                                                                                       |
| `smoke`     | Uses what was built as an adopter would: the tools and the CLI in a fresh project, the collection installed from a URL. Pushes both OCI artifacts to a throwaway registry and pulls them back.                                  |
| `release`   | Attests the archives, creates a draft GitHub release with them, pushes the two OCI artifacts under `sha-<commit>` and signs each digest with cosign as this workflow. Then it gives them the version and publishes the release. |
| `website`   | Tells the website's repository that a release was published.                                                                                                                                                                    |

- **The order of the last step is deliberate.** The OCI artifacts get their version only after they are signed, and the GitHub release is published last. A failure before that is fixed by running the workflow again.
- **A published release is never withdrawn.** A broken release is followed by a patch release.

### A dry run

```sh
gh workflow run release.yaml --ref <tag> -f tag=<tag>
```

Started by hand with `publish` off, the workflow runs the gate, builds, runs the smoke test and makes the draft release, then deletes the draft. It pushes nothing to the registry and tells the website nothing.

## 5. Releasing, step by step

1. `scripts/prepare-release vX.Y.Z`, review the file it wrote, commit and push.
2. Wait for that commit's CI. If the newest `host-vm` or `install-vm` run is not green, start one by hand, as in section 3. A push to `main` cancels the push runs still going on the commits before it, and a cancelled run fails the gate: tag a commit whose runs finished, which after merging several pull requests at once is the last one.
3. Tag the commit with a signed tag, using a key in `.github/release-signing-keys/`, and push the tag: `git tag -s vX.Y.Z-rc.1 -m vX.Y.Z-rc.1 && git push origin vX.Y.Z-rc.1`.
4. Watch the `release` workflow. If it fails, after a fix make a new tag.
5. After a release, update the example projects in `examples/` to depend on the latest released version

## 6. A snapshot for `autark8s update`

`autark8s update` takes a project through each release between its pin and the target. A release that needs more than its pins moved has a snapshot: the steps `update` runs for that version, in `cli/internal/update/snapshot.go`.

- **Most releases have none.** A version with no snapshot gets the pseudo snapshot, which moves the pins and nothing else. Add one when an adopter's project needs a change to a file it owns, and the release notes would otherwise tell them to make it by hand.
- **A snapshot is registered under its version,** in `registered`, and is never changed once that version is released: it is what reaching that version meant. A later fix is a step in a later version's snapshot.
- **The steps available:**

  | Step             | What it does                                                                                                                                                           |
  | ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
  | `PinStep`        | Moves every pin to the version. Every snapshot starts with it.                                                                                                         |
  | `AddFile`        | Adds a file the project lacks, from content the snapshot carries; a project that has the file keeps it.                                                                |
  | `SignatureCheck` | The model for a block written in place: it adds a missing block to a structured file by its keys, and leaves everything else alone.                                    |
  | `MiseSetting`    | Adds a missing key to `mise.toml`'s `[settings]`, with its comment; a project that has the key keeps it.                                                               |
  | `Merge`          | Merges a file three ways, from the base of the release the project comes from to the file as the version ships it, both carried; a merge it can't do stops the update. |

  A new kind of step is added when none of these fits, with its own tests: an `Apply` that changes only what the release needs, returns the files it changed, and changes nothing in a project that already has the change.

- **A `Merge` carries a base for every release before its version:** the base of a release is the newest at or before it. A base is only for a release in the version's own line: a patch release on another branch never gets one: an update to a newer line skips it, and a project pinned at it merges like one that took its fix by hand. A test over the registered snapshots fails when a release in `docs/releases/` before the version has none, so a missing base stops the pull request, not an adopter's update.
- **The next minor brings every change of the patches before it.** An update to a newer minor line skips the older line's patches, so:
  - **A patch's step is written on `main` first,** in the next minor's snapshot, in the same pull request as the fix. The release branch carries a copy, registered under the patch's version; only an update to that patch runs it, with the patch's own CLI, built on the branch.
  - **Every such step works whether or not the patch was applied:** `AddFile`, `SignatureCheck`, `MiseSetting`, or a `Merge`, which finds the file already equal or stops. Never a step that assumes the patch ran.
  - **A patch marked `DeployAlone` gives the next minor the same mark.**
- **A version deployed on its own** is marked `DeployAlone: true` in its snapshot. Mark it when its release can't be skipped: a Kubernetes migration the next release builds on, or a layer that must move before another, such as `tofu apply` before Flux. `update` commits that version and ends there, even when the target is later, and tells the adopter to merge the branch, deploy by the notes and run `update` again. The release's notes say what to deploy.
- **Content a snapshot carries is frozen with it,** and ships with a test that compares it to what `autark8s init` or `autark8s add` writes at that release: a file, or the block in a cluster's `OCIRepository`. A pull request that changes such a template also changes the unreleased snapshot, or the test fails.
- **The notes and the snapshot agree.** A change a snapshot makes for the adopter is a line in `docs/releases/next.md` that says `autark8s update` makes it, and for whom.
