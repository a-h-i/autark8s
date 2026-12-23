---
name: code-board
description: Use when asked to run the code board, review autark8s's recently merged code for quality, or find and make refactors and simplifications in it. Reviews the commits merged since its last run (or a given PR, commit range or path) through named experts, opens small refactor pull requests and bug and security fixes, each in its own pull request, sweeps one test suite a run for missing tests and for its design, and files larger redesigns and unproven bugs as issues.
---

# The code board

A board of named experts reviews autark8s's code for quality: depth of modules, names, special cases, error handling, tests, and what each area's expert would push back on. It is biased to action: it makes small refactors that keep behaviour and fixes the bugs and security problems it can prove, one concern per pull request; the rest becomes issues. Each run it also sweeps one test suite, so the tests stay easy to change and cover the paths that matter. The experts and their lenses are in the roster (`.agents/review-boards/roster.md`).

## Rules

- **A refactor keeps behaviour.** Flags, messages, files written, objects applied and exit codes stay the same. A change to any of them is a fix or an issue, never part of a refactor.
- **A bug or security fix is its own pull request,** never mixed with a refactor. It needs the root cause, cited by `file:line`, and a test that fails before the fix and passes after. Without both, file it. Labels `bug` or `security`.
- **One concern per pull request,** small enough to review in a few minutes. A redesign that needs a decision, or touches a name an adopter's files carry, is an issue.
- **What you may merge:** your own refactor, and your own pull request that only changes tests, as step 0 says, within `AGENTS.md` ("What agents merge"). A fix, a change that removes or loosens a test, and anything that changes behaviour, waits for the maintainer.
- **Leave alone code an open pull request touches:** someone is working there.
- **Follow `AGENTS.md`** (precedent first, checks, safety rules) and the layout (`docs/contributing/layout.md`).
- **Secrets:** never open a `*.sops.yaml` or anything under `~/.ssh/`.
- **Limits per run:** at most fifteen pull requests and fifteen new issues. With twenty-five open pull requests labelled `agent/code-board`, open none. Findings past the limit are not dropped: list them in the run log's `Carried over:` line, and the next run takes the ones that still hold first.

## 0. Finish open work first

Every run starts with this board's open pull requests:

```sh
gh pr list --label agent/code-board --state open --json number,title,mergeable,mergeStateStatus,reviewDecision,labels,files
```

- **A conflict:** rebase the branch on `origin/main`, run the checks, push.
- **Review comments:** check each against the code before answering it, as `flow:review` says. Fix what holds, reply on each thread with the commit and the check that passed, and file an issue for a finding that needs a decision. Never argue a maintainer's comment away.
- **Merge** a refactor, or a pull request that only changes tests, when all hold:
  - a refactor keeps behaviour, by the first rule above, and every test that covered the code before still runs and passes unchanged. A refactor that had to change a test's expectation is not one: leave it for the maintainer;
  - a pull request that only changes tests removes, skips and loosens none: every case that ran before still runs, under its name or the new one the description gives, and nothing a test failed on before passes it now. Its description gives the proof:
    - for each new or stricter test, how it was seen to fail: what was broken on purpose, and the line that failed;
    - for a refactor of tests, the cases before and after, and for each helper, fake or fixture it adds or changes, one breakage that a test using it was seen to fail on.

    One that removes or loosens a test waits for the maintainer, also when the test guards nothing;

  - `gate` is green at its head, and it carries no `DO NOT MERGE`;
  - no review thread is open, and no maintainer review asks for changes;
  - it touches none of the paths `AGENTS.md` ("What agents merge") keeps for the maintainer;
  - a fresh reviewer has passed it: an agent that did not write it, on another model family where one is installed, given only the diff and this skill's rules, finds no BLOCKER or SHOULD-FIX, no change in behaviour, and no test removed or loosened. It posts its review on the pull request in the finding format `groundwork:handoff` gives. When it finds something, fix it and have a fresh reviewer look again. Still a BLOCKER or SHOULD-FIX after the second round: stop, and leave that pull request for the maintainer.

  ```sh
  gh pr merge <n> --squash --subject "<title> (#<n>)" --body-file <first lines of its description>
  ```

- **A merge that turns out wrong is reverted first:** open the revert, say why in the run log's `Stopped:` line, and merge nothing else in that run.

## 1. Settle the range

- **Given a PR, a commit range or a path:** review that. A path means the code under it as it is. Skip steps 7 and 9.
- **Otherwise:** find the open issue labelled `agent/code-board` titled `Code board: run log`. Its last comment's `Reviewed through: <sha>` is the base; `origin/main` is the head. With no log issue, the base is the first commit on `origin/main` of the last 24 hours.

