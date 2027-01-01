# Scenarios: a host says when it is due for updates or a reboot

Status: approved 2026-12-31

For [#2258](https://github.com/a-h-i/autark8s/issues/2258), in v0.3. "The check" is a unit on the host that looks and reports, and changes nothing.

```gherkin
Scenario: Security updates have waited too long
  Given a host that has had at least one security update waiting for 7 days
  When the alerts are evaluated
  Then an alert names the host and how many are waiting

Scenario: A service still runs a library that was updated
  Given a package was updated, and a process that started before still uses its old files
  When the check has run, and a day has passed
  Then an alert says that the host needs a reboot

Scenario: A new kernel is installed and not running
  Given a new kernel was installed since the host started, and no process uses old files
  When the check has run, and a day has passed
  Then the same alert says that the host needs a reboot

Scenario: The host was updated and rebooted
  Given either alert is firing for a host
  When a person runs host update and host reboot
  Then both alerts clear after the next check

Scenario: The check itself stops working
  Given a host whose last good check is more than two days old
  When the alerts are evaluated
  Then an alert says that the check doesn't work on that host
  And a check that failed never reports that nothing is due

Scenario: The check changes nothing
  Given a host with updates waiting
  When the check runs
  Then no package is installed, no service is restarted and the host isn't rebooted
  And a host update started at the same time works
```

## Agreed

- The reboot check looks for processes that still map deleted files under `/usr`, any one of which means a reboot, and asks `dnf needs-restarting -r` for the kernel, firmware and microcode. `needs-restarting` without `-r` isn't used: it skips a library whose file name carries the version. The platform has no command that restarts one service.
- The check runs daily at a random time, after the host starts, and after `host update`.
- The alerts are warnings in the tenant `hosts`, beside those of the drives.
- `host configure` brings the check, so an existing host gets it with its next one.

## Not covered by a test

A real wait of 7 days: the rules are tested on made-up timelines, and the check in a VM.
