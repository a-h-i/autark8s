# Cutting a release

- **The goal:** a tag `vX.Y.Z` marks a release, and `docs/releases/vX.Y.Z.md` says what changed in it and which pins moved.
- **Triggered by:** you decide that what is on `main` is ready to publish, or that the fixes on a release branch are ready to ship as a patch.

Run every command from the repo root, on `main`, or on `release/vX.Y` for a patch made of cherry-picks ([section 6](#6-cutting-a-patch)), with everything committed and `gh` signed in.

## 1. While you work

**A change an adopter must know about or act on adds a note file** to `docs/releases/unreleased/` in the same change. [The release flow](release-flow.md#2-the-notes-and-scriptsprepare-release) says what a note holds and which changes get one.

**The release's checklist is an issue,** titled `vX.Y checklist` for a major or minor release, such as `v0.2 checklist`, with the label `area/ci`. It lists what can only be done once a candidate of that release exists: a run that needs a published tag, or a step by hand. A change that leaves such a step adds a line to it in the same pull request, with what to run and what shows it worked, and creates the issue when there is none. A patch release has no checklist.

## 2. Prepare the release

```sh
scripts/prepare-release vX.Y.Z
```

It writes `docs/releases/vX.Y.Z.md`: changie builds it from the note files, by heading and area, and adds a `## Dependencies` table of the pins added, removed or changed since the highest published full release below the version. It first moves the note files from `docs/releases/unreleased/` into `docs/releases/vX.Y.Z/`, which stays in the repo. It refuses a version that is not `vX.Y.Z`, a version already tagged `vX.Y.Z` (a `-rc.N` tag is fine), and uncommitted changes outside `docs/releases/`.

Read `vX.Y.Z.md`. If a note is unclear, edit its file in `docs/releases/vX.Y.Z/` (or in `unreleased/`, for one not yet moved) and run the script again, with no commit between: it rebuilds the whole file, so an edit to `vX.Y.Z.md` itself is lost. Then run the commands it prints:

```sh
git add -A docs/releases ':!docs/releases/adi'
git commit -m "docs: prepare vX.Y.Z release notes"
git tag -s vX.Y.Z-rc.1 -m vX.Y.Z-rc.1
```

When it changed nothing (a later candidate with no new note, or a tag for the release), there is nothing to commit: tag the current head of `main`.

## 3. Test the candidate

Push `main`, wait until its CI is green, then push the tag. The tag's run stops if the commit's CI has not finished or has failed.

```sh
git push origin main
gh run watch    # or: gh run list --commit "$(git rev-parse HEAD)"
git push origin vX.Y.Z-rc.1
```

A tag pushed too early is fixed by re-running its `release` run once CI is green (`gh run rerun <id>`).

For a major or minor release, work through the issue `vX.Y checklist` on the first candidate: run each line, tick it, and write the result under it. A line that fails gets a fix on `main` and another candidate. The release is tagged only when every line is ticked.

Commits keep landing on `main` as usual, and their notes are files in `docs/releases/unreleased/`. There is one notes file per version, none per candidate.

To tag another candidate, run `scripts/prepare-release vX.Y.Z` again, commit its output, and tag that commit `vX.Y.Z-rc.2`, and so on. A run for a version whose notes exist moves the notes added since into `docs/releases/vX.Y.Z/` and rebuilds `vX.Y.Z.md` from that folder, and refreshes its `## Dependencies` table.

## 4. Tag the release

Run `scripts/prepare-release vX.Y.Z` once more: it takes the notes added since the last candidate and rebuilds the same file. Commit its output, or when it changed nothing use the current head of `main`, and tag that commit. Push `main`, wait until its CI is green, then push the tag.

```sh
git tag -s vX.Y.Z -m vX.Y.Z
git push origin main
gh run watch    # or: gh run list --commit "$(git rev-parse HEAD)"
git push origin vX.Y.Z
```

The tag is the only version.

## 5. Watch the release

- Watch the `release` workflow of the tag. On success there is a GitHub release for it, marked prerelease for a `-rc.N` tag.
- Once the release itself is out, close its `vX.Y checklist` issue as completed.
- A failure before publishing: fix the cause and re-run the workflow. A published release never changes: a mistake in it ships as a patch.
- The `website` job sends the release event to the website, only for a published release. If it fails, run the website's own workflow by hand.
- For `vX.Y.0`, the `release-branch` job cuts `release/vX.Y` at the tag and starts the VM workflows on it, so the line's patches have a branch. If it fails: [Cutting a branch](release-flow.md#cutting-a-branch).
- The `reference-update` job opens a pull request into `main` that moves `examples/reference` to the release with its own `autark8s update`. What to do with it: [Release flow](release-flow.md#5-releasing-step-by-step), step 5.
- A release below the highest published full release is not marked Latest on GitHub: the marker stays on the highest.
- Once only: the variable `RELEASE_APP_CLIENT_ID` and the secret `RELEASE_APP_PRIVATE_KEY` of the GitHub App `autark8s-release` must be set on this repo, and the app installed on it with `contents: write` and `pull-requests: write`.

## 6. Cutting a patch

A patch, `vX.Y.Z` with `Z` above 0, is tagged on its line's branch, `release/vX.Y`, which the release workflow cut when `vX.Y.0` was published, or on `main` for [a patch by fast-forward](#a-patch-by-fast-forward). [The release flow](release-flow.md#7-release-branches) says what a patch carries and how a fix reaches the branch.

### A patch by cherry-pick

1. **The cherry-picks are merged** into `release/vX.Y`, each by its pull request, which the backport workflow opens for a `main` pull request labelled `backport/vX.Y` ([Backporting a fix](release-flow.md#8-backporting-a-fix)). Every step `main` registers under the patch's version [is among them](release-flow.md#6-a-snapshot-for-autark8s-update).
2. **Prepare it on the branch:** sections 2 to 4, with `release/vX.Y` in place of `main`. `scripts/prepare-release` takes the branch's own note files.

   ```sh
   git switch release/vX.Y
   git pull
   scripts/prepare-release vX.Y.Z
   ```

3. **Tag on the branch,** and push the branch and the tag as in sections 3 and 4. The gate counts only the branch's runs: if it names a workflow with no run on the branch, start it there by hand (`gh workflow run <workflow>.yaml --ref release/vX.Y`) and re-run the release once it is green.
4. **Merge the notes into `main`.** Once the release is published, its `notes-to-main` job opens a pull request into `main` from `release-notes/vX.Y.Z` that adds `docs/releases/vX.Y.Z.md` and the patch's `docs/releases/vX.Y.Z/` folder, and deletes from `main`'s `docs/releases/unreleased/` the note files of the same names. It merges as it is.

If `notes-to-main` failed, open the pull request by hand, from a checkout with the tag fetched:

```sh
git fetch origin --tags
scripts/notes-to-main vX.Y.Z
```

It makes `release-notes/vX.Y.Z` as the job would. If the job pushed that branch but opened no pull request, it pushes nothing and opens the pull request for it. Re-running the failed job does the same.

### A patch by fast-forward

For the newest minor line, when `main` holds nothing [a patch can't carry](release-flow.md#a-patch-by-fast-forward):

1. **Check that the branch can be fast-forwarded.** This prints nothing when `main` has all of the branch's commits. If it prints any, see [A branch with commits of its own](#a-branch-with-commits-of-its-own) first:

   ```sh
   git fetch origin
   git log --oneline origin/main..origin/release/vX.Y
   ```

2. **Prepare and tag the patch on `main`,** by sections 2 to 4.
3. **Once it is published, move the branch to the tag.** The ruleset lets only an admin push to it, and git refuses a push that is not a fast-forward:

   ```sh
   git push origin 'vX.Y.Z^{commit}:refs/heads/release/vX.Y'
   ```

### A branch with commits of its own

The branch can be reset to the tag when `main` has everything on it and no release needs its commits:

1. **Find each commit's change on `main`.** A backport's message names its `main` commit, `(cherry picked from commit …)`. A commit with no such line needs its change found on `main` by reading it:

   ```sh
   git log origin/main..origin/release/vX.Y
   ```

2. **Check that no tag is on them.** This prints nothing:

   ```sh
   git tag --merged origin/release/vX.Y --no-merged origin/main
   ```

3. **Close the open pull requests into the branch.**
4. **Prepare, tag and publish the patch on `main`,** then reset the branch to the tag in place of the push of step 3 above. `<old-commit>` is the branch's head you checked: the push is refused if the branch has moved since.

   ```sh
   git push --force-with-lease=release/vX.Y:<old-commit> origin 'vX.Y.Z^{commit}:refs/heads/release/vX.Y'
   ```

If a commit's change is not on `main`, or a release is tagged on one, cut the patch [by cherry-pick](#a-patch-by-cherry-pick).
