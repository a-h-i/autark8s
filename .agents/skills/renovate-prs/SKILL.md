---
name: renovate-prs
description: Use when asked to go through, triage, fix, merge or backport autark8s's Renovate pull requests (autark8s-renovate[bot]), to bring upstream's patch releases to the release lines, or to run the dependency update round. Assesses each open Renovate pull request against upstream's notes and the repo's use of the dependency, fixes red ones on their branch, proves runtime bumps live, merges what it may, labels CVE fixes for backport to the release lines that ship them, opens a pull request into a release line for an upstream patch `main` cannot give it, and files breaking upgrades as issues.
---

# Renovate pull requests

Renovate (`autark8s-renovate[bot]`) opens one pull request per dependency update. This round takes each to a decision: merged, ready for the maintainer, or held with an issue that says why. Renovate runs on `main` only, so the round then looks at each release line for the patches upstream has published for what that line ships.

A run is this round on one scope, as [`.agents/review-boards/scopes.md`](../../review-boards/scopes.md) says. Read that page first: it holds how a run gets its work, its few limits and how it is recorded.

| Scope   | `scripts/board work renovate <scope>` gives                                                       | The run does                   |
| ------- | ------------------------------------------------------------------------------------------------- | ------------------------------ |
| `bumps` | Renovate's open pull requests, without the held ones; those that wait for someone under `waiting` | steps 1 to 7                   |
| `lines` | The release branches                                                                              | step 1's dashboard, and step 8 |
| `open`  | The round's own open pull requests and issues, and what waits                                     | what closes each               |

## Rules

- **`DO NOT MERGE` is the maintainer's hold.** Skip a pull request that carries it: don't assess, fix or comment. Add it yourself only with the issue that explains it, and only the maintainer removes one you didn't add.
- **What you may merge** (step 5 says how):
  - **A CI-only bump,** once its checks pass: GitHub Actions, the tools in `mise.toml` that only CI and contributors use, test images, scanners. It may change `.github/` or `mise.toml`.
  - **Adopter facing dependencies** `cli/internal/project/starter/mise/autark8s.toml` and other pins in kubernetes may be merged as long as they are not breaking.
  - **Never an update with breaking changes.** Fix what you can on its pull request, and leave the merge to the maintainer.
- **A runtime bump** changes what an adopter runs: an image, a chart, a Talos or Kubernetes version, a Flux or Cilium release, a module provider, a host package or a CLI dependency in a published part (`docs/contributing/release-flow.md`, "What a release publishes").
- **A fix on Renovate's branch** stays the bump's own: a changed call, a regenerated or vendored file, a fixture or a test that pinned the old version. Anything larger is an issue, and the pull request is held.
- **The newest release line takes no backport while its patches are fast-forwards of `main`** (`docs/contributing/release-flow.md`, "A patch by fast-forward"): no `backport/vX.Y` label, and no pull request into its branch. Either one stops the fast-forward, and the line gets the update from `main` anyway. Steps 7 and 8 leave it out until its patches are cherry-picks.
- **The Dependency Dashboard, a-h-i/autark8s#3, is the round's to manage.** It may tick any box there, the "all at once" ones included. The checkboxes on the pull requests themselves do nothing.
- **Follow `AGENTS.md`** (checks, safety rules), `docs/contributing/live-proofs.md` and `docs/contributing/release-flow.md` ("Release branches").

## 1. List the pull requests, and read the dashboard

```sh
scripts/board work renovate bumps
scripts/comments <n>
gh pr view <n> --json statusCheckRollup
```

One with a `since` is what an earlier run left to this one, and `on` says for what. `waiting` gives the ones that wait for someone, and for what: check first whether they acted.

The dashboard holds the updates that have no pull request, so read it too, and decide on each by your own judgement:

