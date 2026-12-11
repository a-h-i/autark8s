## Fixed

- The monthly long SMART self-test no longer fails on a drive that is still running the weekly short one: the short test skips the first week of the month, which the long test covers. When a self-test doesn't start, the unit's log now carries smartctl's own message and exit code. A host gets both at its next update (`docs/procedures/update-a-host.md`).
