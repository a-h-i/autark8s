Status: approved 2026-12-21

# Boot a Hetzner server into rescue (#442, 7d)

Run `autark8s hetzner host rescue <ip|name> [--reset | --off] [--apply]`
in a project. No path uses SSH, changes host trust or writes to the project.
Failures exit nonzero and explain what failed, what succeeded and what remains
uncertain. Never retry a write or roll back automatically.

## Critical scenarios — review individually

1. Given a unique Robot IPv4 with no project host, or a project host named by its name or IPv4, when I omit `--apply`, even in a terminal, then I see the server number, IPv4 and known name. I see Linux rescue at next boot, cancellation with `--off`, or an immediate hardware reset stopping all workloads with `--reset`. Nothing prompts or writes. A cancelled server still available in Robot remains eligible.
2. Given conflicting flags `--reset --off` or the old `--confirm`, when I invoke the command even with `--apply`, then it rejects the usage without changes.
3. Given a Robot label alone, an unknown or ambiguous target, conflicting project records, a stale Hetzner ID or a changed address, when I preview or apply any mode, then it refuses before writing. Even a direct IP must agree with the recorded server number and address. Without an ID require a unique IPv4 match.
4. Given the [7c admin key rules](7c-hetzner-keys-scenarios.md), when I preview or apply activation with no usable keys, a duplicate or any invalid configured key, then it identifies the problem before contacting Robot. Admins without a key are skipped.
5. Given a missing fingerprint, even with a matching label, when I preview or apply activation, then it stops and points to `autark8s hetzner keys --apply`. A denied, malformed or incomplete Robot inventory stops the command with the lookup error. Neither case uploads keys or changes boot state.
6. Given two admin keys under different labels in Robot and an unrelated Robot key, when I use `--apply` alone, then the only write enables Linux rescue for the selected server’s next boot with exactly the two admin fingerprints. The server keeps running.
7. Given pending rescue and no admin keys, when I use `--off --apply`, then it cancels only that server’s pending rescue without looking up keys or rebooting. A lost reply leaves cancellation uncertain.
8. Given `--reset --apply`, when Robot confirms the selected number, IPv4, active Linux rescue and exact admin key set in any order, then and only then it requests one hardware reset of that server. On acceptance it reports the request accepted and boot unverified.
9. Given the same request, when activation is rejected, lost or fails any check in 8, including missing or extra keys, then no reset follows. I can distinguish rejection from possible activation and see when to check Robot before acting.
10. Given confirmed activation, when Robot rejects the reset or the reply is lost, then I see activation succeeded and reset failed or may have happened. No second reset or cancellation follows.
11. Given a reply containing rescue host keys and a password, when activation succeeds, then I can compare the returned host keys independently, including after a reset failure. Neither stream prints credentials, passwords, raw responses or untrusted terminal controls, even on errors.

## Script transition

12. Given the installed tools, when I inspect script help and try `autark8s-robot host rescue` with a valid target, then rescue is absent and the invocation fails without writes. Existing vSwitch commands remain available.

## Approved reset safeguard

Require all four checks in 8. The [Robot web service reference](https://robot.hetzner.com/doc/webservice/en.html)
accepts fingerprints for activation but shows only an empty `authorized_key`
array in the example. A valid activation could therefore leave reset blocked.
Trusting activation success alone risks stopping workloads without verified
admin access.

## Acceptance and live proof gaps

At acceptance, show CLI output, status, ordered requests to a local Robot
fixture and unchanged project and trust files, with SSH blocked. Include a
terminal preview and a lost reset reply. vSwitch migration is outside 7d.

No live proof yet. A separately authorized disposable server is needed to
check populated key and host key formats, next-boot activation and cancellation.
A separately approved hardware reset and console observation would establish
actual rescue boot. Fixtures prove only how the CLI handles Robot’s replies.
