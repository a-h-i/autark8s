# A board's run

What every board in `.agents/skills/` does the same way in a run, so each skill holds only what is its own: its lens, its limits and what it may change. `<board>` is the board's `agent/` label.

Each rule is here with its reason, so that a case the rule did not foresee can still be judged.

**Secrets:** a board never opens a `*.sops.yaml` or anything under `~/.ssh/`, a fixture's included. This is stricter than `AGENTS.md`, because a board runs with nobody watching.

## Finish open work first

A run starts with the board's own open pull requests, before it looks for anything new. Open work costs the maintainer attention until it is closed, and a board that only opens work fills the queue.

```sh
gh pr list --label agent/<board> --state open --json number,title,mergeable,mergeStateStatus,reviewDecision,labels,files
```

- **A conflict:** bring the branch up to `origin/main`, run the checks that cover the change, push.
- **Review goes as `flow:review` says,** for the board's own pull requests and for every comment on them. A board runs as an Orca automation: a bot with a home chat, and a worker that leads its own run: it is the line lead, and it starts the reviewer, and a builder where it does not fix itself, as workers of its own (`groundwork:orca-workers`). The rounds go on until one leaves only NOTEs, with nobody's go-ahead between them.
- **What `flow:review` sends to the human goes to the maintainer in the board's home chat:** a finding that changes a decision, and rounds that are not converging. Say there what is asked and which sign was seen, name it in the log's `Stopped:` line, and go on with the next pull request. That one waits for the answer.
- **The maintainer decides.** Where the board still disagrees with a maintainer's comment, it says so on the thread, with the evidence and what would change its mind, and leaves the thread open. It never resolves a maintainer's thread on its own say-so. Once the maintainer has decided, the board carries it out in full and does not reopen it.
- **Merge** what the board may, as `docs/contributing/merging.md` and the board's own skill say.

## Settle the range

- **Given a pull request, a commit range or a path:** review that. Its skill says whether such a run is logged. A path means what is under it, as it is.
- **Otherwise:** the base is `Reviewed through: <sha>` in the last comment of the board's run log (`run-log.md`). With no log, it is the first commit on `origin/main` of the last 24 hours.
- **Freeze the head:** fetch, then take the commit `origin/main` names now as the head for the whole run. What merges during the run is the next run's, so two runs never review one commit twice or skip one.
- **Check the base is an ancestor of the head.** When it is not, use the 24-hour base and say so in the log's `Not checked:` line.

```sh
gh issue list --label agent/<board> --search '"<Board>: run log" in:title' --state open --json number
git fetch origin && head=$(git rev-parse origin/main)
git merge-base --is-ancestor <base> "$head"
git log --format='%h %s' --name-only <base>.."$head"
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

## When to stop

An agent judges poorly when to stop, so the conditions are written down. Where a board's skill gives its own condition, the skill's wins. Stopping one pull request does not stop the run: leave it, say so in the log's `Stopped:` line, and go on with the next.

- **A test or a check the change broke can't be made to pass honestly.** Revert the change and file the finding.
- **The review's rounds are not converging,** or a finding changes a decision, as `flow:review` says. Leave the pull request for the maintainer.
- **The work would leave what the skill covers,** or needs a decision that is the maintainer's.
- **An action can't be undone,** or could destroy data. Never take it on the board's own judgement.
- **A check or a test would have to be weakened to pass.** That is a finding, not a fix.
- **A merge turned out wrong.** Open the revert, and merge nothing else in that run.

A raised problem is a good result. A clean-looking run that hides one is the worse outcome.

## File the rest as issues

One issue per problem, up to the limit, in the problem shape `CONTRIBUTING.md` ("Issues") gives: `What happens today`, with `file:line`, `Why it matters`, `What must keep holding`, `Open questions`.

- **Name the expert in `Why it matters`.**
- **Labels:** the `area/` label, a kind (`bug`, `enhancement` or `security`), and `agent/<board>`.

## Log and report

- **Log the run** as one comment on the board's run log, in the form `run-log.md` gives.
- **The report's first line says the state:** what merged, the pull requests and issues opened, or nothing found. Then the range and who sat. It ends with at most one question.
- **A run with something in `Not checked:` is never called clean.**
- **A rule that misled the run,** or a step that no longer earns its place, goes in the log's `Hindered:` line: improving the boards also removes.
