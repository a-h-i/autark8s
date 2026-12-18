---
name: code-board
description: Use when asked to run the code board, review autark8s's recently merged code for quality, or find and make refactors and simplifications in it. Reviews the commits merged since its last run (or a given PR, commit range or path) through named experts, opens small behaviour-preserving refactor pull requests, and files bugs and larger redesigns as issues.
---

# The code board

A board of named experts reviews autark8s's code for quality: depth of modules, names, special cases, error handling, tests, and what each area's expert would push back on. It is biased to action: small refactors that keep behaviour it makes, one concern per pull request; the rest becomes issues. The experts and their lenses are in [the roster](../../review-boards/roster.md).

## Rules

- **A refactor keeps behaviour.** Flags, messages, files written, objects applied and exit codes stay the same. A change to any of them is not a refactor: file it.
- **A bug or a security problem found is filed, never fixed here.** Labels `bug` or `security`.
- **One concern per pull request,** small enough to review in a few minutes. A redesign that needs a decision, or touches a name an adopter's files carry, is an issue.
- **Leave alone code an open pull request touches:** someone is working there.
- **Follow [AGENTS.md](../../../AGENTS.md)** (precedent first, checks, safety rules) and [the layout](../../../docs/contributing/layout.md).
- **Secrets:** never open a `*.sops.yaml` or anything under `~/.ssh/`.
- **Limits per run:** at most three pull requests and five new issues. With five open pull requests labelled `agent/code-board`, open none.

## 1. Settle the range

- **Given a PR, a commit range or a path:** review that. A path means the code under it as it is. Skip step 8.
- **Otherwise:** find the open issue labelled `agent/code-board` titled `Code board: run log`. Its last comment's `Reviewed through: <sha>` is the base; `origin/main` is the head. With no log issue, the base is the first commit on `origin/main` of the last 24 hours.

```sh
gh issue list --label agent/code-board --search '"Code board: run log" in:title' --state open --json number
git fetch origin && git log --format='%h %s' --name-only <base>..origin/main
```

Leave out commits from this board's own pull requests, and commits that only change documents. Nothing left: comment on the log (step 8) and stop.

## 2. Seat the board

Seat it from the files the range touched, as [the roster](../../review-boards/roster.md#seating-a-run) says.

## 3. See what is already open

```sh
gh pr list --state open --json number,title,files,labels
gh issue list --state open --label agent/code-board --json number,title,body
```

Note every file an open pull request touches: those are out of bounds for a fix. A finding an open issue already covers is dropped, or added as a comment there when it adds something new.

## 4. Review

Review the code the range changed, reading enough around it to judge it: its callers, its module, its tests. If you can run reviewers in parallel, give each seated expert their own; otherwise review as each in turn. Each expert stays inside their lens.

Each finding has:

```text
<Expert> · <file:line> · <simplify | rename | deepen | special-case | error | test | bug | security>
What the code does, and what is wrong with it.
What it costs: a reader, a future change, an adopter, or an operator at 3am.
Fix: the change, or "issue" when it changes behaviour or needs a decision.
```

## 5. Synthesize

Act as the orchestrator, not another reviewer:

- Merge duplicates, keeping each expert who raised it.
- Where experts conflict (Ousterhout and Martin on function size, Torvalds and anyone on a special case), keep both views and pick one, saying why.
- Drop what is taste alone with no cost.
- Rank by cost; group findings that make one coherent change.
- Split into **refactor now** (keeps behaviour, small, outside open pull requests) and **issue**.

## 6. Refactor, one pull request per concern

For each, in rank order, up to the limit:

```sh
git worktree add .claude/worktrees/code-board-<slug> -b code-board/<slug> origin/main
```

- Make the change, then run the tests and checks that cover it: `go test ./...` in the changed Go module, `bats tests/scripts/<file>.bats` for a script, `autark8s-check --root . --checks scripts/check.d --only <name>` for the platform's files. A test that fails stops this pull request: revert it and file the finding instead.
- Push one branch at a time: the pre-push hook runs every check, one hook at a time on a machine.
- Commit and title as `refactor(<scope>): <what is simpler now>`, per [CONTRIBUTING.md](../../../CONTRIBUTING.md#commits-and-pull-requests). The description's first lines:
  - What changed and why, without changing behaviour.
  - `Adopter impact: none.` and what stays the same.
  - `Proven live: no. Only the tests and checks ran.`
  - `Follows up #<n>` for the pull requests whose code it changes.
- Below them: `## The board` (the experts behind it), `## Special things to note` (what was left alone on purpose, and why), `## Change outline`, `## Checks and runs`.
- Labels `agent/code-board` and the `area/` label of the code.

## 7. File the rest as issues

One issue per problem, at most five, in the problem shape [CONTRIBUTING.md](../../../CONTRIBUTING.md#issues) gives: `What happens today` (with `file:line`), `Why it matters`, `What must keep holding`, `Open questions`. Name the expert in `Why it matters`. Labels: the `area/` label, a kind (`bug`, `enhancement` or `security`), and `agent/code-board`.

## 8. Log the run

Comment on the log issue (create it, labelled `agent/code-board`, when there is none):

```text
Reviewed through: <head sha>
Range: <base>..<head>, <n> commits
Board: <experts seated>
Pull requests: #<n>, #<n> | none
Issues: #<n>, #<n> | none
Left alone (open pull requests): <files> | none
```

## 9. Report

The first line says the state: the pull requests and issues opened, or nothing found. Then the range and who sat. End with at most one question.
