# Cutting a release

- **The goal:** a tag `vX.Y.Z` marks a release, and `docs/releases/vX.Y.Z.md`, its update guide, says what to do, what changed and which versions an adopter runs moved.
- **Triggered by:** you decide that what is on `main` is ready to publish, or that the fixes on a release branch are ready to ship as a patch.

Every release is tagged on its line's branch, `release/vX.Y`, once the branch's CI is green. [The release flow](release-flow.md#7-release-branches) says why.

| You release                                                  | The notes are prepared on | The branch                          | Steps                                       |
| ------------------------------------------------------------ | ------------------------- | ----------------------------------- | ------------------------------------------- |
| A minor's first candidate                                    | `main`                    | is created from `main`              | sections 2 to 5                             |
| A later candidate, or `vX.Y.0`                               | `main`                    | is moved up to `main`               | sections 2 to 5                             |
| A patch, while `main` holds nothing that a patch can't carry | `main`                    | is moved up to `main`               | [by fast-forward](#a-patch-by-fast-forward) |
| Any other patch                                              | `release/vX.Y`            | takes cherry-picks, by pull request | [by cherry-pick](#a-patch-by-cherry-pick)   |

Run every command from the repo root, with everything committed and `gh` signed in. Creating or moving the branch, and pushing a tag, take an admin.

## 1. While you work

**A change an adopter must know about or act on adds a note file** to `docs/releases/unreleased/` in the same change. [The release flow](release-flow.md#2-the-notes-and-scriptsprepare-release) says what a note holds and which changes get one.

**The release's checklist is an issue,** titled `vX.Y checklist` for a major or minor release, such as `v0.2 checklist`, with the label `area/ci`. It lists what has to be shown before the release is tagged. A change that leaves something to show adds a line to it in the same pull request, with what to run and what shows it worked, and creates the issue when there is none. Run each line at the earliest of these points that can show it, tick it, and write the result under it:

1. **As soon as its feature is merged,** on a dev build from `main`.
2. **Once all of the release's features are merged,** in one combined run that takes one project through all of them on a dev build.
3. **On the first candidate,** only what needs a published release: the published CLI and artifacts install and verify, a released CLI hands `autark8s update` over to the new one, and a real project goes through that update. So do the lines touched by a change made since the combined run.

A patch release has no checklist.

## 2. Prepare the notes

```sh
scripts/prepare-release vX.Y.Z
```

It writes `docs/releases/vX.Y.Z.md`: changie builds it from the note files, by heading and area, and adds a [`## Versions` section](release-flow.md#the-versions-section) for what an adopter runs that moved since the highest published full release below the version. It first moves the note files from `docs/releases/unreleased/` into `docs/releases/vX.Y.Z/`, which stays in the repo, and the [update journey's](update-journey.md#4-a-releases-manual-steps) scripts from `tests/update-journey/unreleased/` into `tests/update-journey/vX.Y.Z/`. It refuses a version that is not `vX.Y.Z`, a version already tagged `vX.Y.Z` (a `-rc.N` tag is fine), and uncommitted changes outside `docs/releases/` and those two folders of the journey.

Read `vX.Y.Z.md`, the `Versions` tables included. If a note is unclear, edit its file in `docs/releases/vX.Y.Z/` (or in `unreleased/`, for one not yet moved) and run the script again, with no commit between: it rebuilds the whole file, so an edit to `vX.Y.Z.md` itself is lost.

**A minor release has two files you write,** in `docs/releases/vX.Y.Z/` ([what each holds](release-flow.md#the-announcement-and-the-steps)):

- `announcement.md`, the release's description. `vX.Y.0` is refused without it; a candidate can go without.
- `steps.md`, the steps someone updating takes. Check it against the notes with an action, which the script lists, and run the script again after writing it.

To see the description a tag would get, from a checkout of its commit: `scripts/release-description <tag>`.

Commit the output with the `git add` and `git commit` the script prints, and merge it to `main`. The tag it prints comes later, in section 4.

There is one notes file per version, none per candidate. Run the script again for the next candidate and for the release: it adds the notes written since. When it changes nothing, there is nothing to commit, and `<commit>` below is the head of `main`.

## 3. Put the branch on the commit

`<commit>` is the commit of `main` that holds the notes. All of `main` up to it ships.

**The line has no branch yet:** create it. The script starts the VM workflows and `macos` on it too. If it fails after it created the branch, run it again with the same commit.

```sh
git fetch origin
scripts/cut-release-branch vX.Y <commit>
```

**The branch exists:** move it up. git refuses a push that is not a fast-forward.

```sh
git fetch origin
git push origin <commit>:refs/heads/release/vX.Y
gh workflow run macos.yaml --ref release/vX.Y
```

Wait until the branch's CI is green:

```sh
gh run list --branch release/vX.Y
```

When it finds a fault, fix it on `main`, run section 2 again if the fix has a note or a script for the journey, and move the branch up again.

## 4. Tag it

`<tag>` is `vX.Y.Z-rc.N`, with the next number, for a candidate, and `vX.Y.Z` for the release. A major or minor release gets a candidate first. A patch can go without one.

When the release needs a package version that was just merged, see that its `rpm-publish` or `deb-publish` run on `main` is green. The gate doesn't read it.

Tag the commit, and ask the gate before you push the tag:

```sh
git fetch origin
git tag -s <tag> -m <tag> <commit>
scripts/release-gate <tag>
git push origin <tag>
```

To release without `macos` when GitHub has no macOS runner, start the release by hand with `publish=true` and `without_macos=true` ([The gate](release-flow.md#3-the-gate)).

A tag pushed too early is fixed by re-running its `release` run once the CI is green (`gh run rerun <id>`).

For a major or minor release, run what the [`vX.Y checklist` issue](#1-while-you-work) leaves for the first candidate. A line that fails there gets a fix on `main` and another candidate. The release is tagged only when every line is ticked.

After a candidate, do sections 2 and 3 once more for the release. The tag is the only version.

## 5. Watch the release

- Watch the `release` workflow of the tag. On success there is a GitHub release for it, marked prerelease for a `-rc.N` tag.
- Once the release itself is out, close its `vX.Y checklist` issue as completed.
- A failure before publishing: fix the cause and re-run the workflow. A published release never changes: a mistake in it ships as a patch.
- The `website` job sends the release event to the website, only for a published release. If it fails, run the website's own workflow by hand.
- The `reference-update` job opens a pull request into `main` that moves `examples/reference` to the release with its own `autark8s update`. What to do with it: [Release flow](release-flow.md#5-releasing-step-by-step), step 5.
- A release below the highest published full release is not marked Latest on GitHub: the marker stays on the highest.
- Once only: the variable `RELEASE_APP_CLIENT_ID` and the secret `RELEASE_APP_PRIVATE_KEY` of the GitHub App `autark8s-release` must be set on this repo, and the app installed on it with `contents: write` and `pull-requests: write`.

## 6. Cutting a patch

[The release flow](release-flow.md#7-release-branches) says what a patch carries and how a fix reaches the branch.

### A patch by fast-forward

For the newest minor line, when `main` holds nothing [a patch can't carry](release-flow.md#a-patch-by-fast-forward):

1. **Check that the branch can be moved up.** This prints nothing when `main` has all of the branch's commits. If it prints any, see [A branch with commits of its own](#a-branch-with-commits-of-its-own) first:

   ```sh
   git fetch origin
   git log --oneline origin/main..origin/release/vX.Y
   ```

2. **Follow sections 2 to 5.**

### A patch by cherry-pick

1. **The cherry-picks are merged** into `release/vX.Y`, each by its pull request, which the backport workflow opens for a `main` pull request labelled `backport/vX.Y` ([Backporting a fix](release-flow.md#8-backporting-a-fix)). Every step `main` registers under the patch's version [is among them](release-flow.md#6-a-snapshot-for-autark8s-update).
2. **Prepare the notes on a short-lived branch** from `release/vX.Y`, as in section 2, and merge the pull request into `release/vX.Y`. `scripts/prepare-release` takes the branch's own note files.

   ```sh
   git fetch origin
   git switch -c docs/prepare-vX.Y.Z origin/release/vX.Y
   scripts/prepare-release vX.Y.Z
   ```

   Commit with the `git add` and `git commit` the script prints, then push the branch and open a pull request into `release/vX.Y`:

   ```sh
   git push -u origin docs/prepare-vX.Y.Z
   gh pr create --base release/vX.Y --fill
   ```

3. **Tag the head of `release/vX.Y`** once its CI is green, as in section 4. If the gate names a workflow with no run on the branch, start it: `gh workflow run <workflow>.yaml --ref release/vX.Y`.
4. **Merge the notes into `main`.** Once the release is published, its `notes-to-main` job opens a pull request into `main` from `release-notes/vX.Y.Z` that adds `docs/releases/vX.Y.Z.md` and the patch's `docs/releases/vX.Y.Z/` and `tests/update-journey/vX.Y.Z/` folders. For a patch of the newest line, it also deletes from `main`'s `docs/releases/unreleased/` the note files of the same names, and from `tests/update-journey/unreleased/` the unchanged scripts it released. It merges as it is.
5. **Check `tests/update-journey/unreleased/` only when a script stays there.** For a patch of the newest line, `notes-to-main` leaves a script in `main`'s `tests/update-journey/unreleased/` when `main`'s copy differs from the released one; remove it in a pull request only if the next version should not carry it. For an older line, the copy stays in `unreleased/` for the newer line's next release.

If `notes-to-main` failed, re-run it, or do the same by hand, from a checkout with the tag fetched:

```sh
git fetch origin --tags
scripts/notes-to-main vX.Y.Z
```

It opens nothing when `main` already has `docs/releases/vX.Y.Z.md`. If the version was prepared on `main` before it turned to cherry-picks, bring the branch's notes to `main` by hand.

### A branch with commits of its own

The branch can be reset to a commit of `main` when `main` has everything on it and no release needs its commits:

1. **Find each commit's change on `main`.** A backport's message names its `main` commit, `(cherry picked from commit …)`. A commit with no such line needs its change found on `main` by reading it:

   ```sh
   git log origin/main..origin/release/vX.Y
   ```

2. **Check that no tag is on them.** This prints nothing:

   ```sh
   git tag --merged origin/release/vX.Y --no-merged origin/main
   ```

3. **Close the open pull requests into the branch.**
4. **Prepare the notes on `main`** (section 2), then reset the branch in place of the push of section 3, and start the VM workflows, which [a reset can leave out](release-flow.md#what-starts-on-the-branch), and `macos`, which no push starts. `<old-commit>` is the branch's head you checked (the top commit from step 1): the push is refused if the branch has moved since.

   ```sh
   git push --force-with-lease=release/vX.Y:<old-commit> origin <commit>:refs/heads/release/vX.Y
   gh workflow run host-vm.yaml --ref release/vX.Y
   gh workflow run install-vm.yaml --ref release/vX.Y
   gh workflow run macos.yaml --ref release/vX.Y
   ```

5. **Follow sections 4 and 5.**

If a commit's change is not on `main`, or a release is tagged on one, cut the patch [by cherry-pick](#a-patch-by-cherry-pick).
