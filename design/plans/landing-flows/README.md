# Landing flows: plan

**Goal:** reposition autark8s.org around why autark8s exists ("Your servers. Your cloud. Your rules.") and show real day-2 work one flow at a time, generated from the real CLI in `autark8s`.

**Tracked by:** none yet.

**State:** Iteration 1 (`autark8s` generator `#803` + `autark8s.org` draft PR `#54`, held until v0.2 ships) built and reviewed. Iteration 2 (ADI DNS flow) is ready to plan and build now that `#760`/`#768` merged. Guided `/try/` local trial is spun out as a separate follow-up plan.

## Iterations

| #   | Iteration                                                                              | Tracker | Pull request                      | State                      |
| --- | -------------------------------------------------------------------------------------- | ------- | --------------------------------- | -------------------------- |
| 1   | Sovereignty landing page and CLI-generated non-ADI flows (`autark8s` + `autark8s.org`) | —       | `#803`, `autark8s.org#54` (draft) | done (`#54` held for v0.2) |
| 2   | ADI DNS flow in `autark8s` (after ADI iteration 2 `#760`/`#768` merges)                | —       | —                                 | unblocked, ready to plan   |

## Files

| File                         | Holds                                               |
| ---------------------------- | --------------------------------------------------- |
| [outline.md](outline.md)     | What is wanted and why, as Ahmed agreed it          |
| [design.md](design.md)       | High-level plan: goals, architecture and iterations |
| [decisions.md](decisions.md) | The decisions in force                              |
| [findings.md](findings.md)   | Verified codebase facts the design rests on         |
