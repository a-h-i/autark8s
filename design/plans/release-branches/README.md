# Patch releases from release branches: plan

A plan, not a description of the repo: nothing here is built yet. Tracks #188.

**Goal:** a fix reaches the adopters of the newest released minor line as a patch release, `vX.Y.Z`, tagged on a branch `release/vX.Y`, while `main` moves on to the next minor.

**State:** decided (below). The iterations: [iterations.md](iterations.md).

## The problem

- **A release is a tag on `main`.** A fix that must ship before the next minor ships with everything else on `main`, breaking changes included: `main`'s `docs/releases/next.md` has `## Breaking` lines today.
- **The gate counts only `main`.** `release.yaml` reads the runs of a push to `main` (`--branch main`, `.github/workflows/release.yaml:64`, `:87`) and refuses a tag whose commit has none. No CI workflow runs on a push to another branch (`on.push.branches: [main]` in `check.yaml:6`, `host-vm.yaml:11`, `install-vm.yaml:7`, `bsd-userland.yaml:6`, `python-unit.yaml:7`, `selinux.yaml:11`, `images.yaml:8`).
- **`autark8s update` refuses a release whose commit is not on `main`** (`CommitOnMain`, `cli/internal/update/releases.go:62-77`, called from `verify.go:50` and `:98`). It verifies every version between the pin and the target, so one patch tagged off `main` would stop every update across it.
- **`scripts/last-release` takes the newest release by date** (`scripts/last-release:13`). A v0.0.4 published after v0.1.0 would be the base of v0.1.1's upgrade test and of its Dependencies table.
- **GitHub marks the last published release Latest** (`release.yaml:246-248` passes no `--latest`): a patch to an older line would take the marker from a newer one.

## The policy

