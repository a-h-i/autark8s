# 7d · Hetzner rescue (#442)

Base `c43a9e96`. The [approved scenarios](7d-hetzner-rescue-scenarios.md)
and independent `cli/autark8s/cmd/hetzner_rescue_acceptance_test.go` cover
the new command. The independent 7c update retires the superseded script cases.

## Build order and proof

1. **Resolve and preview (1–5).** Register `rescue.go` under
   `cli/autark8s/cmd/hetzner/host/` through `host.go`. Require one target in a
   project. Reject `--reset --off` and unknown `--confirm` before reads.
   Name both conflicting flags. Document how malformed project records block
   resolution even by direct IP.
   Pass explicit flags to `cli/internal/hetzner/rescue.go`. Unlike the general
   terminal prompt in [design](../design.md), only `--apply` permits writes.
   Test both terminal and pipe with affirmative input. Show number, main IPv4,
   known project name and action before applying. Distinguish Linux next boot,
   cancellation of pending rescue and immediate hardware reset stopping all workloads.
   Never call status, SSH, project persistence or trust management.

   - Except for `--off`, run `project.AdminSSHKeys` before any Robot request.
     Skip absent keys, reject zero usable, malformed, commented or duplicate keys.
     Use `keys.go` keyList and compareKeys after server selection. Require complete
     validated inventory and every admin fingerprint regardless of label. Ignore
     unrelated valid keys. For missing keys point to `autark8s hetzner keys --apply`.
     Preserve 7c's specific empty-store handling and distinguish lookup errors.
     Never upload. Off skips all admin parsing and key requests even for broken keys.
   - Use `name.go` identities, number and matchServer plus `robot.go` inventory.
     Resolve names only from project files. For direct IPv4 inspect project
     claims too. Require one Robot main IPv4 match with positive unique number,
     including still-listed cancelled servers. Reject zero matches explicitly.
     Cross-check **both ways** against every record claiming that address or
     Hetzner number. Reject duplicate claims, non-Hetzner target/address conflicts,
     invalid Hetzner IDs, stale IDs and a matching ID at another address even
     when the requested IP has no file. Never fall back from ID disagreement.
     An absent ID permits unique IP matching. Test all modes by name and IP,
     including duplicate numbers, changed addresses, missing IPv4 and label-only input.

