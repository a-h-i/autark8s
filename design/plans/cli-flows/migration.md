# Finishing the CLI migration

The [iteration table](README.md) tracks merged work and open reviews.

[CLI flows](design.md) iterations 6, 7 and 9 cover the remaining scripts and packaging. This sequence leaves host and project sync (#443) on its own track. Each change includes its callers, behaviour tests, documentation and breaking release notes.

## 1. Retire the remaining scripts

The CLI now manages the macOS RAM disk ([#862](https://github.com/a-h-i/autark8s/pull/862)). The [Robot migration](design.md#7-hetzner-442) finished with [#954](https://github.com/a-h-i/autark8s/pull/954). `host verify` was removed without a replacement. `host pull` writes hardware changes. See the [vSwitch migration and recovery guide](../../../docs/procedures/hetzner-vswitch.md) for import, sync and cancellation.

Both prerequisites have merged.

- **[Hetzner auction](auction.md).** The Go commands and recorded replay have merged. The Python watcher retires with the archive.
- **[Ansible inventory](https://github.com/a-h-i/autark8s/pull/972).** [Iteration 9a](iterations/9a-ansible-inventory-scenarios.md) replaces `lib/inventory` with Go. Repository scripts keep the shared helpers and independent network comparator. Verify effective host variables, group membership, network agreement and SOPS handling with the pinned Ansible version. Exercise a host command without the archive.

## 2. Prepare the dependency move and prove Renovate coverage

Use [the agreed include](design.md#where-the-tools-come-from). Inventory each pin against CLI calls, embedded checks, project tasks and transitive installation needs. Start with the 23 current entries. Record a reason for each removal or move to the repository's own tools.

- Switch the root and Forgejo includes, build image contexts and ignore files, dev platform, hooks, release builder and cosign version stamp together. Keep historical release references valid.
- Check the pinned Renovate version in `scripts/outdated` with local extraction before and after the move. Ensure the mise manager discovers `cli/internal/project/starter/mise/autark8s.toml` explicitly. Compare **every retained pin** with extracted package name, datasource and version, including pipx, aqua and GitHub entries. Resolve skipped or unsupported entries before merging.
- Change the post-upgrade file match in `renovate.json`. Preserve existing grouping and approval rules. Exercise a sample upgrade locally, including the lock commands and file filters. Check both root and Forgejo locks, any affected Python locks and a second clean lock run.

## 3. Switch new and existing projects together

Ship sections 2 and 3 in one PR so the include, updater, Renovate, Python watcher removal and release builder switch together.

- **New projects ([#791](https://github.com/a-h-i/autark8s/issues/791), [#764](https://github.com/a-h-i/autark8s/issues/764)).** Remove public `--tools`. Pin the running release's CLI, include, host collection and documentation. Require a dev-only `--checkout` taking a repository root. Resolve paths from the invocation directory, validate the checkout and generate paths relative to the project. Test absolute and relative input, a separate destination, missing files, fixture and dev platform use. Run mise against the generated project.
- **Upgrades ([#444](https://github.com/a-h-i/autark8s/issues/444)).** Recognise both include paths. The v0.2.0 step rewrites the release include and removes the obsolete archive alias, version and settings while preserving adopter overrides. Keep `--to`, folder refusal and mixed-pin checks. Verify archives for releases that publish them. Keep CLI, module and Kubernetes verification intact.
- **Packaging.** Remove the Python watcher, its callers and script tests in the same change that removes archive production, signing, publication and installation. Keep the Go replay tests and tagged sample and userscript links working. Refresh generated documentation and release checks. Update the reference example when the new tag is available.

## Release proof

The v0.1.0, v0.1.1 and v0.1.2 updaters hand off to the target CLI before tools verification (`cli/internal/update/update.go`, lines 101–111 at these tags). Exercise that handoff from all three versions, including an interrupted upgrade and resume. Compare with a fresh project. Run locked installation, Ansible dependency installation and `autark8s check` without the old archive. Confirm a subsequent update still moves the include and CLI together.
