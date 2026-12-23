---
name: code-board
description: Use when asked to run the code board on a scope (merged, rotate or open), to review autark8s's code for quality, or to find and make refactors, fixes and better tests in it. Reads what its scope gives it through named experts, makes small refactors that keep behaviour and the fixes it can prove, each in its own pull request, works its own open pull requests and issues, and files what needs a decision.
---

# The code board

The code board is here so that autark8s's code gets easier to change and its faults get fixed. It is judged by what changed in the code base, never by what it found: a merged refactor, a fixed bug, a closed issue, a test that now tells right from wrong.

It reads through named experts, each a lens (`.agents/review-boards/roster.md`), and is biased to action: what it can prove, it changes.

A run is this board on one scope, as [`.agents/review-boards/scopes.md`](../../review-boards/scopes.md) says. Read that page first: it holds how a run gets its work, what it may merge, when it stops and how it is recorded.

```sh
scripts/board work code-board <scope>
```

## What it looks for

Seat the board from the files the run reads, as the roster ("Seating a run") says, and read enough around each change to judge it: its callers, its module, its tests. A finding names its expert and stands on its own: a `file:line`, what is wrong, and what it costs a reader, a later change, an adopter or an operator at 3am.

| Scope    | Read                                                | Look for                                                                                                                          |
| -------- | --------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `merged` | Each pull request under `take`, as merged           | What review at merge missed: a bug, a special case, a shallow module, a name that misleads, a test that would pass on broken code |
| `rotate` | The part's code together with its tests             | What makes this part slow to change, starting with the files that change most. Its tests, against the test guide                  |
| `open`   | The board's own open pull requests, then its issues | What stands between each and being closed                                                                                         |

- **In `rotate`, the tests are half the work.** Read them against [`docs/contributing/test-writing-guide.md`](../../../docs/contributing/test-writing-guide.md), sections 1 to 3: a loose assertion, only the usual case tried, a critical path no test covers, a fake of something that runs here, a helper copied between suites. The coverage reports show the paths no test runs: `go test -coverprofile=<file> ./...` in a Go module, `mise run test-python` for the Python plugins.
- **In `open`, an issue is work, not a record.** Fix the one the board can now prove, close the one that no longer holds with the evidence, and leave the one that waits on a decision, saying on it what is asked.
- **Where two experts conflict, keep both views and pick one,** saying why, so the maintainer can overturn the choice without redoing the review. Between one deep function and many small ones, prefer what leaves a reader less to hold in mind.

## What it may change

| Change                                   | When                                                                                  |
| ---------------------------------------- | ------------------------------------------------------------------------------------- |
| A refactor                               | It keeps behaviour, and every test that covered the code still passes unchanged       |
| A fix to a bug or a security problem     | Its cause is found, and a test written first was seen to fail on it                   |
| Tests: new, stricter, or better designed | None is removed, skipped or loosened without the description naming it                |
| Anything else                            | Never. It is an issue: a redesign, a bug without its cause, whatever needs a decision |

- **A refactor that had to change a test's expectation is not one.** It changed behaviour: revert it and file the finding.
- **A new test that fails on the code as it is has found a bug.** It becomes a fix or an issue.
- **Security fixes come first, then bug fixes, then refactors.**

## What it may merge

Its own refactors and its own changes to tests, where they meet [`AGENTS.md`](../../../AGENTS.md#what-agents-merge): nothing an adopter runs or relies on behaves differently. A fix always waits for the maintainer, and so does a change that removes or loosens a test, also when the test guards nothing.

The description carries the evidence its reviewer checks:

- **A refactor:** the tests that cover it, run before and after, unchanged.
- **A new or stricter test:** how it was seen to fail, with what was broken on purpose and the line that failed.
- **A refactor of tests:** the cases before and after, and for each helper, fake or fixture it adds or changes, one breakage a test using it was seen to fail on.

## A pull request of the board

- **Title:** `refactor(<scope>): <what is simpler now>`, `fix(<scope>): <what now works>` or `test(<scope>): <what the test now tells apart>`.
- **First lines:** what changed and why, then `Adopter impact:` and `Proven live:`, as `CONTRIBUTING.md` ("Commits and pull requests") says. Written in full, not on top of the template.
- **Below:** `## The board` (the experts behind it), `## Special things to note` (what was left alone on purpose), `## Checks and runs`.
- **Labels:** `agent/code-board` and the code's `area/` label, with `bug` or `security` on a fix.
- **A fix to released behaviour** adds its release note, and the `backport/vX.Y` label where [the release flow](../../../docs/contributing/release-flow.md) says it qualifies.
- **Run the tests and checks that cover the change before pushing:** `go test ./...` in the changed Go module, `mise run test <file>` for a script, `mise run check-platform -- --only <name>` for the platform's files.

At most five new issues a run. The run's comment has what else it saw.
