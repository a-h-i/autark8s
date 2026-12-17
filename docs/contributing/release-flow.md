# The release flow

For the people who release autark8s: what a release is made of, the script that prepares one, the workflow that publishes it, the gate a tag has to pass, and the release branches that patches are tagged on.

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

**Release notes are for adopters only:** people who run hosts and clusters with the platform. A note says what an adopter must know or do to take the release. Nothing about developing autark8s goes in them: tests, fixtures and CI, refactors, contributor docs, the dev platform, the tooling of this repository, or a fix to something no release has shipped. Adopters read the notes on the GitHub release, and the notes are not a history of changes: git holds that.

- **A change gets a note when** an adopter must do something to take the release, or their project, hosts or clusters behave differently once they have.
- **A change gets no note when** an adopter would never meet it. The adopter test is: what would they do with the note? If the answer is nothing, leave it out.
- **A sponsor's thanks is the one exception.** A sponsor whose tier promises a thanks in the notes gets a note under `Notes` in the next release.

### A note is a file

Each note is its own YAML file in `docs/releases/unreleased/`, added in the same change. The file name is free text that names the change and ends in `.yaml`; no pull request number. A cherry-pick of the change brings its file and nothing else, so a backport never conflicts in the notes. [changie](https://changie.dev), configured in `.changie.yaml`, collects the files into the release's notes.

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

| Field           | What it holds                                                                                                                                                                               |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `component`     | The heading: `Breaking`, `Added`, `Changed`, `Fixed` or `Notes`.                                                                                                                            |
| `kind`          | The area the adopter runs: `cli`, `host`, `cluster` or `adi`. The part they run, not the folder the code lives in: `autark8s host install` is `host`. `general` is for a `Notes` note only. |
| `custom.Title`  | One line that says what changes for the adopter, in bold in the notes.                                                                                                                      |
| `body`          | The detail, in the adopter's terms: the command, the setting, the file in their project. A sentence comes first, never a table, code fence, heading, list or quote. Optional.               |
| `custom.Action` | What the adopter must do, shown as `**What to do:**`. A `Breaking` note has one, and no other note does.                                                                                    |
| `time`          | Orders the notes of one area; without it they follow the file names. Optional.                                                                                                              |

| Heading    | What goes under it                                                              |
| ---------- | ------------------------------------------------------------------------------- |
| `Breaking` | Something the adopter must do before or after the upgrade, with the step        |
| `Added`    | A component, command, setting or check they can now use                         |
| `Changed`  | A default, a behaviour or a check's rule they will meet, different from before  |
| `Fixed`    | A fault of a published release that they could have hit, and what happens now   |
| `Notes`    | Anything else about the release the adopter should know, and a sponsor's thanks |

- **Areas are the adopter-run `area/` labels** of [CONTRIBUTING.md](../../CONTRIBUTING.md#area-labels): `cli`, `host`, `cluster` and `adi`. Never `ci`, `docs` or `dev-platform`: an adopter does not run them. A `Notes` note that belongs to no part, a sponsor's thanks for one, has the kind `general`, listed last; it is allowed under `Notes` only. The list is in `.changie.yaml`.
- **The `release-notes` check** refuses a file that is not `*.yaml` in `unreleased/`, a key outside the table above, another heading or area, the kind `general` outside `Notes`, no title or a title of more than one line, a `Breaking` note with no action or an action on another note, and a body that opens with a table, code fence, heading, list or quote. It reads the folders `docs/releases/vX.Y.Z/` too.

### Preparing a release

```sh
scripts/prepare-release vX.Y.Z
```

- **What it does:** it moves the note files of `docs/releases/unreleased/` into `docs/releases/vX.Y.Z/`, which stays in the repo, and writes `docs/releases/vX.Y.Z.md`, built by changie from that folder and formatted with Prettier: the headings in the order Breaking, Added, Changed, Fixed, Notes, each with its areas, and a Dependencies section. Dependencies lists the pins added, removed or changed since the highest published full release below the version, or `First release.` when there is none. With no note files at all, the file holds the title and Dependencies.
- **Run again for the same version,** it moves the notes written since and rebuilds the whole file from the folder, so the notes written between two candidates reach it, and `unreleased/` is empty after each run. To change a note's text before the tag, edit its file in `docs/releases/vX.Y.Z/` and run again, never the built file: the next run replaces it. A run with nothing new changes nothing.
- **What it refuses:** a version that is not `vX.Y.Z`, a version that is already tagged, and uncommitted changes outside `docs/releases/`, so a note can be edited and the script run again without a commit between.
- **What it leaves to you:** it commits and tags nothing. It prints the `git add`, `git commit` and `git tag -s` commands, the tag signed: the next candidate's number, or the version itself for the release.

The commit goes to `main` like any other, and its CI runs. The tag goes on that commit or a later one of `main`, whose CI is green: the workflow reads the notes from the tag's commit.

A patch is prepared the same way on its line's branch, `release/vX.Y` ([section 7](#7-release-branches)):

- **The branch has its own `docs/releases/unreleased/`.** A cherry-pick brings the fix's file with it, and `scripts/prepare-release` runs on the branch.
- **The patch's notes also land on `main`,** so `main` holds every release's notes. The release workflow opens the pull request ([section 4](#4-the-release-workflow)). It adds the patch's notes file and also brings the patch's `docs/releases/vX.Y.Z/` folder, and deletes from `main`'s `docs/releases/unreleased/` the files of the same names, so it merges as it is. A note that was backported and reverted before the release is not in the folder, so it stays.
- **The next minor's notes and Dependencies are relative to the last patch,** not to the line's first release: `prepare-release` compares against the highest release below the version.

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

| Job             | What it does                                                                                                                                                                                                                    |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `commit-ci`     | The gate of section 3.                                                                                                                                                                                                          |
| `host-vm`       | The upgrade test from the highest published full release below the tag to the tag. With no full release yet, it runs nothing.                                                                                                   |
| `notes`         | Fails when the tag is not a version, or `docs/releases/vX.Y.Z.md` is missing.                                                                                                                                                   |
| `build`         | Builds the release's archives and checksums from the tag.                                                                                                                                                                       |
| `smoke`         | Uses what was built as an adopter would: the tools and the CLI in a fresh project, the collection installed from a URL. Pushes both OCI artifacts to a throwaway registry and pulls them back.                                  |
| `release`       | Attests the archives, creates a draft GitHub release with them, pushes the two OCI artifacts under `sha-<commit>` and signs each digest with cosign as this workflow. Then it gives them the version and publishes the release. |
| `website`       | Tells the website's repository that a release was published.                                                                                                                                                                    |
| `notes-to-main` | For a published patch whose gate branch is a `release/vX.Y`: opens a pull request into `main` that adds the patch's notes.                                                                                                      |

- **The Latest marker stays on the highest release.** A tag below the highest published full release is created and published with `--latest=false` ([scripts/release-latest](../../scripts/release-latest)), so a patch to an older line doesn't take the marker from a newer one.
- **`notes-to-main` never merges.** [scripts/notes-to-main](../../scripts/notes-to-main) pushes a branch `release-notes/vX.Y.Z` from `main`'s tip, with one commit that adds `docs/releases/vX.Y.Z.md` as it is at the tag and adds the note files in `docs/releases/vX.Y.Z/` as they are at the tag, deletes from `docs/releases/unreleased/` the files of the same names, and opens the pull request. It opens none for a candidate or when `main` already has the file. When the branch exists it pushes nothing, and opens its pull request if it has none, so a rerun of a job that failed after the push repairs it. The pull request goes through `main`'s ruleset like any other.
- **`notes-to-main` uses the release GitHub App's token,** made for this repository only, with `contents: write` and `pull-requests: write`. A pull request opened with the workflow's own token would start no workflow, so `main`'s required CI would never run on it.
- **A failure of `notes-to-main` leaves the release published.** Open the pull request by hand ([Cutting a release](cut-a-release.md#6-cutting-a-patch)).

- **The order of the last step is deliberate.** The OCI artifacts get their version only after they are signed, and the GitHub release is published last. A failure before that is fixed by running the workflow again.
- **A published release is never withdrawn.** A broken release is followed by a patch release.

### A dry run

```sh
gh workflow run release.yaml --ref <tag> -f tag=<tag>
```

Started by hand with `publish` off, the workflow runs the gate, builds, runs the smoke test and makes the draft release, then deletes the draft. It pushes nothing to the registry and tells the website nothing.

## 5. Releasing, step by step

1. `scripts/prepare-release vX.Y.Z`, for a candidate or for the release, review the file it wrote, commit and push.
2. Wait for that commit's CI. If the newest `host-vm` or `install-vm` run is not green, start one by hand, as in section 3. A push to `main` cancels the push runs still going on the commits before it, and a cancelled run fails the gate: tag a commit whose runs finished, which after merging several pull requests at once is the last one.
3. Tag the commit with a signed tag, using a key in `.github/release-signing-keys/`, and push the tag: `git tag -s vX.Y.Z-rc.1 -m vX.Y.Z-rc.1 && git push origin vX.Y.Z-rc.1`.
4. Watch the `release` workflow. If it fails, after a fix make a new tag.
5. After a release, update the example projects in `examples/` to depend on the latest released version

A patch follows the same steps on `release/vX.Y`: [Cutting a release](cut-a-release.md#6-cutting-a-patch) gives the order.

## 7. Release branches

A fix reaches the adopters of the newest released minor line as a patch release, `vX.Y.Z`, tagged on that line's branch, `release/vX.Y`, while `main` moves on to the next minor.

- **One branch per minor line,** `release/vX.Y`, cut from the line's newest release tag when its first patch is needed. `release/v0.0` is cut from v0.0.3.
- **A fix lands on `main` first,** and is copied to the branch with `git cherry-pick -x` ([section 8](#8-backporting-a-fix)). A `main` pull request is squash-merged, so it is cherry-picked as its one `main` commit.
- **When `main` has rewritten the code,** the fix is made on the branch, in a pull request that names the `main` pull request or issue.
- **A patch carries** fixes, security fixes and dependency bumps for a CVE. No feature, nothing breaking, nothing an adopter must do beyond a step in the notes.
- **The label `backport/vX.Y`** on a `main` pull request marks it as a candidate for that line.
- **Only the newest released minor line gets patches.** A line ends when the next minor ships: v0.0 ends with v0.1.0.
- **Cherry-picks are by hand,** by the steps of section 8.
- **CI runs on `release/**`** from the first push, as on `main`, and the gate counts only the branch's runs ([section 3](#3-the-gate)).
- **What stays on `main` only:** Renovate, the SELinux RPM publish and the scheduled image scans. A CVE bump on the branch is a cherry-pick of `main`'s.
- **The notes:** the branch has its own `docs/releases/unreleased/`, and each patch's notes land on `main` too ([section 2](#2-the-notes-and-scriptsprepare-release)): by the release workflow's `notes-to-main` job, or by hand if it fails.

### Cutting a branch

```sh
git fetch origin --tags
git switch -c release/vX.Y vX.Y.Z
git push origin release/vX.Y
gh workflow run bsd-userland.yaml --ref release/vX.Y
gh workflow run host-vm.yaml --ref release/vX.Y
gh workflow run install-vm.yaml --ref release/vX.Y
```

`vX.Y.Z` is the line's newest release. Pushing the new branch needs a repository admin: the ruleset's required check blocks a branch created without it. The three runs started by hand give the gate a run of each VM workflow on the branch: a run on `main` never stands in for one ([section 3](#3-the-gate)).

## 8. Backporting a fix

1. **Label the `main` pull request** `backport/vX.Y` when its fix belongs in the line's next patch.
2. **Once it is merged, cherry-pick its commit** onto a branch from `release/vX.Y`, named `<type>/<summary>` like any other:

   ```sh
   git fetch origin
   git switch -c fix/<summary> origin/release/vX.Y
   git cherry-pick -x <main-commit>
   ```

   `-x` adds `(cherry picked from commit <main-commit>)` to the message.

3. **Open a pull request into `release/vX.Y`:**

   ```sh
   git push -u origin fix/<summary>
   gh pr create --base release/vX.Y --fill
   ```

   Its CI runs as on a pull request into `main`. Squash-merge it with the cherry-pick's message, which keeps the `(cherry picked from commit …)` line.

4. **When the cherry-pick doesn't apply** because `main` has rewritten the code, make the fix on the branch instead, in a pull request into `release/vX.Y` that names the `main` pull request or issue.
