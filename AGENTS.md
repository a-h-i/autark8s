# AGENTS.md

Instructions for coding agents working on autark8s itself. People start at [README.md](README.md).

## What this repo is

The platform that adopters run hosts and clusters with. A project is the adopter's own repository, made by `autark8s init`; `examples/reference/` is one, and `fixture-projects/forgejo/` is the one the checks run on. A project takes the platform by reference, at a release:

- `kubernetes/`: the platform's manifests, published as an OCI artifact; a project's clusters list the parts they take.
- `tofu/modules/`: the OpenTofu modules that create the VMs, which run Talos Linux, and bootstrap each cluster.
- `ansible/ansible_collections/autark8s/host/`: the host collection, which installs the hosts and sets them up to run VMs.
- `autark8s-tools/` and `cli/`: the scripts and the `autark8s` command a project installs through mise.

A change reaches an adopter only through a release they move to. Nothing here runs a cluster.

## Safety rules

- **Root:** never run `sudo`, `su`, `run0` or `pkexec`, unless the person has told you this machine is a test rig: one set aside for tests, such as the dev platform's live tests, where agents may use root. Elsewhere, give the person the exact command, then check the result once they have run it. A test rig lifts only this rule.
- **Secrets:** never generate, write, decrypt, print or read the value of a secret, from a `*.sops.yaml`, a cluster or disk (`~/.ssh/`). The fixture and example projects' secret files are encrypted like an adopter's: create one with `autark8s-secret-skeleton`, never with an editor. Never run `ansible-inventory --list`: the inventory decrypts each host's secrets into it.
- **Commit and push:** work on a branch, never on `main`. Commit, push and open a pull request there when you judge it is time, without asking.

## Where to look

Follow the document for the task. It is scoped to the task and holds the rules that apply to it.

