# The boards' run log

Every board and round in `.agents/skills/` logs each run the same way, so the next run, another agent and the maintainer can read any of them.

- **One open issue per board,** titled `<Board>: run log` and labelled with the board's `agent/` label. Create it when there is none.
- **One comment per run,** in the form below. Never edit an earlier comment.
- **The next run starts from the last comment:** `Reviewed through:` is its base, and it takes `Waiting:` and `Carried over:` first.
- **The log is public.** It never holds a secret, or any detail of a vulnerability that is not fixed.

```text
Run: <YYYY-MM-DD> · <board> · <harness and model>
Reviewed through: <head sha>
Range: <base>..<head>, <n> commits | <the path, pull request or sweep given>
Board: <experts seated> | none
<the board's own lines, as its skill gives them>
Waiting: #<n>: <on what>, ... | none
Carried over: <expert · file:line · kind · one line>, ... | none
Stopped: <what stopped the run, and what it needs> | no
Not checked: <what the run could not check, and why> | none
Seen beyond the brief: <what it noticed outside its range, one line each> | none
Hindered: <what cost the run time: a flaky check, a missing page, a tool> | none
```

- **`Stopped`** is the cord: a run that hits its limit, a check it cannot pass honestly, or a finding that needs the maintainer now, says so here and in its report.
- **`Seen beyond the brief`** and **`Hindered`** feed the line's Improve station (`CONTRIBUTING.md`, "The line"): something named here twice is worth a check, a hook or a page.
- A line with nothing to say keeps its `none`, so a missing line is never read as nothing found.
