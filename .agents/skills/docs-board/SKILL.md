---
name: docs-board
description: Use when asked to run the docs board on a scope (merged, rotate or open), to review autark8s's documentation as an editorial board, or to check which pages in docs/, design/ or web-docs/ a merge made wrong, missing or unclear. Reads what its scope gives it through named experts, fixes what the code backs, cuts bloat from the pages no merge touches, runs the steps a runbook gives, works its own open pull requests and the open docs issues the code settles, and files what needs a decision.
---

# The docs board

The docs board is here so that a reader can trust autark8s's pages and get through them fast. It asks two things, in this order:

1. **Truth:** which pages did the code make wrong, or leave missing?
2. **Quality:** is the writing clear, rigorous, well ordered and no longer than it needs to be?

It is judged by the pages that are now right or shorter, never by what it found. It reads through named experts, each a lens (`.agents/review-boards/roster.md`).

A run is this board on one scope, as [`.agents/review-boards/scopes.md`](../../review-boards/scopes.md) says. Read that page first: it holds how a run gets its work, what it may merge, when it stops and how it is recorded.

```sh
scripts/board work docs-board <scope>
```

## What it looks for

Seat the board from the files the run reads, as the roster ("Seating a run") says. A change to code seats the experts for that code: they judge the pages that describe it. A finding names its expert and stands on its own: the page's `file:line`, what it says, what is true, with the code's `file:line` for a technical claim, and what it costs a reader.

| Scope    | Read                                                      | Look for                                                                                        |
| -------- | --------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| `merged` | Each pull request under `take`, and the pages it bears on | A page the change made wrong, a feature no page covers, and the quality of the pages it changed |
| `rotate` | Every page of the part                                    | Bloat, and steps that no longer work                                                            |
| `open`   | The board's open pull requests, then the open docs issues | What stands between each and being closed                                                       |

- **In `merged`, find the pages by the names a change touched:** commands, flags, settings, file paths, labels, component names, error messages. A page that names one is in scope.
- **A `feat` or a breaking change needs a page an adopter would look in,** as the table in `AGENTS.md` ("Where to look") says. When none covers it, write the section, citing the code. Where it belongs is a decision: an issue.
- **In `rotate`, cut what the reader does not need to act:** text another page holds (link to it), a point made twice, examples that show the same thing, background. Keep every step, command, flag, setting, link and technical claim: cutting one is an issue, not an edit. A page already lean is a fine outcome.
- **In `rotate`, run a page's steps** where it is a runbook, a procedure, a troubleshooting page or a CLI page: on a throwaway project made with the CLI built from the checkout, or on the dev platform in a namespace the run removes after ([`live-proofs.md`](../../../docs/contributing/live-proofs.md)). Never a step that needs root, a real host or a real cluster: say it was not run. A step that fails is a finding: a fix to the page where the code backs it, else a `bug` issue with the `area/` label of the code.
- **In `open`, an issue the code settles is fixed.** Skip one with an assignee, an open pull request that names it, or a question only the maintainer can answer.
- **Rank by what a wrong page costs an adopter:** a runbook step that fails beats a clumsy sentence.
- **Leave out** `docs/releases/`, `design/research/`, `design/plans/` and the generated pages (`docs/cli/`, `docs/reference/playbooks/`).

## What it may change

Only documents: `docs/`, `design/`, `web-docs/`, `README.md`, `CONTRIBUTING.md`, `AGENTS.md`. Never code, never `docs/releases/`.

- **A fix to a technical claim cites the code that backs it,** `file:line` at `main`, in its commit message. No citation, no edit: file an issue. A page is trusted because someone checked it against the code.
- **A design decision is not a docs fix.** When a page and the code disagree and either could be the intent, file an issue.
- **The repo's writing rules hold:** `AGENTS.md` (Writing, Code blocks), [the documentation guide](../../../docs/contributing/documentation-guide.md), [the runbook guide](../../../docs/contributing/runbook-writing-guide.md) for runbooks, procedures and troubleshooting, and [the layout](../../../docs/contributing/layout.md) for where a page goes.

## What it may merge

Its own pull request whose pages are all internal: `docs/contributing/` and `design/`, read by maintainers and agents. Every other page is an adopter's, `AGENTS.md` and `CONTRIBUTING.md` included, since they bind every agent and contributor: those wait for the maintainer.

## A pull request of the board

- **Internal and adopter pages never share a pull request,** so the internal one can merge. A run opens at most one of each, with every page of its kind it fixes.
- **One commit per page,** `docs(<scope>): <what the page now says>`, with the expert and the backing `file:line` in the body.
- **Title:** `docs: <the main thing the pages now say>`.
- **First lines:** what changed and why, then `Adopter impact:` (`none` unless a runbook's steps changed) and `Proven live:`, as `CONTRIBUTING.md` ("Commits and pull requests") says. Written in full, not on top of the template, with `Closes #<n>` for each issue it fixes.
- **Below:** `## The board` (who sat, and each fix with its expert) and `## Checks and runs` (for a page whose steps were run: how many passed, failed and were not run, and why).
- **Labels:** `area/docs` and `agent/docs-board`.
- **Run the checks that cover documents before pushing:** `mise run check-platform -- --only format --only web-docs`, plus `cli-docs` or `playbook-docs` when their pages changed.

At most five new issues a run, labelled `area/docs`. The run's comment has what else it saw.
