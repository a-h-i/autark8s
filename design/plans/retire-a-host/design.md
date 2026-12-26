# Retiring a host: design

Status: approved 2026-12-24

Each iteration is one pull request, readable alone. An agent that will not build an iteration writes its scenarios, and the maintainer approves them before the build.

## 3. `autark8s host wipe`

- **Holds:** a verb and a playbook that erase every drive of a host, at any provider, and power it off. It reuses the install's observation, its guard and its jump into an installer in memory ([kexec](../../../docs/concepts/kexec.md)), and never installs anything. Where a server can't make the jump, the same command starts from a rescue system.
- **Interface:** `autark8s host wipe <host>...` shows what it would erase. `--apply` erases, and nothing else is asked.
- **Proven:** live, with the server's disks read from outside afterwards.

## 4. The retire page

- **Holds:** `docs/runbooks/retire-a-host.md`, for any provider, light to read. The cluster's side links [remove-a-worker.md](../../../docs/procedures/remove-a-worker.md) and [take-a-host-out-of-a-cluster.md](../../../docs/procedures/take-a-host-out-of-a-cluster.md), the wipe is iteration 3's command, and `HostSilent` is a note at the end ([why no more](decisions.md#hostsilent-gets-a-line-not-a-step)).
- **Proven:** live: with the host's files gone, the checks pass and a sync plans nothing.
- **Closes:** #184. It is the last iteration.