| You are about to                                                       | Follow                                                                                                                                                                                                                                                   |
| ---------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Change a runbook, a procedure or a troubleshooting page                | [docs/contributing/runbook-writing-guide.md](docs/contributing/runbook-writing-guide.md)                                                                                                                                                                 |
| Add, move or rename a documentation page                               | [docs/contributing/documentation-guide.md](docs/contributing/documentation-guide.md)                                                                                                                                                                     |
| Write a dashboard                                                      | [docs/contributing/dashboard-writing-guide.md](docs/contributing/dashboard-writing-guide.md)                                                                                                                                                             |
| Write a test                                                           | [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md)                                                                                                                                                                       |
| Prepare or tag a release                                               | [docs/contributing/release-flow.md](docs/contributing/release-flow.md)                                                                                                                                                                                   |
| Add or change a check                                                  | [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md#4-writing-a-check), `autark8s-check` (its header), and a neighbour in `scripts/check.d/` or `autark8s-tools/lib/check.d/` with its tests in `tests/scripts/check.bats` |
| Plan work, or pick up an issue                                         | [CONTRIBUTING.md](CONTRIBUTING.md#how-work-is-planned)                                                                                                                                                                                                   |
| Change what an adopter does: a runbook's steps, a component, a setting | the runbook in [docs/runbooks/](docs/runbooks/README.md) or the page in [docs/capabilities/](docs/capabilities/), and the reference project in `examples/reference/`                                                                                     |

Two pages apply to almost any change:

- **Where a file goes:** [docs/contributing/layout.md](docs/contributing/layout.md).
- **Labels:** a new `autark8s.org/` key gets its row in [design/labelling-convention.md](design/labelling-convention.md) in the same change.

[design/README.md](design/README.md) is the reference for how a part works and why. Read the page it lists when no document covers the task, or when the change is to the design itself.

A script's header says what it does and how to call it. Read the header, not the whole script.

## How work is done

Work here follows the skills of the `flow` and `groundwork` plugins, from [a-h-i/claude-plugins](https://github.com/a-h-i/claude-plugins). Claude Code loads them: `.claude/settings.json` enables them, and `mise run setup` installs them. Any other agent reads the skill's file and follows it. A document in [Where to look](#where-to-look) wins over a skill where both cover the task.

| You are about to                                      | Follow                                                                                                                               |
| ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Think an idea through before anyone builds it         | [flow:shape-idea](https://github.com/a-h-i/claude-plugins/blob/main/plugins/flow/skills/shape-idea/SKILL.md)                         |
| Plan a feature's goals, architecture and iterations   | [flow:plan-iterations](https://github.com/a-h-i/claude-plugins/blob/main/plugins/flow/skills/plan-iterations/SKILL.md)               |
| Build an iteration, or an issue a plan already covers | [flow:build-iteration](https://github.com/a-h-i/claude-plugins/blob/main/plugins/flow/skills/build-iteration/SKILL.md)               |
| Fix a bug, a failing test or a regression             | [flow:fix-bug](https://github.com/a-h-i/claude-plugins/blob/main/plugins/flow/skills/fix-bug/SKILL.md)                               |
| Review a pull request                                 | [flow:review-pr](https://github.com/a-h-i/claude-plugins/blob/main/plugins/flow/skills/review-pr/SKILL.md)                           |
| Answer a pull request's review comments               | [flow:triage-review](https://github.com/a-h-i/claude-plugins/blob/main/plugins/flow/skills/triage-review/SKILL.md)                   |
| Write code                                            | [groundwork:code-conventions](https://github.com/a-h-i/claude-plugins/blob/main/plugins/groundwork/skills/code-conventions/SKILL.md) |
| Hand work to another agent                            | [groundwork:subagent-team](https://github.com/a-h-i/claude-plugins/blob/main/plugins/groundwork/skills/subagent-team/SKILL.md)       |
| Report back to the agent that handed you work         | [groundwork:subagent-report](https://github.com/a-h-i/claude-plugins/blob/main/plugins/groundwork/skills/subagent-report/SKILL.md)   |

- **Handing work to another agent:** its brief names the skill it follows, and where in the skill to start. It has its diff reviewed by a fresh agent before it reports. An agent only follows what its brief gives it.

## How to work

- **Look at precedent first.** Before adding an option to a shared module, a component or a script, read how the platform already does the same thing. Most needs are already met.
- **Settle what is hard to reverse before building:** a name an adopter's files will carry (a setting, a component, a label, a file path). Offer two or three options with what each costs, and ask.
- **Checks:**
  - While working, run the one that covers the change: `autark8s-check --root . --checks scripts/check.d --only <name>` for the platform's own files, `scripts/check-fixture --only <name>` for a project's, on the fixture, or `bats tests/scripts/<file>.bats`.
  - The pre-push hook runs every check and test on the tip of each pushed branch, one hook at a time on a machine. Don't run the full set by hand before each commit.
  - Don't skip a hook with `--no-verify`. If it fails, fix the cause.
  - [CONTRIBUTING.md](CONTRIBUTING.md#setting-up) says what each hook does, and how a shared machine turns the pre-push hook off.
  - A test or a check covers the platform's own machinery, on fixtures. None asserts what one cluster or app was configured to do.
- **Commit messages and pull request titles:** follow [CONTRIBUTING.md](CONTRIBUTING.md#commits-and-pull-requests).
- **Breaking changes:** say when a change makes an adopter act to take the release, or makes their project, hosts or clusters behave differently after it, and what they must do.
- **Release notes are for adopters only:** people who run hosts and clusters with the platform. A note says what an adopter must know or do to take the release, and nothing else. Nothing about developing autark8s belongs in one: tests, CI, refactors, contributor docs, the dev platform, or a fix to something never released get none. Adopters read the notes on the GitHub release. A note is one YAML file in `docs/releases/unreleased/`, added in the change; `docs/contributing/release-flow.md#2-the-notes-and-scriptsprepare-release` says how. Adopter-facing files (runbooks, procedures, the starter, `examples/reference`) never name that folder.
- **Nothing here proves a change live.** The checks and tests are static. Say so when a change needs a run on a real cluster or host to be trusted.
- **Watch a VM run.** When a VM install, boot or test runs in the background, also start a watcher that wakes you within 5 minutes to check the VM's state: its console, address and disk writes. Don't wait only for the run to exit.
- **Stop a process by its PID.** Find it with an exact match (`pgrep -x <name>`, or the PID the starting tool gave), check what it is, then `kill <pid>`. Never `pkill -f <pattern>`: the pattern also matches the shell running the command, and kills it.
- **Keep your context small.** Search for the line you need instead of reading a long file. Send a large read, such as an upstream chart or source tree, to a subagent with a narrow question.
- **Reports:**
  - The first line says what state the work is in: uncommitted, committed, or pushed.
  - On a rename, list every name derived from it and confirm them in one question.
  - End with at most one explicit question.
- **Writing:** plain English, short sentences, bullets. A tracked file describes the repo as it is, for its reader: no history, no plans.
- **Code blocks:** name the language on every fenced block in `docs/` and `design/` (` ```yaml `, ` ```sh `, ` ```hcl `). The website highlights a block by it, and shows an unnamed one as plain text.
