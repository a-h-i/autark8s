# Git hooks and GitHub Actions

A starter project installs no git hooks and ships no CI workflow. This page covers optional hooks via `mise generate git-pre-commit` and a sample GitHub Actions workflow via `mise generate github-action` for running your project's checks and formatters.

## Pre-push checks

Generate a `pre-push` hook that runs `mise run check` (both `autark8s check` and `autark8s admin check`):

```sh
mise generate git-pre-commit --task=check --hook=pre-push --write
```

The hook checks files in the working tree, not the commits being pushed. Commit or set aside every change first: a secret that is plain text in a commit and encrypted only in the working tree passes `sops-encrypted`. Earlier commits in the same push are not checked either: if one holds a plain-text secret, take it out of the history before you push.

Drop `--write` to print the script without installing it. With `--write`, `mise` saves an executable script to `.git/hooks/pre-push` (or `core.hooksPath` when set; that folder must exist first):

```sh
#!/bin/sh
STAGED="$(git diff-index --cached --name-only -z HEAD | xargs -0)"
export STAGED
export MISE_PRE_COMMIT=1
exec mise run check
```

If a hook with that name already exists, `mise` moves it to `<hook>.old` and prints `Moving existing hook to "pre-push.old"`. Running `--write` again overwrites the previous `<hook>.old`.

- **Skip once:** `git push --no-verify`.
- **Remove:** delete `pre-push` from that folder, and rename `pre-push.old` back if you want the previous hook.
- **Non-root config:** if `mise.toml` is in a subdirectory, pass `-- -C <subdir>` after `--write`.

## Formatting on pre-commit

A starter project's `mise.toml` defines `format`, not `pre-commit`, and its tasks do not read `STAGED` or `MISE_PRE_COMMIT`.

`mise run format` runs three tasks on matching `sources`:

| Task              | Files                                                                                     | Commands                                            |
| ----------------- | ----------------------------------------------------------------------------------------- | --------------------------------------------------- |
| `format-yaml`     | `**/*.yaml`, `**/*.yml` (excludes gitignored, `ansible/**`, `*.sops.*`, `.mise/locks/**`) | `yq -i .`, then `prettier --write --log-level warn` |
| `format-json`     | `**/*.json` (excludes gitignored, `*.sops.*`, `.mise/locks/**`)                           | `prettier --write --log-level warn`                 |
| `format-markdown` | `**/*.md` (excludes gitignored)                                                           | `prettier --write --log-level warn`                 |

You have two opt-in choices:

### Run `format` directly

```sh
mise generate git-pre-commit --task=format --write
```

This writes `.git/hooks/pre-commit` with `exec mise run format`. Because `format` edits matching files in place without re-staging them and exits zero, it leaves formatted changes unstaged in your working tree and does not stop the commit from recording what you originally staged.

### Fail the commit on unstaged changes after formatting

