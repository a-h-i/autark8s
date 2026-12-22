# Retiring a host

- **The goal:** a host holds none of your data and is out of the repo, ready to be cancelled or reused.
- **Triggered by:** a server is cancelled at its provider, or leaves every cluster.

**Missing:** no steps are recorded for this goal. A runbook is written from a real run ([runbook-writing-guide.md](../contributing/runbook-writing-guide.md)).

What is known:

- Not covered: moving or removing its VMs, wiping its drives, taking it off its vSwitches, removing its host file, host vars and the provider's name for it, and cancelling it.
- The running system can wipe the drives it doesn't run from. The drives its root is on are wiped from a rescue system, where the provider has one: at Hetzner, `autark8s hetzner host rescue <host> --reset`, check the server number and address, then run `autark8s hetzner host rescue <host> --reset --apply`. Without one, the provider's own reinstall of its image overwrites the system drive; an encrypted root's data is unreadable without its passphrase either way.
