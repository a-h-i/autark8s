# A board, a scope and a run

How the boards and the Renovate round in `.agents/skills/` run. [`boards.json`](boards.json) has each one's scopes.

- **A board is a prompt:** what it looks for, through which experts, and what it may change. Its skill in `.agents/skills/` holds that and nothing about when it runs.
- **A scope is what one run reads.** The automation that starts the run names it: "run the code board on `merged`". One board has several scopes, each on its own schedule.
- **A run is one board on one scope.** It ends with the code base better or a problem raised, and a record of what it read.

Each rule is here with its reason, so that a case the rule did not foresee can still be judged.

## The scopes

| Scope    | What the run reads                                                             | Why it exists                                                       |
| -------- | ------------------------------------------------------------------------------ | ------------------------------------------------------------------- |
| `merged` | The pull requests merged into `main` that the board has not read, oldest first | To catch a fault soon after it lands, while its author remembers it |
| `rotate` | The next part of what the board covers, in turn                                | What no merge touches is otherwise never read, and never improves   |
| `open`   | The board's own open pull requests and issues                                  | Work that is opened and not closed costs the maintainer attention   |

The Renovate round has `bumps` and `lines` in place of the first two: Renovate's open pull requests, and the release branches.

`scripts/board` gives a scope its work and records the run. Its header says how to call it.

```sh
scripts/board work <board> <scope>
scripts/board record <board> <scope> --run <the run's comment> ...
```

- **Read what `work` gives, all of it, and nothing else.** What the board has not read stays queued and visible, which a run that sampled a large range could not say. Where a part is too large to read whole, the run's `Not checked` names what it did not read: the dashboard says a part was read, and only the comment can say how much.
- **The script decides what is next, not the run.** Which pull requests are unread, which part comes next and how many pull requests may still be opened must come out the same every time, and a model does not answer the same every time.
- **`may_open` is the limit on new pull requests.** At zero the run opens none: it works `open`, or files what it found.
- **Only `open` touches the board's open pull requests and issues,** so two scopes never pick one up.
  - A draft belongs to the run that opened it. `open` takes up a draft only when it has not changed for a day: its run died.
  - A pull request that conflicts is brought up to `origin/main`, with the checks that cover it run again.
- **`--seen` names the pull requests the run read.** `record` marks the ones under `skip` itself.
- **`--waiting <n>=<on what>` puts a pull request or an issue on the dashboard** until it closes, or a run gives it with nothing after the `=`. `open` leaves a waiting issue out, so the ones behind it get their turn.
- **A board's scopes are scheduled apart.** Two runs that record at the same moment can lose one record.
- **Asked by a person for one pull request, range or path,** review that as the skill says, and record nothing: no scope's place moves.

## What a run does with what it reads

The board's skill says what to look for. This holds for every board:

- **Check each finding against the code at `main`** before it is kept, and drop what is taste alone, with no cost to a reader, a later change, an adopter or an operator.
- **Fix what the skill lets the board change and it can prove.** One concern per pull request, as [`docs/contributing/changes.md`](../../docs/contributing/changes.md) says, each in a worktree of its own: `git worktree add .claude/worktrees/<board>-<slug> -b <board>/<slug> origin/main`.
- **File the rest, when it is worth someone's time,** as one issue per problem in the problem shape `CONTRIBUTING.md` ("Issues") gives, with the expert named in `Why it matters`. Labels: the `area/` label, a kind and the board's `agent/` label. A finding an open issue or pull request covers is added there as a comment, or dropped.
- **Leave alone a file an open pull request touches.**
- **A pull request the board opens has its review as `flow:review` says,** with the board as the line lead: it starts the reviewer, and a builder where it does not fix itself, as workers of its own (`groundwork:orca-workers`). The rounds need nobody's go-ahead.
- **It merges what [`AGENTS.md`](../../AGENTS.md#what-agents-merge) lets an agent merge,** as [`docs/contributing/merging.md`](../../docs/contributing/merging.md) says. Everything else waits for the maintainer and is named with `--waiting`.
- **The maintainer decides.** A board answers the maintainer's comment as `AGENTS.md` ("Arguing for the outcome") says, never resolves the maintainer's thread itself, and carries a decision out in full.
- **A board never opens a `*.sops.yaml` or anything under `~/.ssh/`,** a fixture's included. This is stricter than `AGENTS.md`, because a board runs with nobody watching.

## When to stop

Stopping one piece of work does not stop the run: leave it, say so, and go on with the next. What needs the maintainer is asked in the board's home chat, and named with `--stopped` or `--waiting`.

- **A test or a check the change broke can't be made to pass honestly,** or would have to be weakened. Revert the change and file the finding.
- **The review's rounds are not converging,** or a finding changes a decision, as `flow:review` says.
- **The work would leave what the skill covers,** or needs a decision that is the maintainer's.
- **An action can't be undone,** or could destroy data.
- **A merge turned out wrong.** Open the revert, and merge nothing else in that run.

A raised problem is a good result. A clean-looking run that hides one is the worse outcome.

## The record

Each board has one issue, its dashboard, named in `boards.json`.

- **The body is the dashboard:** what each scope last read, what is queued, what waits and on what, and what stopped. `scripts/board record` writes it, and nothing else does. Only an account that may edit the issue can change it, so nobody outside can move a board's place.
- **Each run is one comment,** in the form below, posted before `record`. Never edit an earlier one.
- **The dashboard is public.** It never holds a secret, or where a live one is.

```markdown
## <YYYY-MM-DD> · `<scope>` · <harness and model>

**Read:** <the pull requests, the part, or its open work>
**Outcome:** <one line: what is better in the code base, or nothing found>

|      | What    | State                                                      |
| ---- | ------- | ---------------------------------------------------------- |
| #<n> | <title> | merged · open · waits on <whom, for what> · filed · closed |

### Not checked

- <what the run could not check, and why>

### Hindered

- <what cost the run time, or a rule that misled it>

### Beyond the scope

- <what it noticed outside what it read>
```

- **`Not checked` is always there,** with `Nothing.` when that is so. A run with something in it is never called clean.
- **The other two sections are left out when empty.** They feed the line's Improve station (`docs/contributing/the-process.md`, "The line here"): something named twice is worth a check, a hook or a page. Improving the boards also removes.
- **The outcome is what changed, never a count.** Nothing found is a fine result, said in one line.
- **The report in the home chat is the comment's first three lines** and at most one question.
