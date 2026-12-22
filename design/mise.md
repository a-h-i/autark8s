# mise

How the repo pins the tools it runs, and why with [mise](https://mise.jdx.dev/): OpenTofu, `talosctl`, `kubectl`, Flux, SOPS, Ansible and the rest, on every workstation and in CI.

## 1. The rules

The CLI owns the versions of the tools it runs. They are in one file, [mise.toml.tmpl](../cli/internal/project/starter/mise.toml.tmpl), built into the CLI: `autark8s init` writes it as the project's `mise.toml`, and `autark8s update` sets the same pins in a project that has one. The release's versions win over a project's own, so every project on a release runs the tools the release was tested with. A project adds its own tools beside them. A clean install needs `mise.lock` and the dependency files it references under `.mise/locks/`.

This repository's [mise.toml](../mise.toml) pins the same tools at the same versions, beside those only its contributors run, and so does the Forgejo fixture. The `tool-pins` check holds the three alike, and Renovate moves a shared tool in all of them in one pull request. The template is a TOML file as it stands, with its conditions behind `#`, so Renovate reads it as any `mise.toml`.

For a development project, build the CLI on PATH, run `mise run collection-build` in the checkout and pass its root to `autark8s init --checkout <root> <project>`. The generated project follows that checkout for tooling, the host collection and Kubernetes resources.

| Rule                                         | Enforced by                                                                                               |
| -------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| Everyone runs the same version of every tool | `mise install --locked`, which fails rather than resolve a version `mise.lock` doesn't have               |
| CI installs the same way                     | `install_args: --locked` in [.github/workflows/check.yaml](../.github/workflows/check.yaml)               |
| A download is the file that was pinned       | `mise.lock`, which holds each tool's download URL and checksum for every platform in `lockfile_platforms` |

## 2. Why mise

- **Every tool the repo needs is in its registry,** or reachable by naming its backend: `aqua:` for a tool in the aqua registry, `pipx:` for a Python tool, `github:` for a release's asset.
- **It verifies what it downloads:** by checksum, and by signature or build attestation where a tool publishes one ([aqua backend](https://mise.jdx.dev/dev-tools/backends/aqua.html)).
- **The lock file pins what was resolved,** so a version means one file, on every machine ([mise.lock](https://mise.jdx.dev/dev-tools/mise-lock.html)).
- **It runs the repo's tasks and installs its hook,** so one tool gives a new machine everything: `mise run check`, `mise run test`, `mise run format`, `mise run diagrams`, and the pre-push hook on entering the repo ([testing.md](../docs/contributing/testing.md)).

## 3. Working with it

- **A version is changed in two files:** edit it in [mise.toml](../mise.toml), run `mise lock`, and commit both. A tool projects run is changed in the template and in the Forgejo fixture and its lock too. Renovate opens the same change as a pull request.
- **In a shell without `mise activate`,** run a tool as `mise exec -- <tool>`.
- **The lock covers six platforms:** Linux and macOS, on x86-64 and ARM, and Linux with musl.
- **mise's own version is pinned where it is installed for you:** in the workflows.

## 4. What it costs

- **One tool to install by hand first** ([quickstart.md](../docs/quickstart.md#1-start-a-project)).
- **A tool outside the registry needs its entry spelled out,** as `lokitool` has in `mise.toml`: the release it comes from and the asset for each platform.
