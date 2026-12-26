Status: approved 2026-12-22

# Reset a Hetzner host without changing its next boot (#945, 7d)

Run `autark8s hetzner host reset <ip|name> [--apply]`. No admin keys are
required. Never use SSH, unlock a host, edit the project or trust files,
or change Robot boot configuration.

## Critical scenarios

1. Given a unique IPv4 before host creation or a matching project host by name or address, when I preview even in a terminal, then I see the server number, IPv4, known name, pending boot state and a warning that a hardware reset interrupts workloads. No prompt or write follows. No pending Robot override does not establish that the disks can boot.
2. Given an unresolved or ambiguous target, conflicting project records or a stale number or address, when I request a reset, then the [rescue identity checks](7d-hetzner-rescue-scenarios.md) refuse it even by direct IP. A Robot label alone cannot select a server.
3. Given a clear preview, when I apply and Robot now reports pending rescue or installation, then I see the pending mode and the reset is refused. Nothing cancels it. There is no override.
4. Given a failed or ambiguous boot lookup, missing rescue, or an available mode without matching server number, IPv4 and explicit active state, when I apply, then the command fails with a reason before reset. A null optional installation mode is unavailable.
5. Given fresh clear boot state, when I apply, then Robot receives exactly one hardware reset after the server and boot reads. I see acceptance and that boot is unverified. No rescue history hint or automatic follow-up follows.
6. Given a rejected, lost or inconsistent reset reply, when I apply, then I can distinguish refusal from a reset that may still happen. No replay or rollback follows. A success must confirm hardware reset and IPv4, and match the number if supplied.
7. Given passwords or unsafe provider text, when a read or reset succeeds or fails, then neither output stream exposes credentials, raw replies or terminal controls.

## Acceptance

Inspect the ordered fixture requests and unchanged project and trust files.
Only the lead can demonstrate a real reset. Fixtures cannot prove disk boot,
unlock or that boot settings stay unchanged between the read and reset.
