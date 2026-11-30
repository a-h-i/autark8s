# Recreating a server in service

- **The goal:** a server that runs clusters' VMs has a fresh system and is back in service.
- **Triggered by:** a change to the system drive's layout or encryption, a new major OS version, a broken or compromised system, hardware Hetzner replaced or added, or a new use for the server.

**Missing:** no steps are recorded for this goal. A runbook is written from a real run ([runbook-writing-guide.md](../runbook-writing-guide.md)).

What is known:

- The install itself: [install-a-server.md](../procedures/install-a-server.md). It erases the system drive and keeps the others; the setup then makes them match the host file.
- Changed hardware goes into the host file first: `scripts/robot host probe <server> --write --force`.
- Not covered: what happens to the VMs on the server before and after, and how their clusters get them back.
