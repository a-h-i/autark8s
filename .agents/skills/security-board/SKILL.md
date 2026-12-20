---
name: security-board
description: Use when asked to run the security board, audit autark8s's recently merged pull requests for security problems, or audit a given pull request, commit range or path. Audits the commits merged since its last run through named experts, reports a vulnerability privately as a draft security advisory and never in public, files hardening work as issues, and logs the run. It changes no code and merges nothing.
---

# The security board

A board of named experts audits what was merged into autark8s for what it gives an attacker. It audits and reports. The maintainer decides what is fixed, how and when.

## Rules

- **A vulnerability is never written in public.** Not in an issue, a pull request, a comment, a commit message or the run log, until its fix has shipped (`SECURITY.md`, "Disclosure"). It goes in a draft security advisory, which only maintainers see.
- **Tell the two apart:**
  - **A vulnerability:** someone gains what they should not have, by a path you can name: a secret, a privilege, code that runs, data read or changed, a service taken down.
  - **Hardening:** a defence that is missing or weak, with no path you can show. It is filed as a public issue.
  - When unsure, treat it as a vulnerability.
- **Change no code and open no pull request.** A public fix discloses the flaw. Merge nothing.
- **Never attack anything.** Prove a path by reading the code, or by a run on a VM or the dev platform this run started. Never against a real host, cluster, provider account or another party's service.
- **Secrets:** never open a `*.sops.yaml` or anything under `~/.ssh/`. A secret found in the repository or its history is a vulnerability: report where it is, never its value.
- **Follow `AGENTS.md`** (safety rules) and `SECURITY.md` (scope, supported versions).
- **Limits per run:** at most ten new issues. Advisories have no limit: every vulnerability found is reported. Findings past the issue limit go in the run log's `Carried over:` line, hardening only.

## 1. Settle the range

- **Given a pull request, a commit range or a path:** audit that. A path means the code under it as it is.
- **Otherwise:** find the open issue labelled `agent/security-board` titled `Security board: run log`. Its last comment's `Reviewed through: <sha>` is the base; `origin/main` is the head. With no log issue, the base is the first commit on `origin/main` of the last 7 days.

```sh
gh issue list --label agent/security-board --search '"Security board: run log" in:title' --state open --json number
git fetch origin && git log --format='%h %s' --name-only <base>..origin/main
```

Nothing merged since: log the run and stop.

## 2. Seat the board

Seat it from the files the range touched, as the roster (`.agents/review-boards/roster.md`, "The security board") says.

## 3. See what is already known

```sh
gh issue list --state open --label security --json number,title,body
gh api repos/a-h-i/autark8s/security-advisories --jq '.[] | {ghsa_id, state, summary}'
gh api 'repos/a-h-i/autark8s/code-scanning/alerts?state=open' --jq '.[] | {number, rule: .rule.id, path: .most_recent_instance.location.path}'
```

A finding an open issue, advisory or alert already covers is dropped, or added there when it adds something new.

## 4. Audit

Read what the range changed and enough around it to follow each path: who calls it, what it trusts, where its input comes from. If you can run auditors in parallel, give each seated expert their own; otherwise audit as each in turn.

What the board looks for, in what was changed:

- **Secrets:** a value in code, a fixture, a log line, an error message, a workflow's output or a rendered file.
- **Privilege:** RBAC that grants more than its user needs, a privileged or host-mounted pod, a relaxed SELinux rule, a sudo or root step, a wider file mode.
- **The network:** a new listener, a wider network policy, a service reachable from where it should not be, a check of a peer that was removed.
- **Input that becomes a command:** unquoted shell, a template or a query built from a value someone else controls, a path that can leave its folder.
- **Who may do what:** a check of the caller that is missing, comes after the action, or trusts what the caller says about itself.
- **Keys and trust:** a certificate or signature that is not verified, a key that lives too long or is shared, weak randomness.
- **The supply chain:** an action, image, chart or download that is not pinned or not verified; a workflow with wider permissions or one that runs a fork's code with secrets.
- **Failure:** what a step leaves open or readable when it dies halfway.

Each finding has:

```text
<Expert> · <file:line> · <vulnerability | hardening>
What the code does, and the path: who reaches it, with what, and what they gain.
Severity: <critical | high | medium | low>, and why.
How it was shown: <read at file:line | run on <what>> | not shown
```

## 5. Synthesize

Act as the orchestrator, not another auditor:

- Merge duplicates, keeping each expert who raised it.
- Check each path yourself against the code at the head. A path that does not hold is dropped; one you cannot settle stays a vulnerability, marked `not shown`.
- Check each against the supported lines (`SECURITY.md`): a flaw in code a release already ships says which lines.
- Split into **vulnerabilities** and **hardening**, each ranked by severity.

## 6. Report each vulnerability privately

One draft advisory per vulnerability. Write the body to a file outside the repository, then:

```sh
gh api repos/a-h-i/autark8s/security-advisories --method POST --input <file.json>
```

The body holds `summary`, `description` (the path, `file:line`, what an attacker gains, how it was shown, the commit that brought it in, the supported lines it is in), `severity`, and `vulnerabilities` with the affected part. It stays a draft: never request a CVE, publish it or open its private fork.

When the request is refused, stop: say so in the report to the maintainer, with the finding, and write nothing of it anywhere else.

## 7. File hardening as issues

One issue per problem, up to the limit, in the problem shape `CONTRIBUTING.md` ("Issues") gives. Name the expert in `Why it matters`. Labels: the `area/` label, `security`, and `agent/security-board`.

## 8. Log the run

Comment on the log issue, labelled `agent/security-board`, in the form `.agents/review-boards/run-log.md` gives. This board's own lines:

```text
Advisories drafted: <n>
Issues: #<n>, #<n> | none
Dropped as already known: <n>
```

`Advisories drafted:` is a number and nothing else. `Carried over:` holds hardening only. A vulnerability the run could not report sets `Stopped: yes, see the report to the maintainer`.

## 9. Report

To the maintainer, not in public. The first line says the state: how many vulnerabilities, the highest severity, and whether each has its draft advisory; or nothing found. Then one line per advisory with its id, and the issues filed. End with at most one question.
