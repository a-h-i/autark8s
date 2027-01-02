# mise

How the repo pins the tools it runs, and why with [mise](https://mise.jdx.dev/): OpenTofu, `talosctl`, `kubectl`, Flux, SOPS, Ansible and the rest, on every workstation and in CI.

## 1. The rules

The CLI carries the versions of the tools it runs, in one file built into it: [mise/autark8s.toml](../cli/internal/project/starter/mise/autark8s.toml).

- **In a project the file is `.mise/autark8s.toml`,** which the project's `mise.toml` includes. `autark8s init` writes both, and `autark8s update` writes the file whole at each release, so a project on a release runs the tools the release was tested with.
- **A project's own `mise.toml` wins.** A tool pinned in its `[tools]` replaces the release's definition of that tool, whole. `autark8s update` leaves such a pin and names it at each update. The project's own tools go there too.
- **Its `[env]` holds one value,** `PYTHONWARNINGS`, which leaves out the one warning ansible-core causes at every start, whatever the project holds. The person's environment and the project's own `[env]` win. It goes when the pinned ansible-core no longer causes the warning.
- **A file of its own, not pins written into `mise.toml`:** the update overwrites one file instead of editing the project's, a tool a release drops leaves with it, and a project can hold one tool back, as [upgrading Talos](../docs/procedures/upgrade-talos.md) needs.
- **An explicit `include`, not one of mise's `conf.d` folders:** mise writes a second `mise.lock` beside a `conf.d` file, and one lock for an include.
- **The exception is `.mise/conf.d/autark8s-completion.toml`,** which declares the [shell completion](the-project-model.md#the-shell-completes-a-projects-names): mise rejects `settings` and `completions` in an included file, and this one pins no tool, so no second lock is written.
- **A clean install needs** `.mise/autark8s.toml`, `mise.lock` and the dependency files it references under `.mise/locks/`, all tracked.

This repository's [mise.toml](../mise.toml) pins the same tools at the same versions, beside those only its contributors run, and so does the Forgejo fixture. The `tool-pins` check holds the three alike, except that this repository's `mise.toml` may ask for a later `min_version`, and Renovate moves a shared tool in all of them in one pull request. The images that build with Go get it from [images/go/](../images/go/mise.toml), which pins Go alone: `tool-pins` holds its version and checksums to this repository's, and fails on any call of mise in a file under `images/` but `mise trust`, and `mise install --locked` and `mise where` on a tool `images/go/mise.toml` declares. A build does not always fail by itself: mise installs some core tools, such as Rust, without a lock entry. The check also holds each Ansible collection's URL (`name`), commit (`version`) and version comment (`# <version>`) alike in the starter, this repository and both fixtures (`forgejo` and `small`). Renovate updates those four files and `examples/reference/ansible/requirements.yml`, matching that format.

For a development project, build the CLI on PATH, run `mise run collection-build` in the checkout and pass its root to `autark8s init --checkout <root> <project>`. The generated project follows that checkout for tooling, the host collection and Kubernetes resources.

| Rule                                                   | Enforced by                                                                                               |
| ------------------------------------------------------ | --------------------------------------------------------------------------------------------------------- |
| Everyone runs the same version of every tool           | `mise install --locked`, which fails rather than resolve a version `mise.lock` doesn't have               |
| CI installs the same way                               | `install_args: --locked` in [.github/workflows/check.yaml](../.github/workflows/check.yaml)               |
| A download is the file that was pinned                 | `mise.lock`, which holds each tool's download URL and checksum for every platform in `lockfile_platforms` |
| This repository's `mise.toml` has no top-level `[env]` | `check:mise-env`: no cache notices a change to `[env]`, so stored results would be replayed               |

## 2. Why mise

- **Every tool the repo needs is in its registry,** or reachable by naming its backend: `aqua:` for a tool in the aqua registry, `pipx:` for a Python tool, `github:` for a release's asset.
- **It verifies what it downloads:** by checksum, and by signature or build attestation where a tool publishes one ([aqua backend](https://mise.jdx.dev/dev-tools/backends/aqua.html)).
- **The lock file pins what was resolved,** so a version means one file, on every machine ([mise.lock](https://mise.jdx.dev/dev-tools/mise-lock.html)).
- **It runs the repo's tasks and installs its hook,** so one tool gives a new machine everything: `mise run check`, `mise run test`, `mise run format`, `mise run diagrams`, and the pre-push hook on entering the repo ([testing.md](../docs/contributing/testing.md)).
- **Rejected:** the CLI installing its tools itself, which rebuilds what mise does, or only checking the versions it finds, which gives up `mise.lock`.

## 3. Working with it

- **Changing a version:** edit it in [mise.toml](../mise.toml), run `mise lock`, and commit `mise.toml`, `mise.lock` and what changed under `.mise/locks/`. Go is pinned in [images/go/mise.toml](../images/go/mise.toml) too: edit it there, run `mise -C images/go lock`, and commit both `images/go/mise.toml` and `images/go/mise.lock`. A tool projects run is changed in the CLI's `mise/autark8s.toml` and in the Forgejo fixture and its lock too. Renovate opens the same change as a pull request.
- **A new project runs `mise install` before and after `mise lock`.** The lock resolves `ansible-core` with `uv`, which has to be installed first. It then moves `ansible-core` and `prettier` to a folder named after the hash of what it locked, so they are missing until the second install. Seen with mise 2026.12.12.
- **In a shell without `mise activate`,** run a tool as `mise exec -- <tool>`.
- **The lock covers six platforms:** Linux and macOS, on x86-64 and ARM, and Linux with musl.
- **mise's own version is pinned where it is installed for you:** in the workflows and the container images under `images/`. `images/shell-test-host/Containerfile` tracks the starter's `min_version` instead of moving with Renovate (`renovate.json`), and `completion-container` fails if they differ.
- **A worktree goes beside the checkout, not inside it.** Inside, mise also reads the outer checkout's config: that adds its tasks, and a pass stored in one checkout isn't replayed in the other. `min_version` in [mise.toml](../mise.toml) refuses a mise that finds no sources there and passes a task without running it.

## 4. What it costs

- **One tool to install by hand first** ([quickstart.md](../docs/quickstart.md#1-start-a-project)).
- **A tool outside the registry needs its entry spelled out,** as `lokitool` has in `mise.toml`: the release it comes from and the asset for each platform.
