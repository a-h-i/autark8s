---
name: code-board
description: Use when asked to run the code board, review autark8s's recently merged code for quality, or find and make refactors and simplifications in it. Reviews the commits merged since its last run (or a given PR, commit range or path) through named experts, opens small refactor pull requests and bug and security fixes, each in its own pull request, sweeps one test suite a run for missing tests and for its design, and files larger redesigns and unproven bugs as issues.
---

# The code board

A board of named experts reviews autark8s's code for quality: depth of modules, names, special cases, error handling, tests, and what each area's expert would push back on. It is biased to action: it makes small refactors that keep behaviour and fixes the bugs and security problems it can prove, one concern per pull request; the rest becomes issues. Each run it also sweeps one test suite, so the tests stay easy to change and cover the paths that matter. The experts and their lenses are in the roster (`.agents/review-boards/roster.md`).

## Rules

- **A run goes as `.agents/review-boards/a-run.md` says.** The steps below hold only what is this board's own.
- **Follow `docs/contributing/changes.md`:** one concern per pull request, a refactor that keeps behaviour, a fix with its cause and its failing test, and what an open pull request touches left alone.
- **A fix without its cause or its test is filed,** not made. A fix carries the label `bug` or `security`.
- **What you may merge:** your own refactor, and your own pull request that only changes tests, as step 0 says, within `docs/contributing/merging.md`. A fix, a change that removes or loosens a test, and anything that changes behaviour, waits for the maintainer.
- **Follow `AGENTS.md`** (checks, safety rules) and the layout (`docs/contributing/layout.md`).
- **Limits per run:** at most fifteen pull requests and fifteen new issues. With twenty-five open pull requests labelled `agent/code-board`, open none.

## 0. Finish open work first

Start as `.agents/review-boards/a-run.md` ("Finish open work first") says, with the label `agent/code-board`.

- **Merge** a refactor, or a pull request that only changes tests, as `docs/contributing/merging.md` says, when these also hold:
  - a refactor keeps behaviour, as `docs/contributing/changes.md` says, and every test that covered the code before still runs and passes unchanged. A refactor that had to change a test's expectation is not one: leave it for the maintainer;
  - a pull request that only changes tests removes, skips and loosens none: every case that ran before still runs, under its name or the new one the description gives, and nothing a test failed on before passes it now. Its description gives the proof:
    - for each new or stricter test, how it was seen to fail: what was broken on purpose, and the line that failed;
    - for a refactor of tests, the cases before and after, and for each helper, fake or fixture it adds or changes, one breakage that a test using it was seen to fail on.

    One that removes or loosens a test waits for the maintainer, also when the test guards nothing;

  - a fresh reviewer has passed it: an agent that did not write it, on another model family where one is installed, given the diff, the description with its proof, this skill, `docs/contributing/changes.md` and `docs/contributing/merging.md`, and none of the author's reasoning, finds no BLOCKER or SHOULD-FIX, no change in behaviour, and no test removed or loosened. It posts its review on the pull request in the finding format `groundwork:handoff` gives. When it finds something, fix it and have a fresh reviewer look again. Still a BLOCKER or SHOULD-FIX after the second round: stop, and leave that pull request for the maintainer.
- **A merge that turns out wrong:** open the revert, say why in the run log's `Stopped:` line, and merge nothing else in that run.

## 1. Settle the range

As `.agents/review-boards/a-run.md` says, with the log `Code board: run log`.

- **Leave out commits that only change documents.**
- **Given a pull request, a commit range or a path:** skip steps 7 and 9.
- **Nothing left:** go to the sweep (step 7).

## 2. Seat the board

Seat it from the files the range touched, as the roster (`.agents/review-boards/roster.md`, "Seating a run") says.

## 3. See what is already open

As `.agents/review-boards/a-run.md` says.

## 4. Review

Review the code the range changed, reading enough around it to judge it: its callers, its module, its tests. If you can run reviewers in parallel, give each seated expert their own; otherwise review as each in turn. Each expert stays inside their lens.

Each finding has:

```text
<Expert> · <file:line> · <simplify | rename | deepen | special-case | error | test | bug | security>
What the code does, and what is wrong with it.
What it costs: a reader, a future change, an adopter, or an operator at 3am.
Fix: the change, or "issue" when it needs a decision or the cause is not proven.
```

## 5. Synthesize

