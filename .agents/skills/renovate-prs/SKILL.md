---
name: renovate-prs
description: Use when asked to go through, triage, fix, merge or backport autark8s's Renovate pull requests (autark8s-renovate[bot]), to bring upstream's patch releases to the release lines, or to run the dependency update round. Assesses each open Renovate pull request against upstream's notes and the repo's use of the dependency, fixes red ones on their branch, proves runtime bumps live, merges what it may, labels CVE fixes for backport to the release lines that ship them, opens a pull request into a release line for an upstream patch `main` cannot give it, and files breaking upgrades as issues.
---

# Renovate pull requests

Renovate (`autark8s-renovate[bot]`) opens one pull request per dependency update. This round takes each to a decision: merged, ready for the maintainer, or held with an issue that says why. Renovate runs on `main` only, so the round then looks at each release line for the patches upstream has published for what that line ships.

## Rules

- **`DO NOT MERGE` is the maintainer's hold.** Skip a pull request that carries it: don't assess, fix or comment. Add it yourself only with the issue that explains it, and only the maintainer removes one you didn't add.
- **What you may merge** (step 5 says how):
  - **A CI-only bump,** once its checks pass: GitHub Actions, the tools in `mise.toml` that only CI and contributors use (not one pinned in `cli/internal/project/starter/mise/autark8s.toml` too, which the CLI gives to projects), test images, scanners. It may change `.github/` or `mise.toml` (`CONTRIBUTING.md`, "What agents merge") only while every commit on its branch is Renovate's and the change is the version or digest pin it wrote, with the lock file entries it wrote for it.
  - **Nothing else, yet.** A CI-only bump with a commit of yours on its branch, such as a step 3 fix, is marked ready for the maintainer. A runtime bump that passes, with its proof, is marked ready for the maintainer. A major or breaking upgrade is the maintainer's call.
- **A runtime bump** changes what an adopter runs: an image, a chart, a Talos or Kubernetes version, a Flux or Cilium release, a module provider, a host package or a CLI dependency in a published part (`docs/contributing/release-flow.md`, "What a release publishes").
- **A fix on Renovate's branch** stays the bump's own: a changed call, a regenerated or vendored file, a fixture or a test that pinned the old version. Anything larger is an issue, and the pull request is held.
- **A release line is the maintainer's.** You open pull requests into a `release/` branch, and never merge one or push to the branch.
- **Follow `AGENTS.md`** (checks, safety rules), `docs/contributing/live-proofs.md` and `docs/contributing/release-flow.md` ("Release branches").
- **Secrets:** never open a `*.sops.yaml` or anything under `~/.ssh/`.

## 1. List the open pull requests

```sh
gh pr list --author 'app/autark8s-renovate' --state open --json number,title,labels,headRefName,body,statusCheckRollup,createdAt
```

Leave out those labelled `DO NOT MERGE`. Read the last comment on the open issue `Renovate: run log` (label `agent/renovate`) for what the last run left waiting.

## 2. Assess each

1. **What changes:** the dependency, from and to, and the kind: digest, patch, minor or major.
2. **Where the repo uses it:** search for the name and the old version. Sort it as CI-only or runtime, and name the published parts it reaches, if any.
3. **What upstream says:** read the release notes or changelog between the two versions. Note breaking changes, removed settings, migrations and CVEs fixed. A pull request from `osvVulnerabilityAlerts` names its advisory.
4. **The checks:** green, red or pending. For red, first compare the branch's base with `origin/main`, then read the failing job's log:
   - **A merge since the base touches the same files or the failing job,** or **the log shows a cause the bump did not make:** rebase it through the Dependency Dashboard issue, a-h-i/autark8s#3. Tick the `<!-- rebase-branch=<headRefName> -->` checkbox under "Open" in the issue's body, and mark the pull request **wait** until the next round. Ticking is an edit by a person, and that starts the `renovate` workflow (`.github/workflows/renovate.yaml`), which runs `scripts/outdated --scheduled`; the checkbox in the pull request's own body starts no run until the next daily one. Sign in as a user: an edit by an app token starts nothing. A branch with a commit of yours is not rebased this way, because Renovate rebuilds the branch and drops it: rebase it in its worktree (`git rebase origin/main`, then `git push --force-with-lease`).
   - **It fails again on the current base:** stop the run (`Stopped:` in the log), and file an issue for the flaky check as step 6 says.
   - Never re-run jobs on an old base.
   - **Otherwise** the bump caused it: find the cause.

   ```sh
   gh issue view 3 --json body -q .body > /tmp/dashboard.md
   sed -i 's|- \[ \] \(<!-- rebase-branch=<headRefName> -->\)|- [x] \1|' /tmp/dashboard.md
   gh issue edit 3 --body-file /tmp/dashboard.md
   ```

