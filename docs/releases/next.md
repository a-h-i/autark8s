## Fixed

- `autark8s init` without `--tools` pins the release of the CLI that runs it. The released binary took its own version for a folder name, so the new project's `mise.toml` included a `0.0.1/mise.toml` that does not exist and its `AGENTS.md` linked pages that answer 404. In a project made that way, set the tools' release in `mise.toml` by hand, or make the project again.
- A project whose tools are a folder links the website's `docs/latest/` in its `AGENTS.md`, where it linked `docs/dev/`, which does not exist.
