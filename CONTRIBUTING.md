# Contributing

Everyone who takes part in autark8s follows its [Code of Conduct](CODE_OF_CONDUCT.md).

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
- **`Adopter impact:`** says whether an adopter must act or sees different behaviour. A change an adopter must act on, or that behaves differently for them, also has its note file in `docs/releases/unreleased/` ([the notes](docs/contributing/release-flow.md#2-the-notes-and-scriptsprepare-release)).
- **`Proven live:`** gives the live run that proved the change and its result, or `no` with the reason ([live proofs](docs/contributing/live-proofs.md)).
- **`Model:`** names the model family and effort that built and reviewed the change ([choosing a model](docs/contributing/choosing-a-model.md)).
- **`Closes #<n>`** names the issue the change finishes.
- **Below them,** `## Checks and runs` lists the commands run and their results, and `## Before and after` holds comparisons, output or screenshots. Delete a section with nothing in it.
- **A backport** is the `backport/vX.Y` label on the pull request ([release flow](docs/contributing/release-flow.md#8-backporting-a-fix)), not a line in the description.

A pull request in this repository opened on top of another open one's branch or stack is made a GitHub stack with it by a workflow ([`scripts/stack-pull-request`](scripts/stack-pull-request)); forks and branches joining below a stack's top are left as they are. Restack and merge it with [`gh stack`](https://github.com/github/gh-stack).

## How work runs

[The process](docs/contributing/the-process.md) says what is planned, the stations a piece of work passes, and the engineering practices.

## Issues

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

## Area labels

Every issue carries an `area/` label for the part of the repository it touches. A pull request may carry one too.

| Label               | Covers                                                                  |
| ------------------- | ----------------------------------------------------------------------- |
| `area/dev-platform` | `dev-platform/`                                                         |
| `area/adi`          | `adi/`: the ADI schema, SDK and DNS drivers                             |
| `area/cli`          | `cli/`                                                                  |
| `area/host`         | The Ansible host collection and host installs                           |
| `area/cluster`      | `tofu/modules/` and `kubernetes/`                                       |
| `area/docs`         | `docs/`, `design/` and the website                                      |
| `area/ci`           | Workflows, checks, hooks and the release flow                           |
| `area/networking`   | Cilium, the Gateway, the API proxy, vSwitches and a cluster's addresses |
| `area/talos`        | Talos: machine config, versions and the Talos API                       |
| `area/storage`      | TopoLVM, Ceph, StorageClasses and a cluster's volumes                   |

- **One area per issue,** or two when the work spans two parts.
- **A kind label sits beside it:** `bug`, `enhancement` or `security`.
- **The title names no part.** The label does that.
- **The list is closed.** A new area is added here in the change that creates its label: for a new top-level part of the repository, or for a topic that cuts across parts, as networking, Talos and storage do.

## Guides

| Guide                                                                                            | For                                                                |
| ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------ |
| [docs/contributing/workstation-setup.md](docs/contributing/workstation-setup.md)                 | Setting up a machine to work on autark8s itself                    |
| [docs/contributing/choosing-a-model.md](docs/contributing/choosing-a-model.md)                   | Choosing a model and provider for an agent or worker               |
| [docs/contributing/layout.md](docs/contributing/layout.md)                                       | Where a file goes                                                  |
| [docs/contributing/testing.md](docs/contributing/testing.md)                                     | How the platform is tested, and what the tests can't prove         |
| [docs/contributing/live-proofs.md](docs/contributing/live-proofs.md)                             | Proving a change live, and sharing the test rig                    |
| [docs/contributing/dev-platform-tests.md](docs/contributing/dev-platform-tests.md)               | Using the dev platform for a test or a proof                       |
| [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md)               | Writing a test or a check                                          |
| [docs/contributing/update-journey.md](docs/contributing/update-journey.md)                       | Proving that `update` gives a project what a new one has           |
| [docs/contributing/documentation-guide.md](docs/contributing/documentation-guide.md)             | Where a documentation page goes, and which pages the website shows |
| [docs/contributing/runbook-writing-guide.md](docs/contributing/runbook-writing-guide.md)         | Writing a runbook, a procedure or a troubleshooting page           |
| [docs/contributing/dashboard-writing-guide.md](docs/contributing/dashboard-writing-guide.md)     | Writing a dashboard                                                |
| [docs/contributing/release-flow.md](docs/contributing/release-flow.md)                           | How a tag becomes a release                                        |
| [docs/contributing/cut-a-release.md](docs/contributing/cut-a-release.md)                         | Cutting a release, step by step                                    |
| [docs/contributing/dev-platform-release-flow.md](docs/contributing/dev-platform-release-flow.md) | Releasing the dev platform's package                               |
