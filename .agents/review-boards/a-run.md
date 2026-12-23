# A board's run

What every board in `.agents/skills/` does the same way in a run, so each skill holds only what is its own: its lens, its limits and what it may change. `<board>` is the board's `agent/` label.

Each rule is here with its reason, so that a case the rule did not foresee can still be judged.

## Finish open work first

A run starts with the board's own open pull requests, before it looks for anything new. Open work costs the maintainer attention until it is closed, and a board that only opens work fills the queue.

```sh
gh pr list --label agent/<board> --state open --json number,title,mergeable,mergeStateStatus,reviewDecision,labels,files
```

- **A conflict:** bring the branch up to `origin/main`, run the checks that cover the change, push.
- **Review comments:** check each against the code before answering it, as `flow:review` says. Fix what holds, and reply on each thread with the commit and the check that passed at it. A finding that needs a decision becomes an issue.
- **Never argue a maintainer's comment away.** Fix it, or leave the thread open and say why in the run's report.
- **Merge** what the board may, as `docs/contributing/merging.md` and the board's own skill say.

## Settle the range

- **Given a pull request, a commit range or a path:** review that, and log nothing. A path means what is under it, as it is.
- **Otherwise:** the base is `Reviewed through: <sha>` in the last comment of the board's run log (`run-log.md`), and the head is `origin/main`. With no log, the base is the first commit on `origin/main` inside the window the board's skill gives.

```sh
gh issue list --label agent/<board> --search '"<Board>: run log" in:title' --state open --json number
git fetch origin && git log --format='%h %s' --name-only <base>..origin/main
```

- **Leave out commits from the board's own pull requests.** A board that reviews its own work finds what it already believes.
- **The last log comment's `Carried over:` findings join this run's,** and the ones that still hold are taken first.

## See what is already open

```sh
gh pr list --state open --json number,title,files,labels
gh issue list --state open --label agent/<board> --json number,title,body
```

- **A file an open pull request touches is out of bounds for a change** (`docs/contributing/changes.md`).
- **A finding an open issue or pull request already covers is dropped,** or added there as a comment when it adds something new. A second issue for one problem splits its discussion.

## Seat the board and review

Seat the board from the files the range touched, as `roster.md` ("Seating a run") says. Each expert stays inside their lens, and a finding stands on its own: a `file:line`, what is wrong, and what it costs.

## Synthesize

Act as the orchestrator, not another reviewer:

- **Merge duplicates,** keeping each expert who raised it.
- **Where experts conflict, keep both views and pick one,** saying why. The maintainer can then overturn the choice without redoing the review.
- **Check each finding against the code at the head.** One that does not hold is dropped.
- **Drop what is taste alone,** with no cost to a reader, a later change, an adopter or an operator.
- **Rank by cost, and split into fix now and issue.** Fix now is what the board's skill lets it change and can prove. Everything else is an issue.

## Stay inside the limits

Each skill gives its limits per run: pull requests, new issues, and how many open pull requests stop it opening more. They are sized to what the maintainer can review.

- **A finding past the limit is not dropped.** It goes in the run log's `Carried over:` line.

## File the rest as issues

One issue per problem, up to the limit, in the problem shape `CONTRIBUTING.md` ("Issues") gives: `What happens today`, with `file:line`, `Why it matters`, `What must keep holding`, `Open questions`.

- **Name the expert in `Why it matters`.**
- **Labels:** the `area/` label, a kind (`bug`, `enhancement` or `security`), and `agent/<board>`.

## Log and report

- **Log the run** as one comment on the board's run log, in the form `run-log.md` gives.
- **The report's first line says the state:** what merged, the pull requests and issues opened, or nothing found. Then the range and who sat. It ends with at most one question.
- **A run with something in `Not checked:` is never called clean.**