To make the hook fail when `format` changes a tracked file, first run `mise run format` once and commit the result (it reformats some of the starter's dashboards). Then add a `pre-commit` task to `mise.toml`:

```toml
[tasks.pre-commit]
description = "Format matching files and fail if tracked files differ from the index"
depends = ["format"]
run = "git diff --exit-code"
```

Then install the hook (the default `--task` is `pre-commit`):

```sh
mise generate git-pre-commit --write
```

`git diff --exit-code` compares the working tree against the index:

- It catches formatting changes `format` just wrote and any other unstaged edits to tracked files.
- It does not re-stage changes for you; review `git diff`, stage the files you want, and commit again.
- `format` also rewrites untracked files, but they do not fail the commit.
- Skip once with `git commit --no-verify`. Remove by deleting `pre-commit` from the hooks folder (`.git/hooks`, or `core.hooksPath` when set).

## Sample GitHub Actions workflow

Print a workflow that runs `mise run check` with:

```sh
mise generate github-action --task=check
```

With `--write`, `mise` writes `.github/workflows/ci.yml` and replaces an existing file of that name. Generated output:

```yaml
name: ci

on:
  workflow_dispatch:
  pull_request:
  push:
    tags: ["*"]
    branches: ["main"]

concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: true

jobs:
  ci:
    runs-on: ubuntu-latest
    timeout-minutes: 10
    steps:
      - uses: actions/checkout@v7
      - uses: jdx/mise-action@v5
      - run: mise run check
```

For a cluster pinned to a `ghcr.io` release with a `verify` block, add `GITHUB_TOKEN` to the `mise run check` step so `autark8s check` does not hit GitHub's anonymous request limit (`jdx/mise-action@v5` exports `MISE_GITHUB_TOKEN`, which the CLI does not read):

```yaml
- run: mise run check
  env:
    GITHUB_TOKEN: ${{ github.token }}
```

What `mise run check` needs in CI:

- **No age key and no cluster.** `sops-encrypted` uses `yq` to verify that every `*.sops.yaml` / `*.sops.yml` file (except `.sops.yaml`) has a top-level `sops.mac` and that values SOPS should encrypt are `ENC[...]` strings without decrypting them. `autark8s admin check` inspects only the public SSH and age keys in `autark8s.yaml`.
- **Outbound network access for Flux clusters and schemas.** Each cluster on Flux is checked against the platform release digest it pins, verified with `cosign` when the entry file has a `verify` block (which also asks `api.github.com` for the commit a `ghcr.io` release tag names) and pulled once with `flux pull artifact` into `$XDG_CACHE_HOME/autark8s/kubernetes` (`~/.cache/autark8s/kubernetes` by default). The `kustomize` and `lb-pools` checks also download Kubernetes and CRD schemas from `raw.githubusercontent.com` into `.cache/kubeconform` (or `$KUBECONFORM_CACHE`).
- **Outbound network access for OpenTofu modules and providers.** `tofu-validate` runs `tofu get`, `tofu init -backend=false -input=false -lockfile=readonly` and `tofu validate` in each `tofu/clusters/*/` root, caching providers in `$TF_PLUGIN_CACHE_DIR` or `.cache/tofu-providers`. Modules are not cached: a root that takes them from `ghcr.io` fetches them on every run.
- **No network for the other checks.** `autark8s check --help` names those that need it.

The hosts a run connects to, for a firewall or a proxy. The tools take a proxy from `HTTPS_PROXY`:

| For                                 | Hosts                                                                                                       | Kept in a cache                | When it does not arrive                                                        |
| ----------------------------------- | ----------------------------------------------------------------------------------------------------------- | ------------------------------ | ------------------------------------------------------------------------------ |
| The platform's release, a signature | `api.github.com`, `ghcr.io`, `pkg-containers.githubusercontent.com`, `tuf-repo-cdn.sigstore.dev` (Sigstore) | `~/.cache/autark8s/kubernetes` | Given up on after 45 s for GitHub, 1 minute for the signature, 2 for the files |
| Kubernetes and CRD schemas          | `raw.githubusercontent.com`                                                                                 | `.cache/kubeconform`           | Given up on after 60 s in which nothing arrived                                |
| OpenTofu modules                    | `ghcr.io`, `pkg-containers.githubusercontent.com`                                                           | No                             | The same, up to 3 times                                                        |
| OpenTofu providers                  | `registry.opentofu.org`, `github.com`, `release-assets.githubusercontent.com`                               | `.cache/tofu-providers`        | Given up on after 60 s in which nothing arrived                                |

A check whose download does not arrive is `NOT RUN`, with the reason, and the command fails; the other checks finish. Check that the host in the message can be reached, or run the command again later. A slow download that keeps moving is left to finish.

- **Optional formatting check.** Starter projects have no check-only format task. To fail CI on unformatted files, run `mise run format` once and commit the result first (it reformats some of the starter's dashboards), then add a step or task that runs `mise run format` followed by `git diff --exit-code`.

Review the triggers and branch names before committing the workflow, and pin each action to a commit SHA: `@v7` and `@v5` are tags that can move.

## Where to go next

- [Setting up a workstation](../runbooks/set-up-a-workstation.md) — installing `mise` and the tools `autark8s check` runs.
- [Project settings (`autark8s.yaml`)](settings.md) — fields and keys validated by `autark8s check` and `autark8s admin check`.
- [Updating a project to a newer release](../runbooks/update-a-project.md) — keeping `.mise/autark8s.toml` and pinned tool versions current.