- **Pending Approval:** why `renovate.json` holds it (the rule's `description`), whether that reason still applies, what upstream fixed, and whether this run can finish it.
- **Rate-Limited:** open what this run can finish.
- **Pending Status Checks:** mostly the `minimumReleaseAge` wait, which guards against a compromised release. Leave it, unless it is a security fix. An update that young is listed here even when `renovate.json` also gates it.

A security fix goes first, and a `dependencyDashboardApproval` gate on it does not stop the run: open it and work on it. The dashboard does not say which these are: read upstream's notes and advisories for every version since the pin.

Tick no more than `may_open` allows. A tick only opens a pull request: what may merge does not change. To tick a box, by the comment in its line (`approve-branch=<branch>`, `unlimit-branch=<branch>`, `unpend-branch=<branch>`, `rebase-branch=<branch>`):

```sh
box='approve-branch=<branch>'
scripts/comments 3 | jq -er .body > /tmp/dashboard.md &&
  sed -i "s|- \[ \] \(<!-- $box -->\)|- [x] \1|" /tmp/dashboard.md &&
  grep -qF -- "- [x] <!-- $box -->" /tmp/dashboard.md &&
  gh issue edit 3 --body-file /tmp/dashboard.md
```

The tick starts the `renovate` workflow (`.github/workflows/renovate.yaml`). Wait for it, and take the new pull requests through steps 2 to 7.

## 2. Assess each

1. **What changes:** the dependency, from and to, and the kind: digest, patch, minor or major.
2. **Where the repo uses it:** search for the name and the old version. Sort it as CI-only or runtime, and name the published parts it reaches, if any.
3. **What upstream says:** read the release notes and list what they break, as [One change](../../../docs/contributing/changes.md#one-change) says of a version bump. Note migrations and CVEs fixed too.
4. **The checks:** green, red or pending. For red, first compare the branch's base with `origin/main`, then read the failing job's log:
   - **A merge since the base touches the same files or the failing job,** or **the log shows a cause the bump did not make:** rebase it with its `rebase-branch` box (step 1), and mark the pull request **wait**.
   - **It fails again on the current base:** stop the run (`--stopped` when it is recorded), and file an issue for the flaky check as step 6 says.
   - Never re-run jobs on an old base.
   - **Otherwise** the bump caused it: find the cause.

Then one verdict each, commented on the pull request with the head commit it read (`gh pr view <n> --json headRefOid`) and the versions. Comment again only when the head, the verdict or its reason changed.

| Verdict   | When                                                                                                                                                        |
| --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **merge** | checks green and no breaking changes; a runtime bump also has its proof from step 4                                                                         |
| **fix**   | checks red, or upstream needs a change the repo can make on the branch, or other places need to be updated in sync that renovate missed or split across PRs |
| **prove** | runtime, checks green, nothing breaking upstream, no proof yet: do step 4, then **merge**                                                                   |
| **hold**  | major, breaking, a migration an adopter must run, or a fix larger than the bump                                                                             |
| **wait**  | checks pending, a rebase, a proof that could not run, or another pull request must land first: say which, and record it as step 9 says                      |

**When the head is no longer the one an earlier verdict or proof names,** compare the two:

```sh
git fetch origin main <old> <new> && git range-diff --creation-factor=100 origin/main <old> <new>
```

Read what it shows, and a commit it marks `<` or `>` with `git show`. When no version, digest or checksum changed, the notes still hold, and so does a proof that passed: comment the verdict again with the new head. When one did, assess it, and prove it, from the start.

## 3. Fix

In a worktree on Renovate's branch:

- Diagnose and fix the cause.
- Commit as `fix(deps): <what the update needed>`, and push to the same branch. Renovate stops rebasing a branch someone else committed to.
- A runtime bump an adopter must act on, or that changes what they see, adds its note in `docs/releases/unreleased/` (`docs/contributing/release-flow.md`, "The notes, and `scripts/prepare-release`"). The release's Versions section already lists every version change that reaches an adopter: no note just for a version change.
- When the fix needs a decision, or is more than the bump's own change, revert it, file an issue and hold.

Then assess the pull request again from its checks. A pull request the round committed to has its review before it merges (`docs/contributing/merging.md`).

## 4. Prove a runtime bump

Run the proof `docs/contributing/live-proofs.md` names for what the dependency reaches: the host VM tests for host packages, a cluster on the dev platform for images, charts, Talos and Kubernetes, a throwaway project for the CLI. A Talos or TopoLVM bump runs `tests/e2e/run volumes`, not only `cluster`, because the `cluster` stage has no data disk. Comment the command, the commit it ran on and its result on the pull request.

When no machine can run it, comment why and what would, once per reason. Then:

- **A Kubernetes patch** (the `kubernetes` group in `renovate.json`, which skips the 3-day wait) never merges without a cluster run that passed. Mark it **wait**: the next run tries again. Only a run that fails because of the patch itself makes it a **fix** or a **hold**. One that step 8 opened into a release line gets no auto merge until then, and no `--waiting`: `open` takes it up, and each run that can't prove it tells the maintainer why in the home chat.
- **Any other bump** is treated as proven by its checks alone; the report says so.

## 5. Merge

Only a pull request whose verdict is **merge**, as `docs/contributing/merging.md` says, with the commit its verdict names as `--match-head-commit`. A pending required check is not green yet.

- **Never turn on auto merge for a branch of Renovate's.** It stays on when Renovate force-pushes, and merges versions nobody read. Wait for the checks in the run, or mark it **wait**.
- **When GitHub refuses because the head moved,** go back to step 2.

When GitHub refuses for another reason, also read the branch's rules (`gh api repos/a-h-i/autark8s/rules/branches/main`). Mark it **wait**, with that reason, or "reason not found" and what was checked.

## 6. Hold

Label the pull request `DO NOT MERGE`, and file one issue in the problem shape `CONTRIBUTING.md` ("Issues") gives: what the upgrade breaks or needs, with upstream's notes and the repo's `file:line`; why it matters; what must keep holding; open questions. Labels: the `area/` label, `enhancement` (or `security` for a CVE), `agent/renovate`. Comment the issue's number on the pull request.

## 7. Backport

A dependency update goes to a release line only when all hold:

- **It is a fix the line may carry:** security fixes and fixes for data loss for an older line within its window; for the newest line, any update that is not breaking, new features included (`SECURITY.md`, "Supported versions"; `release-flow.md`, "Release branches"). Never anything breaking.
- **It reaches a part the autark8s tag publishes,** or the CI that runs on the line: the CLI, the tools, the host collection, `kubernetes/`, `tofu/modules/`, GitHub Actions and the workflows' tools. The dev platform, ADI, the website and contributor tools are released from `main` or not at all: never backported.
- **The line ships a version from before the fix:** check with `git show origin/release/vX.Y:<file>` for each live line (`git branch -r --list 'origin/release/*'`).

Then add `backport/vX.Y` for each such line, before or after the merge; the backport workflow opens the pull request.

Make the backport by hand (`release-flow.md`, "Backporting a fix") when it changes `.github/workflows/`, because GitHub refuses the backport workflow's push, or when the cherry-pick conflicts.

## 8. Patch the release lines

Step 7 sees only the open pull requests. This step covers what a line still lacks: a bump `main` has merged, and a newer patch upstream that `main` never had, because `main` is already on a later minor or major.

For each line that still gets fixes (`SECURITY.md`, "Supported versions"), of the branches `scripts/board work renovate lines` gives, from a checkout of `origin/main`:

```sh
git worktree add ../deps-vX.Y origin/release/vX.Y
scripts/outdated --pins >/tmp/main.pins
AUTARK8S_PROJECT=../deps-vX.Y scripts/outdated --pins >/tmp/line.pins
awk -F'\t' 'NR==FNR { at[$1,$3]=at[$1,$3]" "$2; if (!seen[$1,$2]++) all[$1]=all[$1]" "$2; next }
  { main=($1,$3) in at ? at[$1,$3] : all[$1]; if (!index(main" ", " "$2" ")) print $1"\t"$2" ->"main"\t"$3 }' /tmp/main.pins /tmp/line.pins
(cd ../deps-vX.Y && scripts/outdated)
```

**What `main` has merged:** `awk` prints each pin where the line differs from `main`. Sort each by step 7's three rules. For one that passes, find `main`'s bumps with `git log --oneline -S'<version>' origin/main -- <file>`:

- One bump that cherry-picks: add `backport/vX.Y` to its merged pull request.
- Otherwise (several bumps since the line's version, a conflict, a hand backport as step 7 has it, or a version that came with a larger change): open one pull request into the line, straight to the version wanted, as below. A label with no pull request into the line is one the backport workflow failed on.

**What `main` never had:** take only the lines `scripts/outdated` gives of kind **patch**, for a pin in a part the autark8s tag publishes (step 7's second rule). It names only the newest version: where step 7 bars that one, look in upstream's releases for a patch of the line's own too. For each, read upstream's notes between the two versions, then keep it when:

- **It fixes a vulnerability,** in the newest line and an older line within its window (`SECURITY.md`, "Supported versions").
- **It fixes data loss,** in the same lines.
- **It fixes a bug or brings a feature,** in the newest line only, and is not breaking.

Leave it out when the patch brings a changed default, a migration or anything an adopter must do beyond a step in the notes: a patch release carries none of those. When upstream no longer patches the version the line ships, or it is a vulnerability fix the line cannot take that way, file an issue as step 6 says, without the label, and say which newer line carries the fix.

Drop one that an open pull request into the line already makes. Then, one pull request per dependency and line:

```sh
git -C ../deps-vX.Y switch -c fix/<dependency>-<version>-vX.Y
```

1. Change the pin, and what the bump itself needs, as step 3 says, with its note in the branch's `docs/releases/unreleased/` when an adopter must act or sees a change.
2. Run the checks that cover it, and commit as `fix(deps): update <dependency> to <version>`.
3. Push the branch: `git -C ../deps-vX.Y push -u origin fix/<dependency>-<version>-vX.Y`.
4. Open it into the line: `gh pr create --base release/vX.Y --head fix/<dependency>-<version>-vX.Y`, titled as the commit. The description's first lines say what upstream fixed, with a link to its notes or advisory, why this line needs it, and why it is not a cherry-pick from `main`. Labels: the `area/` label, `agent/renovate`, and `security` for a vulnerability.
5. Prove it as step 4 says, from this branch, and comment the command and its result on the pull request.
6. Once its review has ended (`docs/contributing/merging.md`), and a Kubernetes patch has its proof, enable auto merge to merge after CI passes. Turn it off before pushing to the branch again.

Remove the worktree once its pull requests are open.

## 9. Record the run

Comment and record as `.agents/review-boards/scopes.md` ("The record") says. The table has a row for each pull request the run decided, with its state:

- `merged`, with the dependency and its versions;
- `ready for the maintainer`, with the proof run or why there is none. Name it with `--waiting` too;
- `waits`, and on what. Name it with `--next-run '<n>=<on what, and why>'` when it is Renovate's and a later run can settle it: a proof, checks, a rebase, another pull request that lands first. Use `--waiting` for the rest and for what only a person can settle: it starts no run. A Kubernetes patch into a release line takes neither (step 4);
- `held`, with its issue;
- `backport/vX.Y`, or `backport by hand`;
- `into release/vX.Y`, for one the run opened into a line;
- `left out`, with the dependency, the line and why, and for each update left unticked under Pending Approval, why;
- `skipped`, for each one `work` lists under `held`: it carries `DO NOT MERGE`.

`--read` names the pull requests or the lines the run went through. When `record` prints that one has waited two nights or more, tell the maintainer in the home chat, with the reason.
