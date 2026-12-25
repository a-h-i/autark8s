# Retiring a host: design

Status: approved 2026-12-24

Each iteration is one pull request, readable alone. An agent that will not build an iteration writes its scenarios, and the maintainer approves them before the build.

## 3. The retire page

- **Holds:** `docs/runbooks/retire-a-host.md`, cut from the reporter's text. Their order and their traps stay. The cluster's side links [remove-a-worker.md](../../../docs/procedures/remove-a-worker.md) and [take-a-host-out-of-a-cluster.md](../../../docs/procedures/take-a-host-out-of-a-cluster.md). The provider's side is theirs, labelled as run once at Hetzner.
- **Proven:** live: with the host's files gone, the checks pass and a sync plans nothing. The wipe ran once, at Hetzner, by the reporter, and the page says so.
- **Says in one line** that `HostSilent` fires when the host stops ([why no more](decisions.md#hostsilent-gets-a-line-not-a-step)).
- **Closes:** #184. It is the last iteration.