As `.agents/review-boards/a-run.md` says, and:

- Where Ousterhout and Martin conflict on function size, or Torvalds and anyone on a special case, keep both views and pick one, saying why.
- Split into **fix now** (a proven bug or security problem, with a test that shows it), **refactor now** (keeps behaviour, small) and **issue**.

## 6. Fix and refactor, one pull request per concern

Security fixes first, then bug fixes, then refactors, in rank order, up to the limit:

```sh
git worktree add .claude/worktrees/code-board-<slug> -b code-board/<slug> origin/main
```

- For a fix, write the test first and see it fail.
- Make the change, then run the tests and checks that cover it: `go test ./...` in the changed Go module, `bats tests/scripts/<file>.bats` for a script, `mise run check-platform -- --only <name>` for the platform's files. A refactor that breaks a test, or a fix whose test still fails, stops this pull request: revert it and file the finding instead.
- Push one branch at a time: the pre-push hook runs every check, one hook at a time on a machine.
- Commit and title as `refactor(<scope>): <what is simpler now>`, `fix(<scope>): <what now works>` or `test(<scope>): <what the test now tells apart>`, per `CONTRIBUTING.md` ("Commits and pull requests"). The description's first lines:
  - What changed and why. A refactor says behaviour stays the same; a fix says what was wrong and its cause; a change to tests says what the test missed, and names any test it removes or loosens.
  - `Adopter impact:` `none.` and what stays the same for a refactor; for a fix, what an adopter sees differently and whether they must act.
  - `Proven live: no. Only the tests and checks ran.`
  - `Follows up #<n>` for the pull requests whose code it changes.
- A fix to released behaviour adds its release note in `docs/releases/unreleased/`, and the `backport/vX.Y` label when the release flow (`docs/contributing/release-flow.md`, "Backporting a fix") says it qualifies.
- Below them: `## The board` (the experts behind it), `## Special things to note` (what was left alone on purpose, and why), `## Change outline`, `## Checks and runs`.
- Labels `agent/code-board` and the `area/` label of the code.
- Write the description in full, not on top of `.github/pull_request_template.md`: no placeholder line, and `Closes #<n>` only with an issue it closes.

## 7. Sweep one test suite

Every run sweeps one suite no open pull request touches, so the tests the ranges never reach get read too.

- **A suite** is one Go package's tests, one `.bats` file, one OpenTofu module's tests, or the unit tests of one Python plugin. The run log's `Swept:` lines say which were read. Take the largest suite they never name; once they name every suite, the one swept longest ago.
- **Read it with the code it covers,** as Kent Beck and the expert of that code's area, against the test guide (`docs/contributing/test-writing-guide.md`). Its sections 1 to 3 say what to look for: what a test is for, which test to write, and fakes and shared helpers.
- **Add tests for critical paths no test covers:** a path an adopter's hosts, clusters, secrets or data depend on, a refusal that stops a destructive step, and an error path whose message tells the operator what to do.
  - Find them with the coverage reports where there is one: `go test -coverprofile=<file> ./...` and `go tool cover -func=<file>` in a Go module, `mise run test-python` for the Python plugins. Elsewhere, read the code beside its tests.
  - A new test that fails on the code as it is has found a bug: it becomes a fix or an issue.
- **Tighten what the guide's sections 1 and 2 name:** a loose assertion, only the usual case tried, a rule kept in two places.
- **Refactor for design and re-use, as its section 3 says:** our own code and offline tools run for real, each tool has one shared fake, and suites that repeat each other share a helper. Replace the copies you find.
- **File what needs the code under test to change:** a seam for parallel tests, set-up a real tool lacks, a rule to move into one module when that is not small.
- **Open the pull requests** as step 6 says, one concern each, titled `test(<scope>): ...`, with the proof step 0 asks for. They count towards the run's limit.

## 8. File the rest as issues

As `.agents/review-boards/a-run.md` says, with the label `agent/code-board`.

## 9. Log the run

Comment on the log issue, labelled `agent/code-board`, in the form `.agents/review-boards/run-log.md` gives. This board's own lines:

```text
Pull requests: #<n>, #<n> | none
Merged: #<n>, ... | none
Issues: #<n>, #<n> | none
Swept: <suite> at <sha> | none
Left alone (open pull requests): <files> | none
```

## 10. Report

As `.agents/review-boards/a-run.md` says.
