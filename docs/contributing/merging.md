# Merging

Who merges a pull request, and what holds before it merges, for maintainers and agents. [changes.md](changes.md) says what one change holds.

Each rule is here with its reason, so that a case the rule did not foresee can still be judged.

## Who merges

The maintainer merges, or approves and lets an agent merge. An agent merges its own pull request without that only where something other than its own judgement holds the risk: a test suite that passes unchanged, pages no adopter reads, upstream's notes.

[AGENTS.md](../../AGENTS.md#what-agents-merge) has the table of which pull request is merged by whom. It lives there so that every agent session has it loaded.

- **Two questions decide,** and a yes to either sends the pull request to the maintainer:
  - Does anything an adopter runs or relies on behave differently afterwards?
  - Is a test or a check removed, skipped or loosened?
- **A test that is replaced is not removed** while what replaces it fails on the same breakages: three tests become one table, or a test moves to a shared helper. One that asserts less is loosened. The description names each test it replaced and what asserts the behaviour now.
- **A fix and a feature always wait,** also in a contributor's script: each changes what the code does. The table's examples are what is left: internal pages, a refactor that keeps behaviour, new or stricter tests.
- **The author's answer is not enough.** The review is asked the same question, and a reviewer who is unsure leaves the pull request for the maintainer.

## What holds before a merge

Every merge by an agent meets all of these. Only the review falls away once the maintainer has approved the pull request:

- **`gate` is green at the head it merges.** A check that passed on an earlier commit says nothing about this one. The ruleset on `main` requires it.
- **A change an agent wrote has had its review, as [`flow:review`](https://github.com/a-h-i/claude-plugins/blob/main/plugins/flow/skills/review/SKILL.md) says,** and the last round left only NOTEs. That skill holds who reviews, how a round runs, how each finding is answered and when the rounds end. Nothing here or in a board's skill says it again. An author's own review shares the author's misunderstanding.
- **No review thread is open,** and no maintainer review asks for changes. An open thread is a finding nobody has answered.
- **It carries no `DO NOT MERGE`.**
- **It is one concern,** small enough to review in a few minutes, so that it can be reverted alone.
- **It touches none of the rules or what enforces them:** `.github/`, `.agents/`, `.claude/`, `scripts/board`, `scripts/comments`, `AGENTS.md`, `CONTRIBUTING.md`, `SECURITY.md`, `docs/contributing/merging.md`, `docs/contributing/changes.md`, `docs/contributing/the-process.md`, `docs/contributing/live-proofs.md`, `mise.toml`, `tasks.toml`, the tasks and scripts CI runs its checks, scans and tests through (not the tests themselves), the hooks, and what a release signs or publishes. Nobody merges a change to their own rules, or to a check that holds them, because then nothing holds them.
  - **The exception** is a dependency bump, with the changes it needs to work, and its backport. It may change a workflow, also to resolve a conflict.

Only the first is held by GitHub. The others are held by whoever merges, and by the review, and both can miss.

## The merge

- **A pull request is squash-merged,** with its title as the commit's subject and the first lines of its description as the body. The branch's commits don't land, so the description is what `git log` keeps.

  ```sh
  gh pr merge <n> --squash --match-head-commit <sha> --subject "<title> (#<n>)" --body-file <first lines of its description>
  ```

- **`<sha>` is the commit that was reviewed, or that the verdict names.** GitHub then refuses a head that moved since, which nobody has read.
- **Auto merge does not hold to that commit.** It stays on when someone with write access, or Renovate's App, pushes to the branch, and merges what they pushed. Turn it on only for a branch nobody else pushes to, and off before pushing to it again.
- **When GitHub refuses a merge, record its reason as found,** not a guess: `gh pr view <n> --json mergeStateStatus,mergeable,reviewDecision`.

## Holding and reverting

- **`DO NOT MERGE` is the maintainer's hold.** The maintainer puts the label on a pull request they are holding, whatever its checks and reviews say, and removes it. No check enforces it, so nobody turns on auto-merge for a pull request that carries it.
- **Unfinished work is a draft,** never a `DO NOT MERGE` of your own. The label then always means a decision is waiting on the maintainer.
- **The Renovate round holds a bump with the label,** together with the issue that says why. Only the maintainer removes it.
- **A merge that turns out wrong is reverted first and discussed after.** `main` is what everyone builds on, and a revert costs less than every change made on top of a fault.