Then one verdict each:

| Verdict   | When                                                                            |
| --------- | ------------------------------------------------------------------------------- |
| **merge** | CI-only, only Renovate's commits, checks green, nothing breaking upstream       |
| **fix**   | checks red, or upstream needs a change the repo can make on the branch          |
| **prove** | runtime, checks green, nothing breaking upstream                                |
| **hold**  | major, breaking, a migration an adopter must run, or a fix larger than the bump |
| **wait**  | checks pending, or another pull request must land first: say which              |

## 3. Fix

In a worktree on Renovate's branch:

```sh
git fetch origin
git worktree add .claude/worktrees/renovate-<n> origin/<headRefName>
git -C .claude/worktrees/renovate-<n> switch -c <headRefName> --track origin/<headRefName>
```

- Make the smallest change that fixes the cause, and run the check or test that failed.
- Commit as `fix(deps): <what the update needed>`, and push to the same branch. Renovate stops rebasing a branch someone else committed to. A CI-only bump with your commit on it is no longer the exception in `CONTRIBUTING.md` ("What agents merge"): its verdict is ready for the maintainer, not merge.
- A runtime bump an adopter must act on, or that changes what they see, adds its note in `docs/releases/unreleased/` (`docs/contributing/release-flow.md`, "The notes, and `scripts/prepare-release`"). The release's Dependencies section lists every pin by itself: no note just for a version change.
- When the fix needs a decision, or is more than the bump's own change, revert it, file an issue and hold.

Then assess the pull request again from its checks.

## 4. Prove a runtime bump

Run the proof `docs/contributing/live-proofs.md` names for what the dependency reaches: the host VM tests for host packages, a cluster on the dev platform for images, charts, Talos and Kubernetes, a throwaway project for the CLI. Comment the command and its result on the pull request.

When no machine can run it, comment why and what would, and treat it as proven by its checks alone; the ready list says so.

## 5. Merge

Only a pull request whose verdict is **merge**, once its checks pass, squash-merged with its title. A CI-only bump merges only when `gh pr view <n> --json commits` shows every commit authored by `autark8s-renovate[bot]`, and `gh pr diff <n>` shows only the version or digest pin and its lock file entries; otherwise it is ready for the maintainer.

```sh
gh pr merge <n> --squash --subject "<title> (#<n>)" --body "<first lines of its description>"
```

Never merge a pull request with a failing or pending required check, or with `DO NOT MERGE`, and never merge into a `release/` branch.

When GitHub refuses a merge, record its reason as found, not a guess: `gh pr view <n> --json mergeStateStatus,mergeable,reviewDecision` and the branch's rules (`gh api repos/a-h-i/autark8s/rules/branches/main`). Mark it **wait**, with that reason, or "reason not found" and what was checked.

## 6. Hold

Label the pull request `DO NOT MERGE`, and file one issue in the problem shape `CONTRIBUTING.md` ("Issues") gives: what the upgrade breaks or needs, with upstream's notes and the repo's `file:line`; why it matters; what must keep holding; open questions. Labels: the `area/` label, `enhancement` (or `security` for a CVE), `agent/renovate`. Comment the issue's number on the pull request.

## 7. Backport

A dependency update goes to a release line only when all hold:

