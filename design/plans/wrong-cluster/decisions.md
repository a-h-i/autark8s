# Decisions

## Scope

### #1065 and #1061 are separate iterations

- **Decided (maintainer, 2026-12-23):** #1065 first, then #1061, after the primary work of `design/plans/control-plane-move`.

## The pages

### The lines against #1061 stay until its fix

- **Decided (maintainer, 2026-12-23):** the `export KUBECONFIG=/dev/null` lines stay until then.

### The workaround lines leave the pages with the fix

- **Decided (maintainer, 2026-12-25):** the build of iteration 3 removes the `/dev/null` lines from the ten pages and the six end-to-end stages.
- **Why:** a page then shows the one line that every other page shows. The two cases the command can't cover, Ctrl-C and an `autark8s` that is not on `PATH`, are accepted.

## The commands

### A failed command prints its usual line with `/dev/null`

- **Decided (maintainer, 2026-12-25):** a failed `cluster kubeconfig` or `cluster talosconfig` prints its usual line on stdout with `/dev/null` as the path, and a release note says so. The exit code does not change.
- **Accepted:** a script that checks only whether the output is empty would take `/dev/null` for a path.

## Proof

### One `lost3` run shows the kubeconfig request

- **Decided (maintainer, 2026-12-25):** the first fault is proven by one run of the `lost3` stage on the dev platform. That `--nodes 127.0.0.1` works is read from Talos's source, not run.
- **If the run refuses it:** the command asks each control plane in turn.
