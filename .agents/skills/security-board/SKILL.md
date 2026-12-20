---
name: security-board
description: Use when asked to run the security board, audit autark8s's recently merged pull requests for security problems, or audit a given pull request, commit range or path. Audits the commits merged since its last run through named experts, fixes what it can prove in small pull requests with a test, files the rest as issues, and logs the run. It merges nothing.
---

# The security board

A board of named experts audits what was merged into autark8s for what it gives an attacker. It is biased to action: it fixes a problem it can prove, in a pull request of its own, and files the rest as issues. The maintainer merges every fix.

## Rules

- **Findings are public.** A fix is a pull request and a problem is an issue, as for any other work. `SECURITY.md` asks outside reporters to prefer a private report; it does not bind this board.
- **A live secret is the exception.** A key, token or password found in the repository or its history is told to the maintainer in the run's report, with where it is and never its value. Nothing of it goes in a pull request, an issue or the log until the maintainer says it is rotated.
- **A fix is its own pull request.** It needs the path, cited by `file:line`, and a test that fails before the fix and passes after. Without both, file it. Labels `security` and `agent/security-board`.
- **One concern per pull request,** small enough to review in a few minutes. A fix that needs a design decision, or changes a name an adopter's files carry, is an issue.
- **Merge nothing.** Every fix waits for the maintainer (`CONTRIBUTING.md`, "What agents merge").
- **Leave alone code an open pull request touches:** someone is working there.
- **Never attack anything.** Prove a path by reading the code, by a test, or by a run on a VM or the dev platform this run started. Never against a real host, cluster, provider account or another party's service.
- **Secrets:** never open a `*.sops.yaml` or anything under `~/.ssh/`.
- **Follow `AGENTS.md`** (precedent first, checks, safety rules), `SECURITY.md` (scope, supported versions) and the layout (`docs/contributing/layout.md`).
- **Limits per run:** at most ten pull requests and ten new issues. With ten open pull requests labelled `agent/security-board`, open none. Findings past the limit are not dropped: list them in the run log's `Carried over:` line, and the next run takes the ones that still hold first.

## 1. Settle the range

- **Given a pull request, a commit range or a path:** audit that. A path means the code under it as it is.
- **Otherwise:** find the open issue labelled `agent/security-board` titled `Security board: run log`. Its last comment's `Reviewed through: <sha>` is the base; `origin/main` is the head. With no log issue, the base is the first commit on `origin/main` of the last 7 days.

```sh
gh issue list --label agent/security-board --search '"Security board: run log" in:title' --state open --json number
git fetch origin && git log --format='%h %s' --name-only <base>..origin/main
```

Leave out commits from this board's own pull requests. The last log comment's `Carried over:` findings join this run's. Nothing left: log the run and stop.

## 2. Seat the board

Seat it from the files the range touched, as the roster (`.agents/review-boards/roster.md`, "The security board") says.

## 3. See what is already open

```sh
gh pr list --state open --json number,title,files,labels
gh issue list --state open --label security --json number,title,body
gh api 'repos/a-h-i/autark8s/code-scanning/alerts?state=open' --jq '.[] | {number, rule: .rule.id, path: .most_recent_instance.location.path}'
```

Note every file an open pull request touches: those are out of bounds for a fix. A finding an open issue, pull request or alert already covers is dropped, or added there when it adds something new.

## 4. Audit

Read what the range changed and enough around it to follow each path: who calls it, what it trusts, where its input comes from. If you can run auditors in parallel, give each seated expert their own; otherwise audit as each in turn.

What the board looks for, in what was changed:

- **Secrets:** a value in code, a fixture, a log line, an error message, a workflow's output or a rendered file.
- **Privilege:** RBAC that grants more than its user needs, a privileged or host-mounted pod, a relaxed SELinux rule, a sudo or root step, a wider file mode.
- **The network:** a new listener, a wider network policy, a service reachable from where it should not be, a check of a peer that was removed.
- **Input that becomes a command:** unquoted shell, a template or a query built from a value someone else controls, a path that can leave its folder.
- **Who may do what:** a check of the caller that is missing, comes after the action, or trusts what the caller says about itself.
- **Keys and trust:** a certificate or signature that is not verified, a key that lives too long or is shared, weak randomness.
- **The supply chain:** an action, image, chart or download that is not pinned or not verified; a workflow with wider permissions, or one that runs a fork's code with secrets.
- **Failure:** what a step leaves open or readable when it dies halfway.

Each finding has:

```text
<Expert> · <file:line> · <vulnerability | hardening>
What the code does, and the path: who reaches it, with what, and what they gain.
Severity: <critical | high | medium | low>, and why.
Fix: the change, or "issue" when it needs a decision or the path is not shown.
```

A vulnerability has a path someone can take. Hardening is a defence that is missing or weak, with no path you can show.

## 5. Synthesize

Act as the orchestrator, not another auditor:

- Merge duplicates, keeping each expert who raised it.
- Check each path yourself against the code at the head. A path that does not hold is dropped.
- Check each against the supported lines (`SECURITY.md`): a flaw in code a release already ships says which lines, so the maintainer can backport.
- Rank by severity. Split into **fix now** (a path shown, a test that can fail on it, small) and **issue**. Fixes stay outside files open pull requests touch.

## 6. Fix, one pull request per concern

In rank order, up to the limit:

```sh
git worktree add .claude/worktrees/security-board-<slug> -b security-board/<slug> origin/main
```

- Write the test first and see it fail.
- Make the change, then run the tests and checks that cover it: `go test ./...` in the changed Go module, `bats tests/scripts/<file>.bats` for a script, `mise run check-platform -- --only <name>` for the platform's files. A fix that breaks another test is dropped and filed.
- Push one branch at a time: the pre-push hook runs every check, one hook at a time on a machine.
- Commit and title as `fix(<scope>): <what is now refused, checked or kept secret>`, per `CONTRIBUTING.md` ("Commits and pull requests"). The description's first lines say what was wrong, the path, the severity and the supported lines it is in. Fill the template's other lines as they stand.
- Labels: the `area/` label, `security`, `agent/security-board`, and `backport/vX.Y` for each supported line that carries the flaw.

## 7. File the rest as issues

One issue per problem, up to the limit, in the problem shape `CONTRIBUTING.md` ("Issues") gives, with the severity in `Why it matters` beside the expert's name. Labels: the `area/` label, `security`, and `agent/security-board`.

## 8. Log the run

Comment on the log issue, labelled `agent/security-board`, in the form `.agents/review-boards/run-log.md` gives. This board's own lines:

```text
Pull requests: #<n> <severity>, ... | none
Issues: #<n> <severity>, ... | none
Left alone (open pull requests): <files> | none
Dropped as already open: #<n> | none
```

A live secret sets `Stopped: yes, see the report to the maintainer`, and nothing more.

## 9. Report

The first line says the state: the pull requests and issues opened with the highest severity among them, or nothing found. A live secret comes before everything else. Then the range and who sat. End with at most one question.
