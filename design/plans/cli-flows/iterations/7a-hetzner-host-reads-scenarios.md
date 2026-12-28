Status: approved 2026-12-21

# Inspect Hetzner hosts ([#442](https://github.com/a-h-i/autark8s/issues/442))

Move the two read-only host queries first. Replace their script entry points, documentation and callers together. Keep the remaining Robot operations available until each moves. Neither query changes project files or provider state.

1. Given servers and project hosts with overlapping addresses, when I run `autark8s hetzner host list`, then I see each server once. A server at a host's address is known, even if cancelled, unless the host records a provider ID that disagrees. Such a host is broken: it gets its own row, the reason is below the list, and the list goes on with the other hosts. Unmatched servers are new or cancelled. Missing Hetzner hosts are gone. LAST-PAYMENT shows the paid-through date or a dash.
2. Given an existing shared SSH connection, when I list hosts, then fresh independent probes show rescue, installed or unreachable. Cancelled and gone entries get no probe.
3. Given a named host, when I run `autark8s hetzner host status <name>`, then I see Robot status, cancellation, rescue for the next boot and the current system separately. An unavailable rescue state reads unknown. No rescue password appears.
4. Given the same host, when I add `--no-ssh`, then I see Robot information and “not checked” for the current system. No SSH connection is attempted.
5. Given a missing host or unmatched Robot identity, when I request status, then I get a nonzero exit with the reason before SSH. A recorded provider ID takes no precedence: it and the address must point to the same server, or status refuses and names both. A host without an ID is matched by its address alone.
6. Given a Robot authentication failure, when I run either query, then I get a nonzero exit with the provider error and no credentials or false gone entries.
7. Given a synthetic inventory with an absent, null or empty `server_ip`, list shows each affected server once with IP `-` and SYSTEM `not checked`, without probing it. Status still works for other IPv4 servers. A malformed nonempty address fails validation.
8. Given a provider ID selecting a server without IPv4, status reports the missing IPv4 address before rescue or SSH, even with `--no-ssh`. It never falls back to the project address.

## Evidence for acceptance

Run the built CLI with a temporary project, a local Robot fixture and an SSH recorder. Compare results with the existing script on identical data. Check requests, absence of writes, error output, secret redaction, and SSH isolation per #471. Demonstrate both commands and the refusal cases. Label fixture evidence separately from any authorised live Robot and host checks.
