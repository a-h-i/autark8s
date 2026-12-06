# Recreating a host in service

- **The goal:** a host that runs clusters' VMs has a fresh system and is back in service.
- **Triggered by:** a change to the layout or encryption of the system's drive or array, a new major OS version, a broken or compromised system, hardware Hetzner replaced or added, or a new use for the host.

**Missing:** no steps are recorded for this goal. A runbook is written from a real run ([runbook-writing-guide.md](../contributing/runbook-writing-guide.md)).

What is known:

- The install itself: [install-a-host.md](../procedures/install-a-host.md). It erases every drive of the host; the setup then makes them match the host file.
- Changed hardware goes into the host file first: `autark8s-robot host probe <host> --write --force`.
- Not covered: what happens to the VMs on the host before and after, and how their clusters get them back.
