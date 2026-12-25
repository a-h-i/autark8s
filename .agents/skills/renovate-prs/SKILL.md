---
name: renovate-prs
description: Use when asked to go through, triage, fix, merge or backport autark8s's Renovate pull requests (autark8s-renovate[bot]), to bring upstream's patch releases to the release lines, or to run the dependency update round. Assesses each open Renovate pull request against upstream's notes and the repo's use of the dependency, fixes red ones on their branch, proves runtime bumps live, merges what it may, labels CVE fixes for backport to the release lines that ship them, opens a pull request into a release line for an upstream patch `main` cannot give it, and files breaking upgrades as issues.
---

# Renovate pull requests

Renovate (`autark8s-renovate[bot]`) opens one pull request per dependency update. This round takes each to a decision: merged, ready for the maintainer, or held with an issue that says why. Renovate runs on `main` only, so the round then looks at each release line for the patches upstream has published for what that line ships.

A run is this round on one scope, as [`.agents/review-boards/scopes.md`](../../review-boards/scopes.md) says. Read that page first: it holds how a run gets its work, its few limits and how it is recorded.

| Scope   | `scripts/board work renovate <scope>` gives                                           | The run does     |
| ------- | ------------------------------------------------------------------------------------- | ---------------- |
| `bumps` | Renovate's open pull requests, without the held ones; those that wait under `waiting` | steps 1 to 7     |
| `lines` | The release branches                                                                  | step 8           |
| `open`  | The round's own open pull requests and issues, and what waits                         | what closes each |

## Rules

- **`DO NOT MERGE` is the maintainer's hold.** Skip a pull request that carries it: don't assess, fix or comment. Add it yourself only with the issue that explains it, and only the maintainer removes one you didn't add.
- **What you may merge** (step 5 says how):
  - **A CI-only bump,** once its checks pass: GitHub Actions, the tools in `mise.toml` that only CI and contributors use, test images, scanners. It may change `.github/` or `mise.toml`.
  - **Adopter facing dependencies** `cli/internal/project/starter/mise/autark8s.toml` and other pins in kubernetes may be merged as long as they are not breaking.
  - **No breaking changes** These are left for the maintainer to review after you fix any issues with the PR
- **A runtime bump** changes what an adopter runs: an image, a chart, a Talos or Kubernetes version, a Flux or Cilium release, a module provider, a host package or a CLI dependency in a published part (`docs/contributing/release-flow.md`, "What a release publishes").
- **A fix on Renovate's branch** stays the bump's own: a changed call, a regenerated or vendored file, a fixture or a test that pinned the old version. Anything larger is an issue, and the pull request is held.
- **Backporting** You can use the backport/vX.X labels to backport security fixes and fixes for data loss to older releases. The newest release line gets other updates as well, non-breaking features included. How long releases are supported is in `SECURITY.md`. You may also create your own backport branches if the backport has conflicts that require solving, and change workflows in one.
- **Renovate Actions** You may edit GH issue #3 to trigger renovate actions, the checkboxes on the PRs themselves do nothing.
- **Follow `AGENTS.md`** (checks, safety rules), `docs/contributing/live-proofs.md` and `docs/contributing/release-flow.md` ("Release branches").

## 1. List the open pull requests

```sh
scripts/board work renovate bumps
gh pr view <n> --json body,statusCheckRollup
```

`waiting` gives the ones the last runs left waiting, and on what. Check that first: a rebase may have finished, or the maintainer may have acted.

## 2. Assess each

