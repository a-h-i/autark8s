# Merging

Who merges a pull request, and what holds before it merges, for maintainers and agents. [changes.md](changes.md) says what one change holds.

Each rule is here with its reason, so that a case the rule did not foresee can still be judged.

## Who merges

The maintainer merges, or approves and lets an agent merge. An agent merges its own pull request without that only where something other than its own judgement holds the risk: a test suite that passes unchanged, pages no adopter reads, upstream's notes.

| Pull request                                                                            | Merged by                                                       |
| --------------------------------------------------------------------------------------- | --------------------------------------------------------------- |
| A dependency bump with no breaking changes                                              | the Renovate round                                              |
| Internal pages only: `docs/contributing/` and `design/`                                 | the docs board                                                  |
| A refactor that keeps behaviour, or a change to tests only that removes or loosens none | the code board                                                  |
| A minor change: nothing an adopter runs or relies on behaves differently                | the session that made it                                        |
| Any other iteration, fix or adopter page, a release, and anything not named above       | the maintainer, or an agent once the maintainer has approved it |

- **A cosmetic or verified change to an adopter page is minor too.**
- **A change to the rules, or to what enforces them, waits for the maintainer:** `.github/`, `.agents/`, `.claude/`, `AGENTS.md`, `CONTRIBUTING.md`, `SECURITY.md`, `mise.toml`, the hooks, and what a release signs or publishes. Nobody merges a change to their own rules, or to a check that holds them, because then nothing holds them.
  - **The exception** is a dependency bump, with the changes it needs to work, and its backport. It may change a workflow, also to resolve a conflict.

## What holds before a merge

Every merge without the maintainer's approval meets all of these:

- **`gate` is green at the head it merges.** A check that passed on an earlier commit says nothing about this one. The ruleset on `main` requires it.
- **A fresh reviewer has passed it:** someone who did not write it, on another model family where one is installed, found no BLOCKER or SHOULD-FIX and posted the review on the pull request. An author's own review shares the author's misunderstanding, and a review nobody can read holds nothing.
  - The reviewer gets the change and the rules it must meet, never the author's conclusion. A reviewer handed a conclusion tends to return it confirmed.
  - "Nothing found", with what was checked, is a complete review. A reviewer is never asked for a number of findings.
- **No review thread is open,** and no maintainer review asks for changes. An open thread is a finding nobody has answered.
- **It carries no `DO NOT MERGE`.**
- **It is one concern,** small enough to review in a few minutes, so that it can be reverted alone.

Only the first is held by GitHub. The others are held by whoever merges, and by the fresh reviewer, and both can miss.

## The merge

- **A pull request is squash-merged,** with its title as the commit's subject and the first lines of its description as the body. The branch's commits don't land, so the description is what `git log` keeps.

  ```sh
  gh pr merge <n> --squash --subject "<title> (#<n>)" --body-file <first lines of its description>
  ```

- **When GitHub refuses a merge, record its reason as found,** not a guess: `gh pr view <n> --json mergeStateStatus,mergeable,reviewDecision`.

## Holding and reverting

- **`DO NOT MERGE` is the maintainer's hold.** The maintainer puts the label on a pull request they are holding, whatever its checks and reviews say, and removes it. No check enforces it, so nobody turns on auto-merge for a pull request that carries it.
- **Unfinished work is a draft,** never a `DO NOT MERGE` of your own. The label then always means a decision is waiting on the maintainer.
- **The Renovate round holds a bump with the label,** together with the issue that says why. Only the maintainer removes it.
- **A merge that turns out wrong is reverted first and discussed after.** `main` is what everyone builds on, and a revert costs less than every change made on top of a fault.
