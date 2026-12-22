# Finishing the CLI migration

Status: draft

[CLI flows](design.md) iterations 6, 7 and 9 cover the remaining scripts and packaging. This sequence leaves host and project sync (#443) on its own track. Each change includes its callers, behaviour tests, documentation and breaking release notes.

## 1. Retire the remaining scripts

- **Robot hardware comparison ([#442](https://github.com/a-h-i/autark8s/issues/442)).** Retire `autark8s-robot host verify` without a replacement. Keep `autark8s host pull` as a write operation.
- **Hetzner ([#442](https://github.com/a-h-i/autark8s/issues/442)).** Replace script create with `autark8s vswitch add` followed by `autark8s hetzner vswitch sync`. Import instead of pull with `vswitch add --hetzner`. Bound sync replaces forced pull and manual server changes after topology edits. Preview sync and delete before adding `--apply`. See [migration and recovery](../../../docs/procedures/hetzner-vswitch.md). The auction watcher stays in the tools archive.
- **[Hetzner auction](auction.md).** Ship the Go commands in a dedicated iteration. Prove compatibility against a recorded auction sequence before retiring the Python watcher.
- **Ansible inventory.** Iteration 9a moves inventory generation under CLI ownership. Preserve host variables, groups and the network agreement check. Compare against fixtures and exercise a host command with no tools archive on PATH. Keep decrypted data in memory. Remove `lib.sh` after its last consumer moves.

## 2. Prepare the dependency move and prove Renovate coverage

Use [the agreed include](design.md#where-the-tools-come-from). Inventory each pin against CLI calls, embedded checks, project tasks and transitive installation needs. Start with the 23 current entries. Record a reason for each removal or move to the repository's own tools.

- Switch the root and Forgejo includes, build image contexts and ignore files, dev platform, hooks, release builder and cosign version stamp together. Keep historical release references valid.
- Check the pinned Renovate version in `scripts/outdated` with local extraction before and after the move. Ensure the mise manager discovers `mise/adopter.toml` explicitly if needed. Compare **every retained pin** with extracted package name, datasource and version, including pipx, aqua and GitHub entries. Resolve skipped or unsupported entries before merging.
- Change the post-upgrade file match in `renovate.json`. Preserve existing grouping and approval rules. Exercise a sample upgrade locally, including the lock commands and file filters. Check both root and Forgejo locks, any affected Python locks and a second clean lock run.

## 3. Switch new and existing projects together

Ship sections 2 and 3 in one PR so the include, updater, Renovate and release builder switch together.

- **New projects ([#791](https://github.com/a-h-i/autark8s/issues/791), [#764](https://github.com/a-h-i/autark8s/issues/764)).** Remove public `--tools`. Pin the running release's CLI, include, host collection and documentation. Propose a dev-only `--checkout` taking a repository root. Resolve paths from the invocation directory, validate the checkout and generate paths relative to the project. Test absolute and relative input, a separate destination, missing files, fixture and dev platform use. Run mise against the generated project.
- **Upgrades ([#444](https://github.com/a-h-i/autark8s/issues/444)).** Recognise both include paths. The v0.2.0 step rewrites the release include and removes the obsolete archive alias, version and settings while preserving adopter overrides. Keep `--to`, folder refusal and mixed-pin checks. Verify archives for releases that publish them. Keep CLI, module and Kubernetes verification intact.
- **Packaging.** Remove archive production, signing, publication and installation together. Refresh generated documentation and release checks. Update the reference example when the new tag is available.

## Release proof

The v0.1.0 and v0.1.1 updaters hand off to the target CLI before tools verification (`cli/internal/update/update.go`, lines 101–111 at both tags). Exercise that handoff from both versions, including an interrupted upgrade and resume. Compare with a fresh project. Run locked installation, Ansible dependency installation and `autark8s check` without the old archive. Confirm a subsequent update still moves the include and CLI together.