- **It is a fix the line may carry:** a vulnerability or data loss for the newest line and an older line within its window, a bug an adopter can hit for the newest line only (`SECURITY.md`, "Supported versions"; `release-flow.md`, "Release branches"). Never a feature or anything breaking. Upstream sets a ceiling: a line gets an upstream fix only while upstream still patches the version it ships.
- **It reaches a part the autark8s tag publishes:** the CLI, the tools, the host collection, `kubernetes/` or `tofu/modules/`. The dev platform, ADI, CI, the website and contributor tools are released from `main` or not at all: never backported.
- **The line ships a version from before the fix:** check with `git show origin/release/vX.Y:<file>` for each live line (`git branch -r --list 'origin/release/*'`).

Then add `backport/vX.Y` for each such line, before or after the merge; the backport workflow opens the pull request.

CI is never backported, GitHub Actions and the workflows' tools included, whatever CVE it fixes: none of it is in what the tag publishes. A change in `.github/workflows/` that does pass all three, such as a version pin a release build bakes into a published part, is backported by hand (`release-flow.md`, "Backporting a fix"): list it for the maintainer instead.

## 8. Patch the release lines

Step 7 covers a fix `main` carries as the same bump. This step covers the rest: a line whose dependency has a newer patch upstream that `main` never had, because `main` is already on a later minor or major of it, or its bump does not cherry-pick.

For each line that still gets fixes (`SECURITY.md`, "Supported versions"; `git branch -r --list 'origin/release/*'`):

```sh
git worktree add .claude/worktrees/deps-vX.Y origin/release/vX.Y
(cd .claude/worktrees/deps-vX.Y && scripts/outdated)
```

Take only the lines of kind **patch**, for a pin in a part the autark8s tag publishes (step 7's second rule). For each, read upstream's notes between the two versions, then keep it when:

- **It fixes a vulnerability,** in the newest line and an older line within its window (`SECURITY.md`, "Supported versions").
- **It fixes data loss,** in the same lines.
- **It fixes a bug an adopter of this line can hit,** in the newest line only. Name the setting, command or path in the repo that reaches it; a fix for a feature autark8s does not use is left out.

Leave it out when the patch brings a feature, a changed default, a migration or anything an adopter must do beyond a step in the notes: a patch release carries none of those. When upstream no longer patches the version the line ships, or it is a vulnerability fix the line cannot take that way, file an issue as step 6 says, without the label, and say which newer line carries the fix.

Drop one that an open pull request into the line already makes, and one step 7 has labelled. Then, one pull request per dependency and line:

```sh
git -C .claude/worktrees/deps-vX.Y switch -c fix/<dependency>-<version>-vX.Y
```

1. Change the pin, and what the bump itself needs, as step 3 says, with its note in the branch's `docs/releases/unreleased/` when an adopter must act or sees a change.
2. Run the checks that cover it, and commit as `fix(deps): update <dependency> to <version>`.
3. Push the branch: `git -C .claude/worktrees/deps-vX.Y push -u origin fix/<dependency>-<version>-vX.Y`.
4. Open it into the line: `gh pr create --base release/vX.Y --head fix/<dependency>-<version>-vX.Y`, titled as the commit. The description's first lines say what upstream fixed, with a link to its notes or advisory, why this line needs it, and why it is not a cherry-pick from `main`. Labels: the `area/` label, `agent/renovate`, and `security` for a vulnerability.
5. Prove it as step 4 says, from this branch, and comment the command and its result on the pull request.

Remove the worktree once its pull requests are open.

## 9. Log the run

Comment on the log issue, labelled `agent/renovate`, in the form `.agents/review-boards/run-log.md` gives. This board's own lines:

```text
Merged: #<n> <dep> <from> → <to>, ... | none
Ready for the maintainer: #<n> <dep>: <proof run, or why none> | none
Held: #<n> → issue #<m>, ... | none
Backport: #<n> → backport/vX.Y, ... | by hand: #<n> | none
Release lines: #<n> <dep> <from> → <to> into release/vX.Y, ... | none
Left out: <dep> <version> on vX.Y: <why>, ... | none
Skipped (DO NOT MERGE): #<n>, ... | none
```

## 10. Report

The first line says what was merged, what is ready for the maintainer, what was held and what was opened into a release line. Then one line for each pull request. End with at most one question.
