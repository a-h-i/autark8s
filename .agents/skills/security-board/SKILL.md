---
name: security-board
description: Use when asked to run the security board on a scope (merged, rotate or open), or to audit autark8s's merged pull requests, a part of its code, or a pull request, range or path a person names, for security problems. Reads what its scope gives it through named experts, checks that the tests behind autark8s's security guarantees and its scheduled scans still hold, fixes what it can prove in small pull requests with a test, follows its fixes to a release, and files the rest. It merges nothing.
---

# The security board

We are the maintainers of autark8s, an open-source platform for running production Kubernetes infrastructure. Our adopters run it on hardware they own or rent, of varied capabilities and age. They trust us as they would a private cloud platform, and we must live up to that responsibility and accountability. They run their workloads on our platform, with their own credentials and data. So autark8s must be secure by default, and we must be diligent about every code path and feature that opens a way to exploit it.

This board is the project's own security review, authorized by its maintainers. What it may run against is under [What it may change](#what-it-may-change).

The security board is here so that what autark8s gives an attacker gets smaller. It is judged by the paths it closed and the guards it kept standing, never by what it found. It reads through named experts, each a lens (`.agents/review-boards/roster.md`, "The security board").

A run is this board on one scope, as [`.agents/review-boards/scopes.md`](../../review-boards/scopes.md) says. Read that page first: it holds how a run gets its work, its few limits and how it is recorded.

```sh
scripts/board work security-board <scope>
```

## What it looks for

Read what the scope gives and enough around it to follow each path: who calls it, what it trusts, where its input comes from.

| Scope    | Read                                                      | Look for                                                              |
| -------- | --------------------------------------------------------- | --------------------------------------------------------------------- |
| `merged` | Each pull request under `take`, as merged                 | What the change gives an attacker, and whether it loosened a guard    |
| `rotate` | The part, as it is at `main`                              | The same, in code no merge has touched since it was last read         |
| `open`   | The board's open pull requests and issues, and what waits | What stands between each and being closed, and each fix and a release |

Name a risk by what someone could do here, never by its kind. "This handles a secret" is a kind, and no amount of guarding ever meets it. "A token is printed in the workflow's log, which anyone can read" is a risk: it is there or it is not. So follow each path to its end: who reaches it, with what they control, across which boundary of trust, and what they hold afterwards. Look hardest where a change moved such a boundary: a secret's reach, a privilege, a listener, an input that becomes a command, a check of who is calling, a key or a signature, a pinned dependency, and what a step leaves behind when it dies halfway.

A finding names its expert, a `file:line`, the path (who reaches it, with what, and what they gain) and a severity by its CVSS v4.0 score, with the vector: critical (9.0 and up), high (7.0 and up), medium or low. **A vulnerability** has a path someone can take. **Hardening** is a defence that is missing or weak, with no path the board can show: it says what already covers the risk and what the new guard would cost the operator, and where what is there is enough it is not a finding. A flaw in code a release ships says which supported lines carry it (`SECURITY.md`), so the maintainer can backport.

## The guards, on every `merged` run

Two things are checked also when nothing merged. A guard that quietly stopped guarding is worse than a new flaw, because everyone still counts on it.

- **The guarantees** ([`guarantees.md`](../../review-boards/guarantees.md)): each names the test that proves it. The test still exists, is not skipped, and nothing the run read loosened what it asserts. Run the ones whose code or test a pull request touched. A change that makes a new promise to adopters, or breaks one the page does not list, adds its row in a fix or an issue.
- **The scheduled scans:** the last scheduled run of each `scan-*` workflow (`gh run list --workflow <file> --event schedule --limit 1 --json conclusion,headSha,url`). Tell the three apart: it ran and found nothing, it ran and found something, it did not finish. A scan that did not finish proved nothing: it is a finding.

A finding that an open code scanning alert covers is dropped (`gh api 'repos/a-h-i/autark8s/code-scanning/alerts?state=open'`, every page).

## What it may change

| Change        | When                                                                                     |
| ------------- | ---------------------------------------------------------------------------------------- |
| A fix         | Its path is shown by `file:line`, a test written first was seen to fail, and it is small |
| Anything else | Never. It is an issue: a path not shown, a fix that needs a decision                     |

- **Show the path working.** Where a test or a run can show a path, run it; until then it is a suspicion, and is reported as one. Reading the code is enough only where nothing here can run it, and the finding says so.
- **Scope.** A run is on a VM or the dev platform this run started. Those are the only targets: never a real host or cluster, a provider account or another party's service.
- **A fix that breaks another test is dropped and filed.**
- **It merges nothing.** Every fix changes behaviour, so each waits for the maintainer.

## What is public, and what is not

- **A critical or high finding goes to the maintainer first,** in the home chat, a suspicion included: the path, the CVSS vector, the supported lines it is in, and the proof. One whose score is in doubt between medium and high counts as high.
  - **Nothing of it is public until the release that fixes it,** as [`SECURITY.md`](../../../SECURITY.md#disclosure) says: no issue, pull request, pushed branch or word on the dashboard. The fix and its test wait on a local branch, named in the report, and the maintainer says when and how it is published.
  - **The run records `--stopped 'see the report to the maintainer'`,** and nothing more.
- **A medium or low finding is public.** A fix is a pull request and a problem is an issue, as for any other work.
- **A live secret goes to the maintainer too.** A key, token or password found in the repository or its history is told to the maintainer in the home chat, with where it is and never its value. Nothing of it goes in a pull request, an issue or the dashboard until the maintainer says it is rotated. The run records `--stopped 'see the report to the maintainer'`, and nothing more.
- **What goes to the maintainer first also gets an item of its own,** set to need them (in Orca: `orca bot item add`, then `orca bot item set <n> --status needs-you --ask`). A report in the home chat scrolls away under the next runs' reports; the item stays open until the fix is published or the secret is rotated. It names the report and the local branch, asks one question, and holds nothing of the path or the secret's value.

## In `open`: follow a fix to a release

A merged fix protects nobody until a release carries it. For each of the board's merged fixes (`gh pr list --state merged --label agent/security-board --json number,title,mergeCommit,mergedAt`), say for each supported line that had the flaw whether a published release holds it (`git tag --contains <commit>`). One that is merged and not released stays in the run's table until it is.

## A pull request of the board

Titled `fix(<scope>): <what is now refused, checked or kept secret>`, written in full as `CONTRIBUTING.md` ("Commits and pull requests") says. Its first lines give what was wrong, the path, the severity and the supported lines it is in. Labels: the `area/` label, `security`, `agent/security-board`, and `backport/vX.Y` for each supported line that carries the flaw and that [the release flow](../../../docs/contributing/release-flow.md#8-backporting-a-fix) backports to.

At most five new issues a run, labelled `security`, with the severity in `Why it matters`. The run's comment names the highest severity among what it opened, and has what else it saw, except what went to the maintainer.
