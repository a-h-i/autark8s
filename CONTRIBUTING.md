# Contributing

Everyone who takes part in autark8s follows its [Code of Conduct](CODE_OF_CONDUCT.md).

## Setting up

A machine for autark8s itself needs what a project's `repo` role needs ([setting up a workstation](docs/runbooks/set-up-a-workstation.md), steps 3 and 6), from this repo's root, and:

- **podman or Docker,** for the `talos-validate` check, which runs kube-apiserver in a container. The doctor doesn't check for it.
- **The dependencies that are not tools:** `mise run setup` installs the Ansible collections that `ansible-lint` and the tests read, into `ansible/collections/`, and the npm package [`@autark8s/brand`](https://www.npmjs.com/package/@autark8s/brand), the diagrams' colours, into `scripts/diagrams/node_modules/`.
  - `mise install` runs it, and so does entering the repo in a shell with `mise activate`, when one of them is missing or older than its pins. Each task installs what it reads even without either hook. For example, `format-ansible` needs only the collections and `diagrams` needs only the npm packages.
  - mise's [task cache](https://mise.jdx.dev/tasks/caching.html) keeps what it installed: another checkout with the same pins, `mise.toml` and tool versions gets a copy in under a second, with no download.
  - The Linux and macOS checks keep mise's task cache between runs, so these and the passed script tests are restored from it.
  - To add a dependency, give it a task like [ansible-deps](mise-tasks/ansible-deps), a file in `mise-tasks/` when a script test reads it and in [mise.toml](mise.toml) otherwise, with its lockfile as `sources`, the folder it fills as `outputs` and `cache = { enabled = true }`, and add it to `depends` in `setup` and each task that reads it.
- **The hooks:** entering the repo in a shell with `mise activate` installs the pre-commit and pre-push hooks. A different existing hook is moved to `<hook>.old`.
  - The pre-commit hook refuses a commit whose staged files `mise run format` would change, or that lacks a file it generates from them, such as a playbook's reference page, and writes them.
  - The `format` check fails CI and the pre-push hook on any file `mise run format` would change, so a commit made without the hook doesn't get through.
  - The pre-push hook (`scripts/pre-push`) runs the affected tasks of `mise run pre-push` on a copy of the tip of each pushed branch, once, measuring changes against the remote commit (or the merge base with `origin/main` or `main` for a new branch), and naming each skipped task. A change to `mise.toml`, `mise.lock`, `scripts/pre-push` or `scripts/lib/`, or no safe base, runs every task. The copy gets the dependencies that commit pins. An uncommitted change or an untracked file does not count. One hook runs at a time on a machine: a second waits, and says so.
  - A shared machine that relies on CI turns the pre-push hook off with `git config autark8s.prePush off` (`--global` for a user, `--system` for the machine): the hook then says it was skipped. Run the check that covers the change, push, and read the pull request's checks. `--no-verify` stays off limits.
- **The checks:** `mise run check` runs, in parallel, `autark8s check` on the platform and on the `forgejo` fixture project, and the linters: `jsonschema lint` on the JSON Schemas, `go vet`, `shellcheck`, and `actionlint` and `zizmor` on the workflows, each only when a file it reads changed. `mise run test` runs the script tests ([test guide](docs/contributing/test-writing-guide.md#2-script-tests)), `mise run test-go` the Go tests and `mise run test-python` the Python unit tests. `mise run pre-push` runs all four in parallel, and stops the others at the first failure. CI runs the same four, the Go and Python tests only when their files changed.
- **Known vulnerabilities:** `mise run scan-go` runs `govulncheck` on each Go module, and fails when its code calls a vulnerable function. `mise run scan-images` scans the images under `images/`. No hook runs either: CI does, each day and on a pull request that changes what they scan. `mise run scan-cluster-images` scans the container images the clusters run, and fails when a newer image clears a critical finding. CI runs it each day, never on a pull request.
- **CodeQL:** the `codeql-go`, `codeql-actions` and `codeql-python` workflows analyse the Go code, the workflows and the Python files into code scanning, on a pull request that changes them and weekly. A finding shows in code scanning and on the pull request; it fails no check.

## Branches

`main` and the release branches, `release/vX.Y`, are the long-lived branches ([release branches](docs/contributing/release-flow.md#7-release-branches)). Work happens on a short-lived branch named after the change, a cherry-pick for a release branch included:

```text
<type>/<summary>
```

- **The type** is one of the commit types below.
- **The summary** is a few lowercase words joined by `-`.
- **`renovate/`** is Renovate's prefix: don't use it for your own branches.

For example:

```text
docs/cli-reference
```

## Commits and pull requests

Commit messages and pull request titles follow [Conventional Commits](https://www.conventionalcommits.org/):

```text
<type>(<scope>): <summary>
```

- **The scope is optional.**
- **Types:** `feat`, `fix`, `docs`, `test`, `refactor`, `ci`, `build`, `chore`.
- **A breaking change** has `!` before the colon and a `BREAKING CHANGE:` footer.

For example:

```text
docs(cli): give every command an example
```

The pull request description serves two readers and becomes the body of the squash commit. Its first lines are the commit's point for `git log`. The sections below carry what review needs: runs, results and comparisons. All of it lands in history, so leave out secrets and links to private sessions.

The first lines hold:

- **What changed and why,** in plain text.
- **`Adopter impact:`** says whether an adopter must act or sees different behaviour. A change an adopter must act on, or that behaves differently for them, also has its note file in `docs/releases/unreleased/` ([release notes](#release-notes)).
- **`Proven live:`** gives the live run that proved the change and its result, or `no` with the reason ([live proofs](docs/contributing/live-proofs.md)).
- **`Closes #<n>`** names the issue the change finishes.
- **Below them,** `## Checks and runs` lists the commands run and their results, and `## Before and after` holds comparisons, output or screenshots. Delete a section with nothing in it.
- **A backport** is the `backport/vX.Y` label on the pull request ([release flow](docs/contributing/release-flow.md#8-backporting-a-fix)), not a line in the description.
- **`DO NOT MERGE` is the maintainer's hold.** The maintainer puts the label on a pull request they are holding, whatever its checks and reviews say, and removes it. Unfinished work is a draft. No check enforces it: do not turn on auto-merge for a pull request that carries it.

### Release notes

Release notes are for adopters only: people who run hosts and clusters with the platform. A note says what an adopter must know or do to take the release. Nothing about developing autark8s goes in one: tests, CI, refactors, contributor docs, the dev platform, or a fix to something never released.

- **A note is one YAML file** in `docs/releases/unreleased/`, added in the change that needs it. Its name is free text ending in `.yaml`, with no pull request number.
- **It has a heading, an area and a title,** and an action line for a breaking change. The area is `cli`, `host` or `cluster`, never `ci`, `docs`, `dev-platform` or `adi`; a sponsor's thanks under `Notes` uses `general`.
- **A change to one of ADI's parts** puts its note in that part's own folder, `docs/releases/adi/bridge/unreleased/` or `docs/releases/adi/drivers/<driver>/unreleased/`, with no area ([ADI's releases](docs/contributing/release-flow.md#9-adis-releases)).
- **The release flow** has the file's fields, an example and how a release collects the files: [the notes](docs/contributing/release-flow.md#2-the-notes-and-scriptsprepare-release). The `release-notes` check refuses a file that would not render.
- **Adopters read the notes** on the GitHub release.

## How work is planned

Each question has one home:

| Question                                                      | Where                                                                     |
| ------------------------------------------------------------- | ------------------------------------------------------------------------- |
| Why: the outcomes autark8s works toward, and each item's aim  | [autark8s.org/vision](https://autark8s.org/vision/)                       |
| How: the design of a piece of work before it is built         | `design/plans/<name>/`, one folder per plan                               |
| What and when: what is planned, in which order, and its state | [the Autark8s Roadmap project](https://github.com/users/a-h-i/projects/2) |

- **A milestone** is an outcome, such as `M2 · Try it on a workstation`, not a version. The vision page says what it means and which items it needs. The GitHub milestone of the same name holds the issues that reach it: closing it marks it shipped on the vision page.
- **An item** on the vision page is an issue. Its sub-issues are the steps, each filed under the milestone it serves.
- **The project's fields:** `Status` moves Idea, Shaping, Ready, In progress, In review, Done. `Initiative` groups the items under the vision page's four initiatives.
- **Shipped** on the vision page comes from the issue: an item has shipped when its issue is closed as completed. Close a dropped one as not planned.
- **A plan's README** links the issue that tracks it.

### The line

Work runs as a line, as [Politeia Katachi](https://github.com/a-h-i/claude-plugins/blob/main/design/manifesto.md) describes it. Each station moves the item's `Status`.

A piece of work is in one of three states, and a message about it claims no more than its state:

- **Verified:** its checks are green and its live proof ran.
- **Accepted:** it is merged, with the maintainer's approval unless it is minor (step 6).
- **Validated:** the outcome it was built for has been seen.

1. **Discover:** what is wanted and why is settled with the maintainer. `Status` is Shaping. It ends in the plan's `outline.md`, which says how we will know it worked, or in a line in `design/not-doing.md`.
2. **Plan:** the goals, the architecture and the choices that are costly to reverse go in `design.md`, on about a page, and the decisions in `decisions.md`. The maintainer's approval makes it Ready.
3. **Specify:** just before an iteration is built, its behaviour is written as scenarios (given, when, then), by someone who will not build it. The maintainer approves them. Their tests are not the builder's to change.
4. **Build:** each iteration is one pull request, opened as a draft, with the live proof the iteration names ([live proofs](docs/contributing/live-proofs.md)). In progress, then In review. It ends verified.
5. **Review:** one loop for every finding, whoever raised it.
   - A missing live proof is a finding.
   - Whoever built it answers each finding. A reply that says fixed names the check and its result at that commit.
   - A finding that changes a decision reopens that decision before the work goes on.
6. **Accept:** the maintainer sees what the iteration does, what failed and what was not checked, and approves it. A minor one, after which nothing an adopter runs or relies on behaves differently, can merge without that, unless it changes these rules or what enforces them: `CONTRIBUTING.md`, `AGENTS.md`, `SECURITY.md`, `.github/`, `.agents/`, `.claude/`, `mise.toml`, the hooks, and what a release signs or publishes. The pull request sorts what it built: how a part works and why goes into its `design/` page, what changes for an adopter into `docs/`, lasting facts into `design/research/`; the rest is dropped. It then removes its part of the plan. The last one turns open questions into issues and rejected ideas into `design/not-doing.md`. The issue closes as completed: Done.
7. **Validate:** after the release, someone looks at what the outline said would show it worked. Until then the plan's `README.md` stays, with what is waiting to be seen. An outcome that did not happen goes back to Discover.
8. **Improve:** what cost attention twice is built in at the highest place that can hold it: a check, a hook, then a page.

**Anyone stops the line.** Whoever finds the plan wrong, a check that cannot be passed honestly, or a risk nobody named, stops and says so. A check is never weakened to get past it.

**Spikes** answer a question the plan needs. Each result goes in the plan's `findings.md`, with its source. A plan's `work/` folder holds ledgers, reports and review lists, and is not committed.

### Issues

Through the web UI, an issue starts from one of three forms:

- **Report a problem:** something does not work as the docs say.
- **Suggest an improvement:** a run needed something the docs or tools did not have.
- **Propose a roadmap item:** an outcome to work toward. The maintainers settle its milestone and project fields.

Maintainers file with `gh issue create --body-file`, and the forms do not bind them. The body has one of two shapes:

- **A problem** has four sections and states the problem only, not a solution:
  - `What happens today`, with `file:line`
  - `Why it matters`
  - `What must keep holding`
  - `Open questions`
- **A roadmap item** is shaped like [#133](https://github.com/a-h-i/autark8s/issues/133): a sentence for the outcome, then `Why`, `Initiative` and `Design`, then the decisions.

### Area labels

Every issue carries an `area/` label for the part of the repository it touches. A pull request may carry one too.

| Label               | Covers                                        |
| ------------------- | --------------------------------------------- |
| `area/dev-platform` | `dev-platform/`                               |
| `area/adi`          | `adi/`: the ADI schema, SDK and DNS drivers   |
| `area/cli`          | `cli/`                                        |
| `area/host`         | The Ansible host collection and host installs |
| `area/cluster`      | `tofu/modules/` and `kubernetes/`             |
| `area/docs`         | `docs/`, `design/` and the website            |
| `area/ci`           | Workflows, checks, hooks and the release flow |

- **One area per issue,** or two when the work spans two parts.
- **A kind label sits beside it:** `bug`, `enhancement` or `security`.
- **The title names no part.** The label does that.
- **The list is closed.** A new area is added here when the repository gains a new top-level part.

## Guides

| Guide                                                                                            | For                                                                |
| ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------ |
| [docs/contributing/layout.md](docs/contributing/layout.md)                                       | Where a file goes                                                  |
| [docs/contributing/testing.md](docs/contributing/testing.md)                                     | How the platform is tested, and what the tests can't prove         |
| [docs/contributing/live-proofs.md](docs/contributing/live-proofs.md)                             | Proving a change live, and sharing the test rig                    |
| [docs/contributing/dev-platform-tests.md](docs/contributing/dev-platform-tests.md)               | Using the dev platform for a test or a proof                       |
| [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md)               | Writing a test or a check                                          |
| [docs/contributing/documentation-guide.md](docs/contributing/documentation-guide.md)             | Where a documentation page goes, and which pages the website shows |
| [docs/contributing/runbook-writing-guide.md](docs/contributing/runbook-writing-guide.md)         | Writing a runbook, a procedure or a troubleshooting page           |
| [docs/contributing/dashboard-writing-guide.md](docs/contributing/dashboard-writing-guide.md)     | Writing a dashboard                                                |
| [docs/contributing/release-flow.md](docs/contributing/release-flow.md)                           | How a tag becomes a release                                        |
| [docs/contributing/cut-a-release.md](docs/contributing/cut-a-release.md)                         | Cutting a release, step by step                                    |
| [docs/contributing/dev-platform-release-flow.md](docs/contributing/dev-platform-release-flow.md) | Releasing the dev platform's package                               |