2. **Apply one operation at a time (6–11).** Keep the resolved number, IPv4
   and complete expected fingerprints fixed throughout. Add narrow response
   types in `cli/internal/hetzner/rescue.go`. Reuse authenticated requests in
   `robot.go`, preserving existing read, rename and key status handling.
   [Robot reference](https://robot.hetzner.com/doc/webservice/en.html), general
   status rules and Boot and Reset sections, gives 200 for success and 201 for
   creation. Use 200 for these state changes as in the fixtures. The operation
   tables enumerate errors without separately promising a success code.

   | Request after reads                                                              | Required 200 JSON evidence                                                                                                   | Documented operation errors |
   | -------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- | --------------------------- |
   | POST /boot/{number}/rescue, form `os=linux` and repeated `authorized_key[]` only | `rescue` has matching integer server_number, matching server_ip, explicit active true, os linux and exact authorized_key set | 400, 404, 500               |
   | DELETE /boot/{number}/rescue, empty body                                         | Same identity, explicit active false. Ignore array-valued os and null password                                               | 404, 500                    |
   | POST /reset/{number}, only `type=hw`                                             | `reset` has matching server_ip and type hw. Check server_number if present since the table lists it and the example omits it | 400, 404, 409, 500          |
   - Require all activation evidence even for activation alone. Compare unique
     fingerprint strings in any order with equal cardinality. Reject omissions,
     duplicates, substitutions, extras, nulls and malformed or ambiguous replies.
     Only confirmed activation plus explicit reset permits one reset. Otherwise
     leave the server running without requesting reboot. Report reset acceptance
     with boot unverified. Separate requests cannot exclude concurrent changes.
   - Robot documents fingerprints as input but shows empty authorized_key and
     host_key arrays. Bare strings and wrapped `key.fingerprint` strings with
     optional key metadata are fixture assumptions. Normalize hexadecimal
     case before comparing fingerprints and rejecting duplicates.
     Other representations instead could block every reset even after real
     activation. Never substitute submitted data, account inventory or HTTP
     success for confirmation. Report uncertainty and stop. No weaker fallback.
   - Decode host_key independently. Show SHA256: plus 43 Base64 characters verbatim regardless of pad bits or derive
     fingerprints from parseable public keys, dropping comments. Warn on absent
     or unsupported values and direct independent console comparison. Keep this
     output before reset so failure cannot hide it. Never install trust. Allow
     only validated display fields and fixed errors on both streams. Omit
     passwords, credentials, raw bodies, remote messages, terminal escapes and
     unsafe labels, paths or argument echoes. Test hostile fields and malformed JSON.
   - Preserve redirect refusal even for same-origin 307/308. Use the existing default transport and request helper. No idempotency headers. Verify exact fixture counts. No retry, rollback or probe.
   - Return nonzero on failure. Identify definitive refusal (known rejection,
     including boot unavailable) separately from possible change (lost reply,
     redirect, timeout, 5xx, unexpected status or invalid success evidence).
     Allowlist BOOT_ACTIVATION_FAILED, BOOT_DEACTIVATION_FAILED, RESET_NOT_AVAILABLE, RESET_MANUAL_ACTIVE and RESET_FAILED. Warn that 409 RESET_MANUAL_ACTIVE can still mean reboot.
     Preserve read-only unavailable semantics for status. Say reset was withheld
     after activation failure. After reset failure preserve confirmed activation
     and say whether reset was rejected or might have happened. For uncertain
     cancellation or activation tell operators to check Robot before acting.
     Test each boundary with rejection and lost reply.

3. **Retire the shell path (12).** Remove rescue usage, dispatch, handler and
   exclusive helpers from `autark8s-tools/bin/autark8s-robot`. Retain vSwitch
   and shared helpers until [migration](../migration.md) completes. Check installed
   help, rejected legacy invocation with zero requests and working vSwitch list.
   Regenerate `docs/cli/autark8s.md`, trim `docs/cli/autark8s-tools.md` and update
   `docs/concepts/rescue-system.md`, procedures `describe-a-host`, `install-a-host`,
   runbook `retire-a-host` and troubleshooting `host-boot-and-unlock`, `host-install`.
   Show preview then `autark8s hetzner host rescue <ip|name> --reset --apply`,
   downtime, uncertainty and independent verification before continuing.
   Search active docs, scripts, examples and fixtures again for legacy calls.
   Add breaking migration note in `docs/releases/unreleased/` and record the
   terminal exception in the CLI design. Leave historical scenarios intact.

## Independent acceptance evidence

In a fresh fixture project and HOME with dummy account reader, blocked SSH
and external traffic denied, exercise the built CLI through an independent
local Robot recorder. Capture exit, separate streams, PTY preview, ordered
methods, URLs and exact forms with authentication checked but never logged.
Compare full project and trust trees before and after each run, including
absence of newly created files. The Go fixture's expect helper permits variable
leading reads, so separately compare the entire history.

- Invalid usage or invalid activation admins produce no requests.
- Successful off preview reads only GET /server. Apply appends DELETE.
- Successful activation previews read GET /server then GET /key. Apply appends
  activation POST. Only confirmed reset mode appends reset POST.
- Stop at the failing request. Inject lost responses after receipt at every
  write, redirect to a second recorder and assert zero redirected requests.
  Include malformed successes, 201, 4xx and 5xx. Check no extra reads or writes.
- After handoff run focused Hetzner Go tests, CLI regression suite, Robot and
  tools-docs Bats and affected docs checks in foreground. In disposable builds
  remove each confirmation check separately, bypass IP reconciliation, enable
  terminal application, replay a write, leak a dummy password and read keys on
  off. Require each mutation to fail its corresponding proof and rerun clean.

**Proven live: no.** Local fixtures cannot establish actual populated array
formats, next-boot state or cancellation. These need separate authorization
and a disposable Hetzner server. Actual boot needs separately approved reset
and console observation. No real Robot, SSH or host operation in this proof.

## Last activation (read-only follow-up)

- [Scenarios 1–4](7d-hetzner-rescue-last-scenarios.md). In the host rescue
  command reject combining `--last` with application, reset or cancellation
  before reads. Reuse project and Robot target resolution. Skip admin checks.
  Expect exactly GET /server then GET /boot/{number}/rescue/last on success.
- Scenarios 1, 2, 5 and 6. In `cli/internal/hetzner/rescue_last.go` validate
  the historical number and IP before output. Display only safe OS, reported
  boot time without timezone inference and algorithm-labelled fingerprints
  from nested host keys. Mark absent evidence unavailable. Test malformed
  or hostile replies and check both streams and unchanged project and trust.
- Scenario 7. Suggest the IP-based history command only on accepted reset.
  Assert unchanged request histories and no suggestion on failure. Document
  the distinction from current state and SSH trust in help, generated reference,
  rescue guidance and release notes. Fixtures cannot prove history freshness.