1. **What changes:** the dependency, from and to, and the kind: digest, patch, minor or major.
2. **Where the repo uses it:** search for the name and the old version. Sort it as CI-only or runtime, and name the published parts it reaches, if any.
3. **What upstream says:** read the release notes and list what they break, as [One change](../../../docs/contributing/changes.md#one-change) says of a version bump. Note migrations and CVEs fixed too.
4. **The checks:** green, red or pending. For red, first compare the branch's base with `origin/main`, then read the failing job's log:
   - **A merge since the base touches the same files or the failing job,** or **the log shows a cause the bump did not make:** rebase it through the Dependency Dashboard issue, a-h-i/autark8s#3. Tick the `<!-- rebase-branch=<headRefName> -->` checkbox under "Open" in the issue's body, and mark the pull request **wait** until the next round. Ticking starts the `renovate` workflow (`.github/workflows/renovate.yaml`)
   - **It fails again on the current base:** stop the run (`--stopped` when it is recorded), and file an issue for the flaky check as step 6 says.
   - Never re-run jobs on an old base.
   - **Otherwise** the bump caused it: find the cause.

   ```sh
   gh issue view 3 --json body -q .body > /tmp/dashboard.md
   sed -i 's|- \[ \] \(<!-- rebase-branch=<headRefName> -->\)|- [x] \1|' /tmp/dashboard.md
   gh issue edit 3 --body-file /tmp/dashboard.md
   ```

Then one verdict each:

| Verdict   | When                                                                                                                                                        |
| --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **merge** | checks green and no breaking changes; a runtime bump also has its proof from step 4                                                                         |
| **fix**   | checks red, or upstream needs a change the repo can make on the branch, or other places need to be updated in sync that renovate missed or split across PRs |
| **prove** | runtime, checks green, nothing breaking upstream, no proof yet: do step 4, then **merge**                                                                   |
| **hold**  | major, breaking, a migration an adopter must run, or a fix larger than the bump                                                                             |
| **wait**  | checks pending, or another pull request must land first: say which                                                                                          |

## 3. Fix

In a worktree on Renovate's branch:

- Diagnose and fix the cause.
- Commit as `fix(deps): <what the update needed>`, and push to the same branch. Renovate stops rebasing a branch someone else committed to.
- A runtime bump an adopter must act on, or that changes what they see, adds its note in `docs/releases/unreleased/` (`docs/contributing/release-flow.md`, "The notes, and `scripts/prepare-release`"). The release's Dependencies section lists every pin by itself: no note just for a version change.
- When the fix needs a decision, or is more than the bump's own change, revert it, file an issue and hold.

Then assess the pull request again from its checks. A pull request the round committed to has its review before it merges (`docs/contributing/merging.md`).

## 4. Prove a runtime bump

Run the proof `docs/contributing/live-proofs.md` names for what the dependency reaches: the host VM tests for host packages, a cluster on the dev platform for images, charts, Talos and Kubernetes, a throwaway project for the CLI. A Talos or TopoLVM bump runs `tests/e2e/run volumes`, not only `cluster`, because the `cluster` stage has no data disk. Comment the command and its result on the pull request.

When no machine can run it, comment why and what would, and treat it as proven by its checks alone; the report says so.

## 5. Merge

Only a pull request whose verdict is **merge**, as `docs/contributing/merging.md` says. A pending required check counts as a failing one.

When GitHub refuses a merge, also read the branch's rules (`gh api repos/a-h-i/autark8s/rules/branches/main`). Mark it **wait**, with that reason, or "reason not found" and what was checked.

## 6. Hold

Label the pull request `DO NOT MERGE`, and file one issue in the problem shape `CONTRIBUTING.md` ("Issues") gives: what the upgrade breaks or needs, with upstream's notes and the repo's `file:line`; why it matters; what must keep holding; open questions. Labels: the `area/` label, `enhancement` (or `security` for a CVE), `agent/renovate`. Comment the issue's number on the pull request.

## 7. Backport

The newest line needs no backport while its patches are released from `main` (`release-flow.md`, "A patch by fast-forward"): its label would stop that. Skip it here and in step 8.

A dependency update goes to a release line only when all hold:

- **It is a fix the line may carry:** security fixes and fixes for data loss for an older line within its window; for the newest line, any update that is not breaking, new features included (`SECURITY.md`, "Supported versions"; `release-flow.md`, "Release branches"). Never anything breaking.
- **It reaches a part the autark8s tag publishes,** or the CI that runs on the line: the CLI, the tools, the host collection, `kubernetes/`, `tofu/modules/`, GitHub Actions and the workflows' tools. The dev platform, ADI, the website and contributor tools are released from `main` or not at all: never backported.
- **The line ships a version from before the fix:** check with `git show origin/release/vX.Y:<file>` for each live line (`git branch -r --list 'origin/release/*'`).

Then add `backport/vX.Y` for each such line, before or after the merge; the backport workflow opens the pull request.

A backport that changes `.github/workflows/` is made by hand, because GitHub refuses the backport workflow's push (`release-flow.md`, "Backporting a fix").
If the backport would require conflict resolution make the backport branch yourself.

## 8. Patch the release lines

Step 7 covers a fix `main` carries as the same bump. This step covers the rest: a line whose dependency has a newer patch upstream that `main` never had, because `main` is already on a later minor or major of it, or its bump does not cherry-pick.

For each line that still gets fixes (`SECURITY.md`, "Supported versions"), of the branches `scripts/board work renovate lines` gives:

```sh
git worktree add .claude/worktrees/deps-vX.Y origin/release/vX.Y
(cd .claude/worktrees/deps-vX.Y && scripts/outdated)
```

Take only the lines of kind **patch**, for a pin in a part the autark8s tag publishes (step 7's second rule). For each, read upstream's notes between the two versions, then keep it when:

- **It fixes a vulnerability,** in the newest line and an older line within its window (`SECURITY.md`, "Supported versions").
- **It fixes data loss,** in the same lines.
- **It fixes a bug or brings a feature,** in the newest line only, and is not breaking.

Leave it out when the patch brings a changed default, a migration or anything an adopter must do beyond a step in the notes: a patch release carries none of those. When upstream no longer patches the version the line ships, or it is a vulnerability fix the line cannot take that way, file an issue as step 6 says, without the label, and say which newer line carries the fix.

Drop one that an open pull request into the line already makes, and one step 7 has labelled. Then, one pull request per dependency and line:

```sh
git -C .claude/worktrees/deps-vX.Y switch -c fix/<dependency>-<version>-vX.Y
```

1. Change the pin, and what the bump itself needs, as step 3 says, with its note in the branch's `docs/releases/unreleased/` when an adopter must act or sees a change.
2. Run the checks that cover it, and commit as `fix(deps): update <dependency> to <version>`.
3. Push the branch: `git -C .claude/worktrees/deps-vX.Y push -u origin fix/<dependency>-<version>-vX.Y`.
4. Open it into the line: `gh pr create --base release/vX.Y --head fix/<dependency>-<version>-vX.Y`, titled as the commit. The description's first lines say what upstream fixed, with a link to its notes or advisory, why this line needs it, and why it is not a cherry-pick from `main`. Labels: the `area/` label, `agent/renovate`, and `security` for a vulnerability.
5. Prove it as step 4 says, from this branch, and comment the command and its result on the pull request.
6. Once its review has ended (`docs/contributing/merging.md`), enable auto merge to merge after CI passes. Turn it off before pushing to the branch again.

Remove the worktree once its pull requests are open.

## 9. Record the run

Comment and record as `.agents/review-boards/scopes.md` ("The record") says. The table has a row for each pull request the run decided, with its state:

- `merged`, with the dependency and its versions;
- `ready for the maintainer`, with the proof run or why there is none. Name it with `--waiting` too;
- `held`, with its issue;
- `backport/vX.Y`, or `backport by hand`;
- `into release/vX.Y`, for one the run opened into a line;
- `left out`, with the dependency, the line and why;
- `skipped`, for each one `work` lists under `held`: it carries `DO NOT MERGE`.

`--read` names the pull requests or the lines the run went through.
