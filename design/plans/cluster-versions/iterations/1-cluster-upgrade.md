# Iteration 1: builder's plan

Working notes of the build. What done means: [the scenarios](1-cluster-upgrade-scenarios.md).

## Files

- `cli/internal/upgrade/`: runs `talosctl upgrade-k8s`, reads its steps, limits each, kills it on every way out, lists what is done. Its recording of `talosctl`'s output is `testdata/talosctl-upgrade-k8s.yaml`.
- `cli/autark8s/cmd/cluster/upgrade.go`: the command. Dry run, refusal of unreadable output, question, upgrade, last line.
- `tofu/modules/talos-cluster/main.tf`: `ignore_changes = [kubernetes_version]`.
- `docs/procedures/upgrade-kubernetes.md`, two release notes, the CLI reference.
- `tests/e2e/upgrade.sh`, the `upgrade` stage in `tests/e2e/run`, its section in `dev-platform-tests.md`.

## Steps

1. Draft pull request.
2. The command and its Go tests.
3. `ignore_changes`, the page, the notes.
4. The stage.
5. Live: the stage on three control planes, the run by hand on one.
6. The recording from the live run, the design pages.

## What could bite

- `talosctl` outliving the command: Ctrl-C, SIGTERM, SIGHUP, a closed pipe, a `talosctl` that ignores SIGTERM. Each but the last is a signal; the pipe must not kill the command first.
- A step already done prints `starting update` and `successfully updated` with no version line.
- kube-proxy never says it is done.
- `talosctl` prints its error on stderr and its steps on stdout.

## Choices the design left open

- The Talos certificate lasts 12 hours: it is used for the whole run and lives in the private runtime folder.
- A stopped `talosctl` gets SIGTERM, then SIGKILL after 5 seconds.
