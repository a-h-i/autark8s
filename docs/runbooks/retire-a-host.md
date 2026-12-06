# Retiring a host

- **The goal:** a host holds none of your data and is out of the repo, ready to be cancelled or reused.
- **Triggered by:** a server is cancelled at Hetzner, or leaves every cluster.

**Missing:** no steps are recorded for this goal. A runbook is written from a real run ([runbook-writing-guide.md](../contributing/runbook-writing-guide.md)).

What is known:

- Not covered: moving or removing its VMs, wiping its drives, taking it off its vSwitches, removing its host file, host vars and Robot name, and cancelling it.
- `autark8s-robot host rescue <host> --reset --confirm <host>` boots the rescue system, from which drives can be wiped.
