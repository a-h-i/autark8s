---
name: docs-board
description: Use when asked to run the docs board, review autark8s's documentation as an editorial board, check which pages in docs/, design/ or web-docs/ recent merges made wrong, missing or unclear, or sweep the docs one page at a time for bloat. Reviews the commits merged since its last run (or a given PR, commit range or path, or in a sweep the next page) through named experts, follows up its own pull requests and the open docs issues the code settles, runs the steps a runbook gives, fixes what the code backs, merges contributor and design pages once reviewed, and files the rest as issues.
---

# The docs board

A board of named experts reviews autark8s's documentation against what was merged. It asks two things, in this order:

1. **Truth:** which pages did the merged code make wrong, or leave missing?
2. **Quality:** on the pages it reads, is the writing clear, rigorous, well ordered and trustworthy?

It is biased to action: what the code backs it fixes, it finishes its own open work before starting new, and the rest becomes issues. The experts and their lenses are in the roster (`.agents/review-boards/roster.md`).

## Rules

- **Edit only documents:** `docs/`, `design/`, `web-docs/`, `README.md`, `CONTRIBUTING.md`, `AGENTS.md`. Never code, never `docs/releases/`.
- **A fix to a technical claim cites the code that backs it** (`file:line` at the reviewed head) in its commit message. No citation, no edit: file an issue.
- **Follow the repo's writing rules:** `AGENTS.md` (Writing, Code blocks), the documentation guide (`docs/contributing/documentation-guide.md`), the runbook guide (`docs/contributing/runbook-writing-guide.md`) for runbooks, procedures and troubleshooting, and the layout (`docs/contributing/layout.md`) for where a page goes.
- **A design decision is not a docs fix.** When a page and the code disagree and either could be the intent, file an issue.
- **Secrets:** never open a `*.sops.yaml` or anything under `~/.ssh/`.
- **Two kinds of page:**
  - **Internal:** `docs/contributing/`, `design/` and `CONTRIBUTING.md`, read by maintainers and agents.
  - **Adopter:** every other page, `AGENTS.md` included, since it binds every agent.
- **What you may merge:** your own pull request whose pages are all internal, as step 0 says, within `CONTRIBUTING.md` ("What agents merge"). `CONTRIBUTING.md` itself and every adopter page wait for the maintainer.
- **Limits per run:** two pull requests, one for internal pages and one for adopter pages, each with every page of its kind the run fixes; up to ten open issues fixed (step 0); at most fifteen new issues. With five open pull requests labelled `agent/docs-board`, open none. Findings past the limit are not dropped: list them in the run log's `Carried over:` line, and the next run takes the ones that still hold first.

## 0. Finish open work first

Every run, range or sweep, starts here.

**Your open pull requests** (label `agent/docs-board`):

```sh
gh pr list --label agent/docs-board --state open --json number,title,mergeable,mergeStateStatus,reviewDecision,labels,files
```

