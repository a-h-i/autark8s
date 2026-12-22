Status: approved 2026-12-22

# Inspect the last Hetzner rescue activation (#945, 7d)

Run `autark8s hetzner host rescue <ip|name> --last`. This is a historical
record. It establishes neither the running system nor SSH trust.

1. Given a unique IPv4 before host creation or a matching project name and no admin keys, when I run the command even in a terminal, then it reads the server list followed by that server’s last rescue once. It shows the last activation’s server number, IPv4, OS, reported boot time without inventing a timezone, and algorithm-labelled OpenSSH SHA256 host fingerprints.
2. Given missing host keys or boot time, when I inspect the record, then the missing evidence is marked unavailable and the other evidence remains visible.
3. Given any of `--reset`, `--off` or `--apply`, when I add `--last`, then the command rejects the combination before contacting Robot.
4. Given a stale or conflicting project identity, a Robot label alone or an ambiguous address, when I request history by name or IP, then the same checks as [rescue](7d-hetzner-rescue-scenarios.md) prevent the history lookup.
5. Given a mismatched or missing server number or IPv4, an unreadable reply or a failed lookup, when I request history, then the command fails with a reason and shows no fingerprints.
6. Given provider data containing passwords, admin keys or terminal controls, when the command reports success or failure, then neither stream exposes those values, raw replies or controls.
7. Given confirmed activation and an accepted hardware reset, when the command finishes, then it suggests the matching `--last` command without fetching history. All four reset safeguards still apply.

## Acceptance

Review identity, disclosure and reset cases individually. Check the exact
Robot requests, both output streams and unchanged project and trust files.
History never prompts, polls, writes or uses SSH. Synthetic records reproduce
the observed nested host key format. Fixtures cannot prove when Robot updates
history or which system is running.
