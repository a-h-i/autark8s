# Landing flows: plan

**Goal:** reposition autark8s.org around why autark8s exists ("Your servers. Your cloud. Your rules.") and show real day-2 work one flow at a time, generated from the real CLI in `autark8s`.

**Tracked by:** none yet.

**State:** `design.md` and Iteration 1 plan approved (2026-12-19). Building Iteration 1 via Orca worker. The work spans `autark8s` and `autark8s.org`; the site's pull request stays a draft until v0.2 ships. Guided `/try/` local trial is spun out as a separate follow-up plan.

## Iterations

| #   | Iteration                                                                              | Tracker | Pull request | State          |
| --- | -------------------------------------------------------------------------------------- | ------- | ------------ | -------------- |
| 1   | Sovereignty landing page and CLI-generated non-ADI flows (`autark8s` + `autark8s.org`) | —       | —            | in progress    |
| 2   | ADI DNS flow in `autark8s` (after ADI iteration 2 `#760`/`#768` merges)                | —       | —            | blocked on ADI |

## Files

| File                         | Holds                                               |
| ---------------------------- | --------------------------------------------------- |
| [outline.md](outline.md)     | What is wanted and why, as Ahmed agreed it          |
| [design.md](design.md)       | High-level plan: goals, architecture and iterations |
| [decisions.md](decisions.md) | The decisions in force                              |
| [findings.md](findings.md)   | Verified codebase facts the design rests on         |