`docs/contributing/release-flow.md` gains it as a section, "Release branches" (see [Docs](#docs)).

- **One branch per minor line,** `release/vX.Y`, cut from the line's newest release tag. `release/v0.0` is cut from v0.0.3.
- **A fix lands on `main` first,** and is copied to the branch with `git cherry-pick -x`. A `main` pull request is squash-merged, so it is cherry-picked as its single `main` commit. When `main` has rewritten the code, the fix is made on the branch, in a pull request that names the `main` pull request or issue.
- **A patch carries** fixes, security fixes and dependency bumps for a CVE. No feature, nothing breaking, nothing an adopter must do beyond a step in the notes.
- **The label `backport/vX.Y`** on a `main` pull request marks it as a candidate for that line.
- **Only the newest released minor line gets patches.** A line ends when the next minor ships: v0.0 ends with v0.1.0.
- **Cherry-picks are by hand,** by the documented steps. A bot comes later, if they become a chore.
- **CI runs on `release/**`** from the first push.
- **Notes:**
  - the branch keeps its own `docs/releases/next.md`, and `scripts/prepare-release` runs on the branch;
  - each `docs/releases/vX.Y.Z.md` of a patch also lands on `main`, so `main` holds every release's notes. The release workflow opens the pull request ([below](#the-patchs-notes-reach-main)); the `next.md` lines the patch carries are dropped from `main`'s in the same pull request;
  - `main`'s next minor's notes and Dependencies are relative to the last patch, not to the line's first release.

## The design

### Workflows run on a release branch

- **Every CI workflow that runs on a push to `main` also runs on a push to `release/**`:** `check`, `bsd-userland`, `host-vm`, `install-vm`, `python-unit`, `selinux`, `images`, with the same path filters.
- **A cherry-pick reaches the branch in a pull request,** so `ci.yaml`'s gate, which already runs on a pull request into any branch, runs on it. It is squash-merged with the cherry-pick's message, which keeps git's `(cherry picked from commit …)` line.
- **What stays on `main` only** (accepted for the short v0.0 line): Renovate, the SELinux RPM publish (`selinux.yaml:73`), the scheduled image scans (`images.yaml`, default branch only), and `scripts/outdated`. A CVE bump on the branch is a cherry-pick of `main`'s.

### The gate learns the tag's branch

A tag has no branch. The gate takes it from where the commit is and from the tag's own version:

1. **The commit is on `main`** (an ancestor of `origin/main`, or its tip): the branch is `main`. A release branch's first commit is a `main` commit, and its runs are `main`'s.
2. **Else the commit is on `release/vX.Y`,** where `X.Y` is the tag's own minor: the branch is `release/vX.Y`.
3. **Else** the gate refuses: the tag is on neither `main` nor its line's branch. A tag `v0.1.2` on `release/v0.0` is refused.

The branch is not searched for among every `release/*` that holds the commit: a line's base commit sits on `main` and on the branch, and the tag's version names one line with no search.

With the branch known, the gate holds as today, on that branch:

- **Every push run on the tag's commit succeeded,** on that branch.
- **`check` ran on that commit.**
- **For `bsd-userland`, `host-vm` and `install-vm`, the newest run at or before the commit succeeded,** among that branch's runs (push, or started by hand: `gh workflow run host-vm.yaml --ref release/v0.0`). So a cherry-pick that touches a VM workflow's paths is tested on the branch, and a green run on `main` doesn't stand in for it.
- **A release branch with no run of one of those three** refuses the tag, naming the workflow and the command that starts it on the branch. `main`'s runs never count for a branch tag. So when a branch is cut, `bsd-userland`, `host-vm` and `install-vm` are started on it by hand; `bsd-userland` gains `workflow_dispatch` for it.

The gate's logic moves out of `release.yaml` into `scripts/release-gate <tag>`, which reads the runs with `gh` and the history with `git`. The workflow calls it. It is tested in `tests/scripts/release-gate.bats`, with a stub `gh` that answers from fixture runs, on a temporary git repository with a `main` and a `release/v0.0`: a script's behaviour is testable, a workflow's YAML is not.

### The workflow a branch tag runs

**The tag's own `release.yaml`, cherry-picked onto the branch.** A push of a tag runs the workflow file at the tag's commit, so the gate's change reaches a branch tag only as a commit on the branch. The change goes in on `main` first, and its commits are the first cherry-picks on `release/v0.0`.

- **Rejected: a stub `release.yaml` on the branch that calls a reusable workflow on `main`.** The stub still has to be cherry-picked, and the branch's tree would then be built, smoke-tested and published by `main`'s scripts and tool pins (`scripts/build-release`, `scripts/publish-oci`, `mise.lock`), which move with the next minor and may not fit a v0.0 tree. A fix to the release machinery would reach every line at once, untested on theirs.
- **The cost of the choice:** a later fix to the release machinery is cherry-picked to the open branch too. With one line open at a time, and v0.0 short, that is one more cherry-pick.
- **What stays read from `main`,** as today: the signing keys and `scripts/verify-release-tag` (`release.yaml:49`). A key removed on `main` stops counting for every line at once.

### `last-release` takes the highest version

- **`scripts/last-release [--before vX.Y.Z]`** prints the highest published full release by semver, leaving out drafts and pre-releases; with `--before`, the highest below that version. `--before vX.Y.Z-rc.N` means below `vX.Y.Z`.
- **`scripts/prepare-release vX.Y.Z`** builds Dependencies against `last-release --before vX.Y.Z`: v0.0.4's against v0.0.3, v0.1.0's against v0.0.4, the last patch of the line it follows.
- **The upgrade test** in a release run starts from `last-release --before <tag>`: `release.yaml` passes the tag to `host-vm`. v0.0.4 is tested from v0.0.3, never as a downgrade from v0.1.0.

### GitHub's Latest marker

- **A release below the highest published full release is published with `--latest=false`,** on both `gh release create` and the `gh release edit --draft=false` that publishes it: whether publishing a draft re-marks it Latest is a hunch to check on first use. The highest is `last-release` with no `--before`.
- **The website does not use the marker.** It was checked read-only in `a-h-i/autark8s.org`: `site.yml` rebuilds on the `autark8s-release` dispatch, and on a schedule, from every published full release GitHub lists; it doesn't read the dispatch's tag. `scripts/content/versions.ts` keeps the newest patch of each minor and makes the highest minor `latest`. So `docs/latest/` follows the highest version: v0.0.4 after v0.1.0 lands in `docs/v0.0/`, and `latest` stays on v0.1. Each minor's pages, its release notes included (`scripts/content/releases.ts`), come from the tree of its newest patch tag.

### The patch's notes reach `main`

- **A job `notes-to-main` in `release.yaml`,** after `release`, runs only when the release was published and the gate's branch is a `release/*`: `scripts/release-gate` prints the branch, and `commit-ci` gives it as an output.
- **It opens a pull request into `main`** from a branch `release-notes/vX.Y.Z`, made from `main`'s tip, that adds the tag's `docs/releases/vX.Y.Z.md`. A candidate, `vX.Y.Z-rc.N`, opens none. A release whose file is already on `main`, or whose branch exists, opens none again.
- **It never merges.** The pull request goes through `main`'s ruleset like any other. Its reviewer drops from `main`'s `next.md` the lines the patch carries, as a commit on the same branch.
- **Its token is the release GitHub App's** (`autark8s-release`, `vars.RELEASE_APP_CLIENT_ID` and `secrets.RELEASE_APP_PRIVATE_KEY`, as the `website` job uses them at `release.yaml:283-287`), made for this repository only, with `contents: write` and `pull-requests: write`.
  - **Not `GITHUB_TOKEN`:** a pull request it opens starts no workflow, so `ci.yaml`'s gate, which `main`'s ruleset requires, never runs, and the pull request can't merge without a push by hand.
  - **Not the Renovate app:** it is another identity with another purpose, and its key stays out of the release workflow, which already holds the release app's.
- **A failure of the job** leaves the release published. `cut-a-release.md` says to open the pull request by hand then.

### `autark8s update` across a branch release

These change on `main` only: a release branch never ships `update` to a line that lacks it. Built in iteration 4, with the step rule amended (below).

- **A release is accepted when its commit is on `main`, or on `release/vX.Y` for the tag's own minor.** `GitHub.Branch` replaces `CommitOnMain` and checks both, by the same compare API: `compare/main...<tag>`, then `compare/release%2FvX.Y...<tag>`, each accepted when the status is `behind` or `identical`. It returns the commit, as now; the cosign identity names it (`verify.go:177-185`). A tag on any other branch, or on a line's branch that isn't its own, is refused, naming both branches. A GitHub error refuses it too.
- **Why the check stays:** the signature proves the release workflow ran on `refs/tags/<version>`; the branch check adds that the commit went through a protected branch's review and CI, the two rulesets of [Settings](#settings-done-by-hand). A leaked signing key, or a tag pushed on a commit no one reviewed, still fails `update`. It also gives `update` the commit the identity needs.
- **An older line's patch is not a step to a newer line.** When the target is on a newer minor line than a release between the pin and the target, and that release's commit is on its line's `release/vX.Y` and not on `main`, `update` skips it: no verify, no commit, no snapshot (`withoutOlderLinesPatches`, `cli/internal/update/versions.go`). A fix lands on `main` first, so the newer line already holds it. v0.0.3 → v0.1.0 takes v0.1.0 alone, and its merges still bring the fixed files; a release of an older line that is on `main` stays a step. From v0.1 on, `--to` a patch of the project's line takes it, verified on its branch: `--to v0.1.1` with v0.2.0 out. v0.0.x's CLI has no `update`, so a v0.0.x patch, v0.0.4 included, is taken by hand by its release notes. A v0.0.4 project never goes back to v0.0.x: the newest full release is by semver (`versions.go`).
- **The next minor brings every change of the patches before it** (`release-flow.md` section 6), since an update to a newer line skips the patch. A patch's step is written on `main` first, in the next minor's snapshot, in the fix's pull request; the branch carries a copy registered under the patch's version, run only by an update to that patch with the patch's own CLI. Every such step works whether or not the patch was applied: add if missing, write a block if missing, or a three-way merge. A patch marked `DeployAlone` gives the next minor the same mark.
- **`main`'s next release is v0.1.0.** `main` holds a snapshot registered as v0.0.4 (`signatureCheckRelease`, `cli/internal/update/snapshot.go:42`) and breaking notes; v0.0.4 is now the branch's patch, so the snapshot, and every page that names v0.0.4 as the release that brings `update` (`design/plans/cli-update/`, `docs/releases/next.md`, `release-flow.md`), move to v0.1.0. Done in #191.

### Docs

- **`docs/contributing/release-flow.md`** gains:
  - "Release branches": the policy above;
  - "Backporting a fix": the label, `git cherry-pick -x`, the pull request into `release/vX.Y`, its squash message, and the fix made on the branch when `main` has rewritten the code;
  - in section 3, the gate on the tag's branch; the runs started by hand on a release branch, and on a branch when it is cut (built in iteration 2);
  - in section 2, `next.md` on the branch, and the patch's notes landing on `main`;
  - in section 4, `--latest=false` below the highest release.
- **`docs/contributing/cut-a-release.md`:** "Run on `main`" becomes "on `main`, or on `release/vX.Y` for a patch"; a section "Cutting a patch" with the order: cherry-picks merged, `prepare-release` on the branch, tag on the branch, then the pull request that `notes-to-main` opens, with `next.md`'s carried lines dropped; when the job failed, open that pull request by hand, from `release-notes/vX.Y.Z`.
- **`CONTRIBUTING.md:16`:** `main` and the `release/vX.Y` branches are the long-lived branches; work still happens on short-lived branches, and a cherry-pick branch is named `<type>/<summary>` like any other.
- **`check.yaml`'s header** names `release/**` beside `main`.

## Settings done by hand

A repository admin sets these; no code does.

- **A ruleset on `release/*`,** as `main`'s: the `ci.yaml` gate required, signed commits, no force-push, no deletion, changes by pull request.
- **The label `backport/v0.0`** in the repository.
- **The release GitHub App `autark8s-release` installed on `a-h-i/autark8s` too,** today on `a-h-i/autark8s.org` only, with `contents: write` and `pull-requests: write` on it.
- **Nothing in the website repository.** `docs/latest/` already follows the highest version ([above](#githubs-latest-marker)).

## Accepted gaps for the v0.0 line

- No Renovate on the branch: a CVE bump is cherry-picked from `main`.
- No SELinux RPM publish from the branch.
- No scheduled image scans of the branch.

## First use

1. The iterations that land on `main` and are cherry-picked ([iterations.md](iterations.md), 1 to 3) merge.
2. The ruleset and the label are set.
3. `release/v0.0` is cut from v0.0.3 and pushed: `git switch -c release/v0.0 v0.0.3 && git push origin release/v0.0`. Once iteration 2's cherry-pick is on it, `bsd-userland`, `host-vm` and `install-vm` are started on it by hand (`release-flow.md` section 3).
4. Pull requests into `release/v0.0`, in order: the cherry-picks of iterations 1 to 3; then #185, `git cherry-pick -x cae9546`, with two conflicts resolved by hand:
   - `docs/releases/next.md`: the branch's own notes take #185's lines;
   - `kubernetes/apps/lgtm/mimir/podmonitor.yaml`: v0.0.3 predates #158, so on v0.0.3's `keep` rule (about line 20) `cortex_alertmanager_notifications_failed_total` becomes `cortex_alertmanager_(notifications_failed_total|config_last_reload_successful)`, with no `;` suffix. v0.0.4 keeps #185's alert.
5. `scripts/prepare-release v0.0.4` on the branch; tag `v0.0.4-rc.1` on the branch, signed.
6. Done when the release workflow of `v0.0.4-rc.1` passes the gate on `release/v0.0` and publishes a pre-release.

## Alternatives

- **A hotfix tag on a detached commit, with no branch:** rejected. Nothing runs CI on it, and the next patch starts again from nothing.
- **Patches for every released minor line:** rejected. One open line keeps the cherry-picks and the CI cost to one branch.
- **Dropping `update`'s branch check, and relying on the signature alone:** rejected ([above](#autark8s-update-across-a-branch-release)).
- **Falling back to `main`'s run for a VM workflow with no run on the branch:** rejected. It reads "no run" as "tested on `main`", which a run skipped by `[skip ci]`, a deleted run or a failed query breaks; one run started by hand when the branch is cut costs less.
- **Taking the tag's branch from any `release/*` that holds the commit:** rejected. A line's base commit is on `main` and on its branch, and the tag's version already names the line.
