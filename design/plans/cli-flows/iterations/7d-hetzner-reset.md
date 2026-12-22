# 7d · Standalone Hetzner hardware reset (#945)

Base `4a3dec58`. [Approved scenarios](7d-hetzner-reset-scenarios.md). Verify the independent tests and
reproduce red before implementation.

## Build order

1. **Resolve and preview.** Register `reset <ip|name> [--apply]` in
   `cli/autark8s/cmd/hetzner/host/{host,reset}.go`. Register only `--apply`. Require one target and
   project context. Reject rescue flags and overrides before requests.
   In `cli/internal/hetzner/reset.go` reuse `resolveRescue` from
   [rescue.go](../../../../cli/internal/hetzner/rescue.go) unchanged.
   GET /server must yield a unique main IPv4. Accept a bare IP before host
   creation or a project name. Check all address and number claims even for
   direct IP. Reject Robot labels, stale IDs, moved addresses and conflicts.
   Show number, IPv4, known name and immediate disruption to all workloads.
   Never prompt, even on a terminal. No admin keys, SSH, unlock, project or
   trust edits.

2. **Check the next boot on every invocation.** Use `robot.get` and strict
   JSON decoding as in `rescue_last.go` for GET /boot/{number}. The
   [Robot reference](https://robot.hetzner.com/doc/webservice/en.html)
   describes a 200 `boot` object with rescue, linux, vnc and windows.
   At most one may be active. For each available mode require the selected
   server_number and server_ip plus an explicit boolean active. Reuse
   `rescueState`. Ignore unrelated fields inside a mode, including passwords.
   Display fixed mode labels only. Require non-null rescue. The observed
   null Windows value differs from the documented object example. Accept
   explicit null for unavailable installation modes.

   Refuse absent linux, vnc or windows and absent or null rescue. Distinguish
   absence from explicit null using a map of mode names to nullable states.
   Refuse duplicate fields, unknown modes, ambiguous or inconsistent replies,
   unavailable boot lookup and any read failure. Show confirmed pending
   modes and exit nonzero even on preview when armed. Test multiple active modes, unknown modes and 404 BOOT_NOT_AVAILABLE and SERVER_NOT_FOUND with zero POSTs. Never cancel or override them. A clear
   result means no pending Robot override. It proves neither bootable disks
   nor the running system. Preview ends here. Apply repeats both reads
   afresh. Another actor can change boot settings between GET and POST.

3. **Reset once.** Extract the existing hardware request and confirmation
   from `robot.activate` into one shared method. Only explicit apply with
   confirmed clear state may call it from reset. Preserve all rescue gates
   and leave the accepted-reset `--last` suggestion in rescue alone.
   POST /reset/{number} with only form `type=hw`. Require 200, matching
   `reset.server_ip`, type hw and matching number if returned. Robot lists
   the number but omits it from the example. Report acceptance and boot
   unverified. Reuse redirect refusal, safe errors and `writeFailure`.
   Distinguish refusal (400, 404, 409) from uncertainty (500, lost or
   malformed reply). A 409 manual reset can still reboot the server.
   No retries, polling, rollback or automatic boot configuration changes.

4. **Describe and prove.** Update CLI design, generated CLI reference,
   rescue-system guidance on leaving rescue and the release note. Keep
   console verification and manual unlock separate from the reset.

## Offline evidence

- Keep independent tests unchanged. Add missing command cases in
  `cli/autark8s/cmd/hetzner_reset_test.go`. Assert both streams, exit status,
  exact ordered requests and form, unchanged fixture project and trust
  trees, blocked SSH and no key lookup. Exercise PTY preview with affirmative
  input and change clear to armed between preview and apply.
- Check every mode active, explicit null, missing or malformed, mismatched
  identity, multiple active modes, duplicate fields, unknown mode, denied
  reads and hostile extra fields. No POST on any unsafe path. Inject
  redirects, rejection, wrong confirmation and lost reply after receipt.
  Assert a single POST and no follow-up. Mutate the apply gate, mode and
  identity checks, and replay handling. Run rescue regressions, full CLI
  tests, affected docs checks and hooks in the foreground.
- Fixtures cannot prove a return to disk boot or unlock. Only the lead
  handles authorized live proof after review.
