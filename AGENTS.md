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
- **Secrets:** never generate, write, decrypt, print or read the value of a secret, from a `*.sops.yaml`, a cluster or disk (`~/.ssh/`). Never run `ansible-inventory --list`: the inventory decrypts each host's secrets into it. Two kinds of project in this repo differ:
  - **A fixture project (`fixture-projects/`) is ours, and its keys and secrets are test values.** Make, read and change them freely. A fixture may keep its own test key in its folder, private half included, in plain text. That key is used by that fixture and nothing else.
  - **An example project (`examples/`) keeps keys nobody holds,** so an adopter who copies it and keeps a key shares it with no one ([examples/reference/README.md](examples/reference/README.md#the-example-keys)). Create its secret files with `autark8s secret new`, never with an editor. Only under `fixture-projects/` and `examples/`, where a check needs a value in such a file, you may encrypt obviously fake placeholder values (`example-...`) with sops to that project's own example recipients, from a temporary file outside the repository that you delete. Never a real, random or generated value, and never for any other project.
- **Commit and push:** work on a branch, never on `main`. Commit, push and open a pull request there when you judge it is time, without asking.

## Where to look

Follow the document for the task. It is scoped to the task and holds the rules that apply to it.

| You are about to                                                       | Follow                                                                                                                                                                                                                                                  |
| ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Change a runbook, a procedure or a troubleshooting page                | [docs/contributing/runbook-writing-guide.md](docs/contributing/runbook-writing-guide.md)                                                                                                                                                                |
| Add, move or rename a documentation page                               | [docs/contributing/documentation-guide.md](docs/contributing/documentation-guide.md)                                                                                                                                                                    |
| Write a dashboard                                                      | [docs/contributing/dashboard-writing-guide.md](docs/contributing/dashboard-writing-guide.md)                                                                                                                                                            |
| Write a test                                                           | [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md)                                                                                                                                                                      |
| Prove a change live, or work on the test rig                           | [docs/contributing/live-proofs.md](docs/contributing/live-proofs.md)                                                                                                                                                                                    |
| Prepare or tag a release                                               | [docs/contributing/release-flow.md](docs/contributing/release-flow.md)                                                                                                                                                                                  |
| Release the dev platform's package                                     | [docs/contributing/dev-platform-release-flow.md](docs/contributing/dev-platform-release-flow.md)                                                                                                                                                        |
| Add or change a check                                                  | [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md#4-writing-a-check), `autark8s check --help`, and a neighbour in `scripts/check.d/` or `cli/internal/check/home/check.d/` with its tests in `tests/scripts/check.bats` |
| Plan work, or pick up an issue                                         | [CONTRIBUTING.md](CONTRIBUTING.md#how-work-is-planned)                                                                                                                                                                                                  |
| Change what an adopter does: a runbook's steps, a component, a setting | the runbook in [docs/runbooks/](docs/runbooks/README.md) or the page in [docs/capabilities/](docs/capabilities/), and the reference project in `examples/reference/`                                                                                    |

Two pages apply to almost any change:

- **Where a file goes:** [docs/contributing/layout.md](docs/contributing/layout.md).
- **Labels:** a new `autark8s.org/` key gets its row in [design/labelling-convention.md](design/labelling-convention.md) in the same change.

[design/README.md](design/README.md) is the reference for how a part works and why. Read the page it lists when no document covers the task, or when the change is to the design itself.

A script's header says what it does and how to call it. Read the header, not the whole script.

## How to work

- **Look at precedent first.** Before adding an option to a shared module, a component or a script, read how the platform already does the same thing. Most needs are already met.
- **Settle what is hard to reverse before building:** a name an adopter's files will carry (a setting, a component, a label, a file path). Offer two or three options with what each costs, and ask.
- **Checks:**
  - While working, run the one that covers the change: `mise run check-platform -- --only <name>` for the platform's own files, `scripts/check-fixture --only <name>` for a project's, on the fixture, or `bats tests/scripts/<file>.bats`.
  - The pre-push hook runs the affected checks and tests on the tip of each pushed branch, one hook at a time on a machine. Don't run the full set by hand before each commit.
  - Don't skip a hook with `--no-verify`. If it fails, fix the cause.
  - [CONTRIBUTING.md](CONTRIBUTING.md#setting-up) says what each hook does, and how a shared machine turns the pre-push hook off.
  - A test or a check covers the platform's own machinery, on fixtures. None asserts what one cluster or app was configured to do.
- **Commit messages and pull request titles:** follow [CONTRIBUTING.md](CONTRIBUTING.md#commits-and-pull-requests).
- **Breaking changes:** say when a change makes an adopter act to take the release, or makes their project, hosts or clusters behave differently after it, and what they must do.
- **Release notes are for adopters only:** people who run hosts and clusters with the platform. A note says what an adopter must know or do to take the release, and nothing else. Nothing about developing autark8s belongs in one: tests, CI, refactors, contributor docs, the dev platform, or a fix to something never released get none. Adopters read the notes on the GitHub release. A note is one YAML file in `docs/releases/unreleased/`, or for a part of ADI in its own folder (`docs/contributing/release-flow.md#adis-notes`), added in the change; `docs/contributing/release-flow.md#2-the-notes-and-scriptsprepare-release` says how. Adopter-facing files (runbooks, procedures, the starter, `examples/reference`) never name those folders.
- **Prove a change live.** The checks and tests are static. A change to what a host, a VM or a cluster runs gets a live run before it merges, on a VM, the dev platform or the test rig, as [docs/contributing/live-proofs.md](docs/contributing/live-proofs.md) says. `Proven live: no` is for a change no machine there can run, with the reason.
- **Watch a VM run.** When a VM install, boot or test runs in the background, also start a watcher that wakes you within 5 minutes to check the VM's state: its console, address and disk writes. Don't wait only for the run to exit.
- **Stop a process by its PID.** Find it with an exact match (`pgrep -x <name>`, or the PID the starting tool gave), check what it is, then `kill <pid>`. Never `pkill -f <pattern>`: the pattern also matches the shell running the command, and kills it.
- **Keep your context small.** Search for the line you need instead of reading a long file. Send a large read, such as an upstream chart or source tree, to a subagent with a narrow question.
- **Reports:**
  - The first line says what state the work is in: uncommitted, committed, or pushed.
  - On a rename, list every name derived from it and confirm them in one question.
  - End with at most one explicit question.
- **Writing:** plain English, short sentences, bullets. A tracked file describes the repo as it is, for its reader: no history, no plans.
- **Code blocks:** name the language on every fenced block in `docs/` and `design/` (` ```yaml `, ` ```sh `, ` ```hcl `). The website highlights a block by it, and shows an unnamed one as plain text.
