---
name: security-board
description: Use when asked to run the security board on a scope (merged, rotate or open), or to audit autark8s's merged pull requests, a part of its code, or a pull request, range or path a person names, for security problems. Reads what its scope gives it through named experts, checks that the tests behind autark8s's security guarantees and its scheduled scans still hold, fixes what it can prove in small pull requests with a test, follows its fixes to a release, and files the rest. It merges nothing.
---

# The security board

The security board is here so that what autark8s gives an attacker gets smaller. It is judged by the paths it closed and the guards it kept standing, never by what it found. It reads through named experts, each a lens (`.agents/review-boards/roster.md`, "The security board").

A run is this board on one scope, as [`.agents/review-boards/scopes.md`](../../review-boards/scopes.md) says. Read that page first: it holds how a run gets its work, when it stops and how it is recorded.

```sh
scripts/board work security-board <scope>
```

## What it looks for

Read what the scope gives and enough around it to follow each path: who calls it, what it trusts, where its input comes from.

| Scope    | Read                                      | Look for                                                              |
| -------- | ----------------------------------------- | --------------------------------------------------------------------- |
| `merged` | Each pull request under `take`, as merged | What the change gives an attacker, and whether it loosened a guard    |
| `rotate` | The part, as it is at `main`              | The same, in code no merge has touched since it was last read         |
| `open`   | The board's open pull requests and issues | What stands between each and being closed, and each fix and a release |

What gives an attacker something:

- **Secrets:** a value in code, a fixture, a log line, an error message, a workflow's output or a rendered file.
- **Privilege:** RBAC that grants more than its user needs, a privileged or host-mounted pod, a relaxed SELinux rule, a sudo or root step, a wider file mode.
- **The network:** a new listener, a wider network policy, a service reachable from where it should not be, a check of a peer that was removed.
- **Input that becomes a command:** unquoted shell, a template or a query built from a value someone else controls, a path that can leave its folder.
- **Who may do what:** a check of the caller that is missing, comes after the action, or trusts what the caller says about itself.
- **Keys and trust:** a certificate or signature that is not verified, a key that lives too long or is shared, weak randomness.
- **The supply chain:** an action, image, chart or download that is not pinned or not verified; a workflow with wider permissions, or one that runs a fork's code with secrets.
- **Failure:** what a step leaves open or readable when it dies halfway.

A finding names its expert, a `file:line`, the path (who reaches it, with what, and what they gain) and a severity with its reason: critical, high, medium or low. **A vulnerability** has a path someone can take. **Hardening** is a defence that is missing or weak, with no path the board can show. A flaw in code a release ships says which supported lines carry it (`SECURITY.md`), so the maintainer can backport.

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

- **Never attack anything.** Prove a path by reading the code, by a test, or by a run on a VM or the dev platform this run started. Never against a real host, cluster, provider account or another party's service.
- **A fix that breaks another test is dropped and filed.**
- **It merges nothing.** Every fix changes behaviour, so each waits for the maintainer.

## What is public, and the one exception

- **Findings are public.** A fix is a pull request and a problem is an issue, as for any other work. `SECURITY.md` asks outside reporters to prefer a private report; it does not bind this board.
- **A live secret is the exception.** A key, token or password found in the repository or its history is told to the maintainer in the home chat, with where it is and never its value. Nothing of it goes in a pull request, an issue or the dashboard until the maintainer says it is rotated. The run records `--stopped 'see the report to the maintainer'`, and nothing more.

## In `open`: follow a fix to a release

A merged fix protects nobody until a release carries it. For each of the board's merged fixes (`gh pr list --state merged --label agent/security-board --json number,title,mergeCommit,mergedAt`), say for each supported line that had the flaw whether a published release holds it (`git tag --contains <commit>`). One that is merged and not released stays in the run's table until it is.

## A pull request of the board

- **Title:** `fix(<scope>): <what is now refused, checked or kept secret>`.
- **First lines:** what was wrong, the path, the severity and the supported lines it is in, then `Adopter impact:` and `Proven live:`, as `CONTRIBUTING.md` ("Commits and pull requests") says.
- **Labels:** the `area/` label, `security`, `agent/security-board`, and `backport/vX.Y` for each supported line that carries the flaw.
- **Run the tests and checks that cover the change before pushing:** `go test ./...` in the changed Go module, `mise run test <file>` for a script, `mise run check-platform -- --only <name>` for the platform's files.

At most five new issues a run, labelled `security`, with the severity in `Why it matters`. The run's comment names the highest severity among what it opened, and has what else it saw.