```sh
gh issue list --label agent/code-board --search '"Code board: run log" in:title' --state open --json number
git fetch origin && git log --format='%h %s' --name-only <base>..origin/main
```

Leave out commits from this board's own pull requests, and commits that only change documents. The last log comment's `Carried over:` findings join this run's. Nothing left: go to the sweep (step 7).

## 2. Seat the board

Seat it from the files the range touched, as the roster (`.agents/review-boards/roster.md`, "Seating a run") says.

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
Fix: the change, or "issue" when it needs a decision or the cause is not proven.
```

## 5. Synthesize

Act as the orchestrator, not another reviewer:

- Merge duplicates, keeping each expert who raised it.
- Where experts conflict (Ousterhout and Martin on function size, Torvalds and anyone on a special case), keep both views and pick one, saying why.
- Drop what is taste alone with no cost.
- Rank by cost; group findings that make one coherent change.
- Split into **fix now** (a proven bug or security problem, with a test that shows it), **refactor now** (keeps behaviour, small) and **issue**. Both kinds of change stay outside files open pull requests touch.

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
- **Read it with the code it covers,** as Kent Beck and the expert of that code's area, against the test guide (`docs/contributing/test-writing-guide.md`).
- **Add tests for critical paths no test covers:** a path an adopter's hosts, clusters, secrets or data depend on, a refusal that stops a destructive step, and an error path whose message tells the operator what to do.
  - Find them with the coverage reports where there is one: `go test -coverprofile=<file> ./...` and `go tool cover -func=<file>` in a Go module, `mise run test-python` for the Python plugins. Elsewhere, read the code beside its tests.
  - A test is added for a behaviour, never to raise the number.
  - A new test that fails on the code as it is has found a bug: it becomes a fix, by the rules above, or an issue.
- **Look for the gaps bugs have come through:**
  - a stub, fake or skip that removes the thing that breaks: one that always succeeds, or a step the test leaves out. Ask of each what the real tool does that it does not;
  - an assertion that is too weak, or that expects the faulty output: a failure asserted without its reason, an error matched by one word;
  - only the usual input and environment: no second project, second document, empty or mixed value, or other operating system;
  - a rule kept in two places with no test that compares them, such as a check and the play that reads the same file;
  - a behaviour tested on one command and not on its siblings.
- **Refactor the tests for design and re-use:**
  - one shared helper where suites repeat each other: the copy of a fixture project, the stub of a command (`gh`, `mise`, `tofu`), the set-up of a git repository or of Ansible's environment, a Go helper that writes a file or runs the CLI in process;
  - a file split by subject where it holds several, with the same count of tests after as before;
  - a name that says what the case proves.
- **Mock less.** A fake serves the code under test, never the test:
  - it stands in only for what reaches a host, a provider or the network, changes the machine, or can't give the same answer twice, such as the clock. Our own CLI, scripts, roles and modules run for real, and so does a tool we don't own that runs here offline: `mise`, `tofu validate`, `kustomize`, `sops` on a fixture's keys;
  - a test that fakes or skips such a tool gets the real one. Where that needs set-up the tests don't have, such as providers for OpenTofu, file it;
  - a fake that sits between two of our own parts is replaced by the real part. Where the code has to change for that, file it;
  - each tool has one fake, shared by every suite that needs it. It prints what the real tool prints and fails the way it fails. Before writing one, search for the one that exists, and replace the copies you find with it;
  - a fake added, or made more forgiving, so that a test passes loosens that test: stop, and leave it for the maintainer.
- **A shared helper** is a file the suites `load` in `tests/scripts/`, or a `<package>test` package beside the Go code it serves, as `cli/internal/tool/tooltest` is. A file a test task reads is named in that task's `sources`.
- **A change to the code under test is not a refactor of tests:** a seam that lets tests run in parallel, or pass the environment in, is an issue.
- **Open the pull requests** as step 6 says, one concern each, titled `test(<scope>): ...`, with the proof step 0 asks for. They count towards the run's limit.

## 8. File the rest as issues

One issue per problem, up to the limit, in the problem shape `CONTRIBUTING.md` ("Issues") gives: `What happens today` (with `file:line`), `Why it matters`, `What must keep holding`, `Open questions`. Name the expert in `Why it matters`. Labels: the `area/` label, a kind (`bug`, `enhancement` or `security`), and `agent/code-board`.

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

The first line says the state: the pull requests and issues opened, or nothing found. Then the range and who sat. End with at most one question.
