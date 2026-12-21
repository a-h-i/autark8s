Status: approved 2026-12-21

# Add a Hetzner host and name it in Robot (#442)

## Host creation

1. Given a new name and a unique Robot server at the supplied IPv4, when I run `autark8s host add <name> --address <ip> --hetzner --read-hardware`, then the host file gets Robot's server number as `provider_id`, its datacenter region (for example `fsn1.hetzner`) and hardware from SSH. The normal encrypted passphrase and starter defaults apply. Robot stays unchanged.
2. Given an existing host name, duplicate address or server ID, missing or ambiguous Robot match, or conflicting `--region`, when I add the host, then I see the reason before SSH or project writes.
3. Given an unknown or changed host key or failed hardware read, when I add with both flags, then a fresh SSH connection fails without enrolling a key or writing project files. Use the operator's configured known hosts, including for rescue systems.
4. Given a project without Robot credentials, when I use ordinary `host add` or `host pull`, then no Robot lookup is required. The Hetzner flag supplies metadata only. Without `--read-hardware` the existing manual CPU and memory inputs apply.

## Robot display names

5. Given mismatched, correct and unrelated servers, when I run `autark8s hetzner host name`, then I see the proposed changes with server number, address, old and new names. Even in a terminal this is preview only. No project edits or SSH are needed.
6. Given a recorded provider ID and address, when they disagree or the target is ambiguous, then the command reports the conflict before any rename. Only Hetzner hosts qualify. Without an ID require a unique address match. Report and skip missing servers.
7. Given a valid plan, when I run `autark8s hetzner host name --apply`, then only mismatched servers get their project host name. A repeat makes no changes. On provider failure, stop and identify completed and failed renames without disclosing credentials.
8. Given an otherwise matching cancelled server, then `host add --hetzner` works with or without `--read-hardware`. Naming previews without writing, applies only mismatches and makes no changes on retry.

## Migration and proof

Remove Robot's `host probe` and `host name` script entries. Document the loss of draft output and forced metadata refresh. Keep `host pull` hardware-only. Use isolated projects with fixture keys, a local Robot service and recorded SSH. Check preview, conflicts, failed writes and retry. A live provider rename requires separate permission for a disposable target.