- **A conflict:** merge `origin/main` into the branch, fix the pages, run the checks, push.
- **Review comments:** triage them using `flow:review`: check each against the code before answering it. Decide within these rules: fix what the code backs, reply on each thread with the commit and the check result at that commit, and file an issue for a finding that needs a decision. Never argue a maintainer's comment away: fix it, or leave it open and say why in the run report.
- **Merge** a pull request when all hold:
  - every page it changes is internal;
  - its checks pass, and it carries no `DO NOT MERGE`;
  - no review thread is open, and no maintainer review asks for changes;
  - a fresh reviewer has passed it using `flow:review`: an agent that did not write it, on another model family where one is installed, with fresh context (without the author's work or reasoning), reading the full changed files and one hop of callers and callees, not the diff hunks alone (`flow:review` section 1), alongside the issue or range it answers and the writing rules above. It posts its review on the pull request, in the finding format `groundwork:handoff` gives. Follow `flow:review` (section 6): round 1 reviews the whole change, each later round reviews only the fixes and the code they touched, and the loop ends when a round leaves only NOTEs (no BLOCKER or SHOULD-FIX). Two rounds is normal, not a limit. After the second round, both the builder and the reviewer judge convergence using the signs in `flow:review` (section 6): continue while converging; if not, pull the cord, name the sign in the run log's `Stopped:` line, and leave that pull request for the maintainer. Either may pull the cord at any round. Once a round leaves only NOTEs, merge.

  ```sh
  gh pr merge <n> --squash --subject "<title> (#<n>)" --body-file <first lines of its description>
  ```

**Open docs issues the code settles:** `gh issue list --state open --label area/docs --json number,title,body,labels,assignees`. Take your own (`agent/docs-board`) first, then the others, up to the limit. Skip one with an assignee, an open pull request that names it, or an open question only the maintainer can answer. Fix each in this run's pull request for its kind of page, with `Closes #<n>`, citing the code as the rules say.

## 1. Settle the range

- **Asked to sweep:** follow [Sweep mode](#sweep-mode) instead of steps 1 to 4 and 8.
- **Given a PR, a commit range or a path:** review that. A path means every page under it, with no truth pass. Skip step 8.
- **Otherwise:** find the open issue labelled `agent/docs-board` titled `Docs board: run log`. Its last comment's `Reviewed through: <sha>` is the base; `origin/main` is the head. With no log issue, the base is the first commit on `origin/main` of the last 24 hours.

```sh
gh issue list --label agent/docs-board --search '"Docs board: run log" in:title' --state open --json number
git fetch origin && git log --format='%h %s' --name-only <base>..origin/main
```

Leave out commits from this board's own pull requests. The last log comment's `Carried over:` findings join this run's. Nothing left: comment on the log (step 8) and stop.

## 2. Seat the board

Seat it from the files the range touched, as the roster (`.agents/review-boards/roster.md`, "Seating a run") says. A change to code seats the experts for that code: they judge the pages that describe it.

## 3. See what is already open

```sh
gh pr list --state open --json number,title,files,labels
gh issue list --state open --label area/docs --json number,title,body
```

A finding an open issue or pull request already covers is dropped, or added as a comment there when it adds something new.

## 4. Review

Give each seated expert the range's diff and the pages in scope. If you can run reviewers in parallel, give each expert their own; otherwise review as each in turn. Each expert stays inside their lens.

- **Truth pass:** for each change, find the pages that describe what it changed. Search for the names it touched: commands, flags, settings, file paths, labels, component names, error messages. A page is in scope when it names one.
- **Feature pass:** for each `feat` commit and each breaking change, find the page an adopter would look in, as the table in `AGENTS.md` ("Where to look") says: the runbook in `docs/runbooks/`, the page in `docs/capabilities/`, or `examples/reference/`. When no page covers it, the finding is `missing`: write the section, citing the code. When where it belongs needs a decision, it is an issue.
- **Quality pass:** the pages the range changed, and the pages the truth and feature passes found.

Each finding has:

```text
<Expert> · <file:line> · <wrong | missing | unclear | weak>
What the page says, and what is true (with the code's file:line when it is a technical claim).
What it costs a reader.
Fix: the edit, or "issue" when it needs a decision.
```

## 5. Synthesize

Act as the orchestrator, not another reviewer:

- Merge duplicates, keeping each expert who raised it.
- Where experts conflict, keep both views and pick one, saying why.
- Drop what is taste alone with no cost to a reader.
- Rank by what a wrong page costs an adopter: a runbook step that fails beats a clumsy sentence.
- Split into **fix now** (backed, within the rules) and **issue**.

## 6. Fix, one pull request for each kind of page

```sh
git worktree add .claude/worktrees/docs-board-<yyyymmdd-hhmm>-<internal|adopter> -b docs-board/<yyyymmdd-hhmm>-<internal|adopter> origin/main
```

- Internal and adopter pages never share a pull request, so the internal one can merge.

- One commit per page, `docs(<scope>): <what the page now says>`, the expert and the backing `file:line` in the body.
- Run the checks that cover documents before pushing: `mise run check-platform -- --only format --only web-docs`, plus `cli-docs`, `tools-docs` or `playbook-docs` when their pages changed.
- The pull request follows `CONTRIBUTING.md` ("Commits and pull requests"):
  - Title `docs: <the main thing the pages now say>`.
  - First lines: what changed and why; `Adopter impact: none` unless a runbook's steps changed; `Proven live: no. Only the checks ran.`; `Reviewed: <base>..<head>`; `Follows up #<n>` for the pull requests whose changes the pages now describe.
  - Write the description in full, not on top of `.github/pull_request_template.md`: no placeholder line, and `Closes #<n>` only with an issue it closes.
  - `## The board`: who sat, and each fix with its expert.
  - `## Checks and runs`.
  - Labels `area/docs` and `agent/docs-board`.

## 7. File the rest as issues

One issue per problem, up to the limit, in the problem shape `CONTRIBUTING.md` ("Issues") gives: `What happens today` (with `file:line`), `Why it matters`, `What must keep holding`, `Open questions`. Name the expert in `Why it matters`. Labels: `area/docs`, a kind (`bug`, `enhancement` or `security`), and `agent/docs-board`.

## 8. Log the run

Comment on the log issue, labelled `agent/docs-board`, in the form `.agents/review-boards/run-log.md` gives. This board's own lines:

```text
Pull requests: #<n> internal (<k> pages), #<n> adopter (<k> pages) | none
Followed up: merged #<n>, triaged #<n>, rebased #<n> | none
Issues fixed: #<n>, ... | none
Issues: #<n>, #<n> | none
Dropped as already open: #<n> | none
```

## Sweep mode

A sweep reviews up to ten pages no merge touched, the ones no sweep has read for longest, in one pull request with a commit per page. It finds pages the ranges never reach.

- **Pick the pages** from `docs/`, `design/`, `web-docs/` and `README.md`. Leave out `docs/releases/`, `design/research/`, `design/plans/`, the generated pages (`docs/cli/`, `docs/reference/playbooks/`), and pages an open pull request touches. The open issue labelled `agent/docs-board` titled `Docs board: sweep log` has one `Swept: <path> at <sha>` comment per run. Take the largest pages it never names; once it names every page, the ones swept longest ago.
- **Seat** the fixed seats and every expert whose paths match the pages.
- **Run its steps,** on a runbook, a procedure, a troubleshooting page or a CLI page: build the CLI from the checkout (`cd cli && go build -o "$tmp/autark8s" ./autark8s`), make a throwaway project with `"$tmp/autark8s" init "$tmp/project"`, and run each step that acts on the project's files or on the dev platform installed from its package, in a namespace of your own that you remove after (`docs/contributing/live-proofs.md`). Never run a step that needs root, a real host or a real cluster: note it as not run. A step that fails, or gives other output than the page shows, is a finding: a `wrong` fix when the code backs the page's fix, else an issue (`bug`, with the `area/` of the code when the code is at fault).
- **Review** each page with the quality pass only, looking for bloat: text another page already holds (link to it instead), a point made twice, examples that show the same thing, background the reader doesn't need to act, the same sub-headings repeated on every entry. Keep every step, command, flag, setting, link and technical claim: cutting one is an issue, not an edit. A wrong claim found on the way follows the rules above.
- **Fix** as steps 5 to 7 say, with one `Swept: <path> at <head sha>, <lines before> to <lines after> lines` line per page in place of the `Reviewed:` line. A page already lean is a fine outcome.
- **Log** on the sweep log, in the form `.agents/review-boards/run-log.md` gives, with `Swept:` and `Ran:` in place of `Reviewed through:` and `Range:`, and these lines of its own:

```text
Swept: <path> at <head sha>, one line per page
Ran: <path>: <n> steps passed, <n> failed (<step>), <n> not run (<why>) | none
Board: <experts seated>
Pull requests: #<n> internal, #<n> adopter | none
Followed up: merged #<n>, triaged #<n>, rebased #<n> | none
Issues fixed: #<n>, ... | none
Issues: #<n>, #<n> | none
```

## 9. Report

The first line says the state: what merged, the pull requests and issues opened, the issues fixed, or nothing found. Then the range and who sat. End with at most one question.
