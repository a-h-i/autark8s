# A board, a scope and a run

How the boards and the Renovate round in `.agents/skills/` run.

- **A board is a prompt:** what it is for, what it looks for and what it may change. Its skill holds that, and nothing about when it runs.
- **A scope is what one run reads.** The automation that starts the run names it: "run the code board on `merged`". [`boards.json`](boards.json) has each board's scopes.
- **A run is one board on one scope.** It is judged by what is better afterwards, never by what it found. Nothing found is a fine result.

| Scope    | What the run reads                                            | Why it exists                                                       |
| -------- | ------------------------------------------------------------- | ------------------------------------------------------------------- |
| `merged` | What reached `main` that the board has not read, oldest first | To catch a fault soon after it lands, while its author remembers it |
| `rotate` | The next part of what the board covers, in turn               | What no merge touches is otherwise never read, and never improves   |
| `open`   | The board's own open pull requests and issues, and what waits | Work that is opened and not closed costs the maintainer attention   |

The Renovate round has `bumps` and `lines` in place of the first two: Renovate's open pull requests, and the release branches.

## A run

```sh
scripts/board work <board> <scope>
scripts/board record <board> <scope> --run <the run's comment> ...
```

`work` gives the run what to read, and how many pull requests it may still open. `record` writes the dashboard, which in `merged` keeps the board's place on `main`: a bookmark. The script's header has each flag. What must come out the same every time is the script's, so none of it is a rule here.

What is the run's own is judgement:

- **Read what `work` gave, and say what you could not.** The dashboard will say it was read. Only the run's `Not checked` can say how much.
- **An entry of `take` with only a `commit`** reached `main` without a pull request. Read it with `git show`, and name it by that commit in `--seen`.
- **In `rotate`, the list groups the files and never decides whether they are read.** What no part has is in the last part, "everything else", and only what `leave_out` names is never read. When `rest` is more than one run can read, or `gone` is not empty, say so under `Beyond the scope`: the list needs an edit by the maintainer.
- **A Go module's `go.mod` is judged against the whole module,** also when the part holds only some of its code.
- **Check what waits.** `open`, and a scope of one author's pull requests, give every run the entries of the dashboard's Waiting table they cover, under `waiting`, with what each waits on. Check that, not the issue's activity: a blocker can move where GitHub shows nothing, such as a token's scope. Work the one whose blocker moved, and restate with `--waiting` the one whose wait has changed. A pull request of the author's that waits for what the next run can settle itself is recorded with `--next-run` instead, and is that run's work.
- **A finding is worth acting on when it costs someone:** a reader, a later change, an adopter, an operator. Name the cost. What is taste alone is dropped.
- **Change what you can prove,** one concern per pull request ([`changes.md`](../../docs/contributing/changes.md)). What you can't prove, or what needs a decision, is an issue when it is worth someone's time, and nothing when it is not.
- **A guard has a cost too.** Before asking for a check, a confirmation, a flag, a rule or a test, say what already covers the risk and what the addition costs whoever uses the thing. Where what is there covers it, there is no finding.
- **What the maintainer decided is not reopened.** A closed issue, a `design/` page or a plan's `decisions.md` may already answer the finding. Raise it again only with a fact the decision did not have.

## The limits

These few are not judgement. Each is here because a board runs with nobody watching.

- **A board merges only what [`AGENTS.md`](../../AGENTS.md#what-agents-merge) lets an agent merge,** after its review ([`merging.md`](../../docs/contributing/merging.md)). The rest waits for the maintainer, and `--waiting` puts it on the dashboard.
- **Nothing that can't be undone is done on the board's own judgement,** and no check or test is weakened to get a change through. A merge that turned out wrong is reverted first.
- **Open pull requests and issues are worked in `open` only,** and a draft is still its run's. Two scopes of one board may be running.
- **The maintainer decides.** A board argues its view as `AGENTS.md` ("Arguing for the outcome") says, and never resolves the maintainer's thread itself.

Stopping one piece of work does not stop the run. What needs the maintainer is asked in the board's home chat and named with `--waiting` or `--stopped`, and the run goes on with the next. A raised problem is a good result. A clean-looking run that hides one is the worse outcome.

## The record

Each board has one issue, its dashboard. `record` writes its body, and nothing else does. A run is one comment there, posted before `record`, and public: it never holds a secret, or where a live one is.

```markdown
## <YYYY-MM-DD> · `<scope>` · <harness and model>

**Read:** <the pull requests, the part, or its open work>
**Outcome:** <one line: what is better, or nothing found>

|      | What    | State                                                      |
| ---- | ------- | ---------------------------------------------------------- |
| #<n> | <title> | merged · open · waits on <whom, for what> · filed · closed |

### Not checked

- <what the run could not check or read, and why, or "Nothing.">

### Hindered

- <what cost the run time, or a rule that misled it. Left out when empty>

### Beyond the scope

- <what it noticed outside what it read. Left out when empty>
```

`Hindered` and `Beyond the scope` feed the line's Improve station ([the process](../../docs/contributing/the-process.md#the-line-here)): something named twice is worth a check or a cut. The report in the home chat is the comment's first three lines and at most one question.
