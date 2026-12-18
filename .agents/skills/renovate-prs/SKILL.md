---
name: renovate-prs
description: Use when asked to go through, triage, fix, merge or backport autark8s's Renovate pull requests (autark8s-renovate[bot]), or to run the dependency update round. Assesses each open Renovate pull request against upstream's notes and the repo's use of the dependency, fixes red ones on their branch, proves runtime bumps live, merges what it may, labels CVE fixes for backport to the release lines that ship them, and files breaking upgrades as issues.
---

# Renovate pull requests

Renovate (`autark8s-renovate[bot]`) opens one pull request per dependency update. This round takes each to a decision: merged, ready for the maintainer, or held with an issue that says why.

## Rules

- **`DO NOT MERGE` is the maintainer's hold.** Skip a pull request that carries it: don't assess, fix or comment. Add it yourself only with the issue that explains it, and only the maintainer removes one you didn't add.
- **What you may merge** (step 5 says how):
  - **A CI-only bump,** once its checks pass: GitHub Actions, the tools in `mise.toml` that only CI and contributors use, test images, scanners.
  - **Nothing else, yet.** A runtime bump that passes, with its proof, is marked ready for the maintainer. A major or breaking upgrade is the maintainer's call.
- **A runtime bump** changes what an adopter runs: an image, a chart, a Talos or Kubernetes version, a Flux or Cilium release, a module provider, a host package or a CLI dependency in a published part (`docs/contributing/release-flow.md`, "What a release publishes").
- **A fix on Renovate's branch** stays the bump's own: a changed call, a regenerated or vendored file, a fixture or a test that pinned the old version. Anything larger is an issue, and the pull request is held.
- **Follow `AGENTS.md`** (checks, safety rules) and `docs/contributing/live-proofs.md`.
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
4. **The checks:** green, red or pending. For red, first compare the branch's base with `origin/main`: when a merge since then touches the same files or the failing job, tick the rebase checkbox in the pull request's body and mark it **wait** until the next round; never re-run jobs on an old base. Otherwise read the failing job's log and find the cause.

Then one verdict each:

| Verdict   | When                                                                            |
| --------- | ------------------------------------------------------------------------------- |
| **merge** | CI-only, checks green, nothing breaking upstream                                |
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
- Commit as `fix(deps): <what the update needed>`, and push to the same branch. Renovate stops rebasing a branch someone else committed to; that is fine for a pull request about to merge.
- A runtime bump an adopter must act on, or that changes what they see, adds its note in `docs/releases/unreleased/` (`docs/contributing/release-flow.md`, "The notes, and `scripts/prepare-release`"). The release's Dependencies section lists every pin by itself: no note just for a version change.
- When the fix needs a decision, or is more than the bump's own change, revert it, file an issue and hold.

Then assess the pull request again from its checks.

## 4. Prove a runtime bump

Run the proof `docs/contributing/live-proofs.md` names for what the dependency reaches: the host VM tests for host packages, a cluster on the dev platform for images, charts, Talos and Kubernetes, a throwaway project for the CLI. Comment the command and its result on the pull request.

When no machine can run it, comment why and what would, and treat it as proven by its checks alone; the ready list says so.

## 5. Merge

Only a pull request whose verdict is **merge**, once its checks pass, squash-merged with its title:

```sh
gh pr merge <n> --squash --subject "<title> (#<n>)" --body "<first lines of its description>"
```

Never merge a pull request with a failing or pending required check, or with `DO NOT MERGE`, and never merge into a `release/` branch.

When GitHub refuses a merge, record its reason as found, not a guess: `gh pr view <n> --json mergeStateStatus,mergeable,reviewDecision` and the branch's rules (`gh api repos/a-h-i/autark8s/rules/branches/main`). Mark it **wait**, with that reason, or "reason not found" and what was checked.

## 6. Hold

Label the pull request `DO NOT MERGE`, and file one issue in the problem shape `CONTRIBUTING.md` ("Issues") gives: what the upgrade breaks or needs, with upstream's notes and the repo's `file:line`; why it matters; what must keep holding; open questions. Labels: the `area/` label, `enhancement` (or `security` for a CVE), `agent/renovate`. Comment the issue's number on the pull request.

## 7. Backport

A dependency update goes to a release line only when all hold:

- **It fixes a CVE,** named in the pull request or upstream's notes (`release-flow.md`: a patch carries dependency bumps for a CVE).
- **It reaches a part the autark8s tag publishes:** the CLI, the tools, the host collection, `kubernetes/` or `tofu/modules/`. The dev platform, ADI, CI, the website and contributor tools are released from `main` or not at all: never backported.
- **The line ships the vulnerable version:** check with `git show origin/release/vX.Y:<file>` for each live line (`git branch -r --list 'origin/release/*'`).

Then add `backport/vX.Y` for each such line, before or after the merge; the backport workflow opens the pull request.

CI is never backported, GitHub Actions and the workflows' tools included, whatever CVE it fixes: none of it is in what the tag publishes. A change in `.github/workflows/` that does pass all three, such as a version pin a release build bakes into a published part, is backported by hand (`release-flow.md`, "Backporting a fix"): list it for the maintainer instead.

## 8. Log the run

Comment on the open issue `Renovate: run log` (create it, labelled `agent/renovate`, when there is none):

```text
Merged: #<n> <dep> <from> → <to>, ... | none
Ready for the maintainer: #<n> <dep>: <proof run, or why none> | none
Held: #<n> → issue #<m>, ... | none
Waiting: #<n>: <on what> | none
Backport: #<n> → backport/vX.Y, ... | by hand: #<n> | none
Skipped (DO NOT MERGE): #<n>, ... | none
```

## 9. Report

The first line says what was merged, what is ready for the maintainer and what was held. Then one line for each pull request. End with at most one question.
