# AGENTS.md

Instructions for coding agents working in this repo. People start at [README.md](README.md).

## What this repo is

The repo root is the platform: what Ansible, OpenTofu and Flux use to run hosts and clusters. A project is an adopter's repo, or `examples/reference/` here. It describes what runs:

1. `topology/` says what each host offers, and which cluster runs on which hosts.
2. Ansible installs the hosts and sets them up to run VMs.
3. OpenTofu creates the VMs, which run Talos Linux, and bootstraps each cluster.
4. Flux applies the project's `kubernetes/` folder from `main`, so every merge to `main` is a deploy.

## Safety rules

- **Root:** never run `sudo`, `su`, `run0` or `pkexec`. Give the person the exact command, then check the result once they have run it.
- **Secrets:** never generate, write, decrypt, print or read the value of a secret: not from a `*.sops.yaml`, not from a cluster (`kubectl get secret -o yaml`), not from disk (`~/.ssh/`).
  - You may write everything around a secret: the manifests that use it, and the keys it must hold. A SOPS file's keys are plain text, so you can see what a file holds without decrypting it.
  - A new secret file is yours to create, with `autark8s-secret-skeleton`: it writes the file encrypted, with the keys you name and empty values. The person fills them in with the `sops edit` command it prints. Never add a key to an encrypted file with an editor.
  - The repo's scripts may encrypt and decrypt, and you may run them. They keep decrypted values in memory, under `$XDG_RUNTIME_DIR/autark8s/<cluster>/`. Never copy a value out of there.
  - Never run `ansible-inventory --list` or print a host's variables: the inventory decrypts each host's secrets into them ([design/secrets.md](design/secrets.md#4-adding-or-changing-a-secret)).
  - Public keys are not secrets: SSH `authorized_keys` entries and age recipients.
- **Clusters and hosts:** reading is fine. Anything that changes one needs the person's explicit OK first:
  - `tofu apply`;
  - `talosctl apply-config`, `upgrade` or `reset`;
  - `kubectl apply`, `edit` or `delete`, and suspending Flux;
  - `ansible-playbook` against a host.
- **Never remove a `prevent_destroy`** to get an apply through. Never force-push `main`.
- **Commit and push only when asked.**

## Where to look

Follow the document for the task. It is scoped to the task and holds the rules that apply to it.

| You are about to                                                                                  | Follow                                                                                                                                                                                                                                                   |
| ------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Do a task that has a runbook: a new app, a new cluster, one more host, a new observability tenant | [docs/runbooks/](docs/runbooks/README.md), step by step                                                                                                                                                                                                  |
| Do one step several runbooks share: install a host, upgrade Talos, add an admin                   | [docs/procedures/](docs/procedures/README.md)                                                                                                                                                                                                            |
| Find out what is wrong                                                                            | [docs/troubleshooting/](docs/troubleshooting/README.md)                                                                                                                                                                                                  |
| Write a runbook, a procedure or a troubleshooting page                                            | [docs/contributing/runbook-writing-guide.md](docs/contributing/runbook-writing-guide.md)                                                                                                                                                                 |
| Add, move or rename a documentation page                                                          | [docs/contributing/documentation-guide.md](docs/contributing/documentation-guide.md)                                                                                                                                                                     |
| Write a dashboard                                                                                 | [docs/contributing/dashboard-writing-guide.md](docs/contributing/dashboard-writing-guide.md)                                                                                                                                                             |
| Write a test                                                                                      | [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md)                                                                                                                                                                       |
| Prepare or tag a release                                                                          | [docs/contributing/release-flow.md](docs/contributing/release-flow.md)                                                                                                                                                                                   |
| Add or change a check                                                                             | [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md#4-writing-a-check), `autark8s-check` (its header), and a neighbour in `scripts/check.d/` or `autark8s-tools/lib/check.d/` with its tests in `tests/scripts/check.bats` |

Two pages apply to almost any change:

- **Where a file goes:** [docs/contributing/layout.md](docs/contributing/layout.md).
- **Labels:** a new `autark8s.org/` key gets its row in [design/labelling-convention.md](design/labelling-convention.md) in the same change.

[design/README.md](design/README.md) is the reference for how a part works and why. You don't need it to follow a runbook. Read the page it lists when no document covers the task, or when the change is to the design itself.

A script's header says what it does and how to call it. Read the header, not the whole script.

## Reading a cluster or a host

Do these yourself; don't ask the person to run them and paste the output.

- **Kubernetes:** `eval "$(autark8s-kubeconfig <cluster>)"`, then `mise exec -- kubectl get ...`. Leave out `--oidc`: it opens a browser and waits.
- **Talos:** `talosctl --talosconfig "$(autark8s-talosconfig <cluster>)" ...`, for reads such as `get`, `logs` and `dmesg`.
- **Capacity:** `autark8s-host-capacity` shows what each host has and what its VMs are allocated, from the files alone.
- **A host:** `ssh root@<host>` uses the person's SSH agent. You never see the key.
- **Your setup:** `autark8s-doctor` says what is missing on this machine.

If one of these fails for lack of a key or of access, say so once and name the command. Don't work around it.

## How to work

- **Look at precedent first.** Before adding an option to a shared module, a base or a script, read how the other clusters and apps already do the same thing. Most needs are already met.
- **Settle what is hard to reverse before building:** which cluster hosts it, its names, its hostname. Offer two or three options with what each costs, and ask.
- **Dry runs are yours.** Run the checks, `kustomize build`, `kubectl diff` and `autark8s-tofu <cluster> plan -out=<file>` yourself. Then ask for one OK that covers every apply.
- **Secrets the person must supply:** create every file first with `autark8s-secret-skeleton`, then ask for all the values in one message. Per file: its path, its keys, where each value comes from, and the `sops edit` command.
- **Checks:**
  - While working, run the one that covers the change: `autark8s-check --root . --checks scripts/check.d --only <name>` for the platform's own files, `AUTARK8S_PLATFORM=$PWD/kubernetes autark8s-check --root fixture-projects/forgejo --only <name>` for a project's, on the fixture, or `bats tests/scripts/<file>.bats`.
  - The pre-push hook runs every check and test on the commit being pushed. Don't run the full set by hand before each commit.
  - The pre-commit hook refuses a commit whose staged files `mise run format` would change. It formats them in place: stage them and commit again.
  - Don't skip a hook with `--no-verify`. If it fails, fix the cause.
  - A test or a check covers the platform's own machinery, on fixtures. None asserts what one cluster or app was configured to do.
- **Commit messages and pull request titles:** follow [CONTRIBUTING.md](CONTRIBUTING.md#commits-and-pull-requests).
- **Release notes:** `docs/releases/next.md` is for what an adopter needs to know, not a history of changes: git holds that. Add a line only when an adopter must act to take the release, or their project, hosts or clusters behave differently after it. Tests, CI, refactors, diagnostics and fixes to something never released get none ([docs/contributing/release-flow.md](docs/contributing/release-flow.md#2-the-notes-and-scriptsprepare-release)).
- **Nothing here proves a change live.** The checks and tests are static. After an apply, verify what a user would see, for every kind of user: the admin's path, a plain member's, and no sign-in at all. Look at logs, public URLs and Flux's status before you say it works.
- **A breaking merge:** say when a merge to `main` would break a running cluster the moment Flux applies it.
- **Keep your context small.** Search for the line you need instead of reading a long file. Send a large read, such as an upstream chart or source tree, to a subagent with a narrow question.
- **Reports:**
  - The first line says what state the work is in: uncommitted, committed, pushed, or applied.
  - On a rename, list every name derived from it (DNS zone, buckets, branch, credentials) and confirm them in one question.
  - End with at most one explicit question.
- **Writing:** plain English, short sentences, bullets. A tracked file describes the repo as it is, for its reader: no history, no plans.
- **Code blocks:** name the language on every fenced block in `docs/` and `design/` (` ```yaml `, ` ```sh `, ` ```hcl `). The website highlights a block by it, and shows an unnamed one as plain text.
