# Retiring a host: design

Status: approved 2026-12-24

Each iteration is one pull request, readable alone. An agent that will not build an iteration writes its scenarios, and the maintainer approves them before the build.

## 1. Removing a worker, as a procedure

- **Holds:** a page in `docs/procedures/`: cordon, drain, the node out of the topology, `cluster sync`, the Node object, the check.
- **Proven:** live on the dev platform, at `main`. `cluster sync` lists each volume the plan deletes and asks (`cli/autark8s/cmd/cluster/sync.go`); no volume carries `prevent_destroy`.
- **Why first:** it is the step the reporter could not run at v0.2, and no page removes a worker today.

## 2. The host leaves `hosts`

- **Holds:** the step that takes a host out of a cluster's `hosts` once its last VM there is gone, and the last line of [move-a-control-plane.md](../../../docs/runbooks/move-a-control-plane.md), which says to keep the old host running.
- **Proven:** live: after the removal, a sync plans nothing.

## 3. The retire page

- **Holds:** `docs/runbooks/retire-a-host.md`, cut from the reporter's text. Their order and their traps stay. The cluster's side links iterations 1 and 2. The provider's side is theirs, labelled as run once at Hetzner.
- **Proven:** nothing new. What no run showed is said on the page, briefly.
- **Closes:** #184.

## 4. The `HostSilent` silence

- **Holds:** the step that silences `HostSilent` for the host before it stops.
- **Proven:** tried once by hand where the dev platform's cluster runs the monitoring part. Otherwise the step stays marked untested.
