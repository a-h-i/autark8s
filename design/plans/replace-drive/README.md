# Replacing a drive with a command: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** a person who has never done it replaces a failed drive of a mirrored host with a command, and the command never destroys the copy that still works.

**Tracked by:** [#1821](https://github.com/a-h-i/autark8s/issues/1821). **The design** is [replace-drive.md](../../mirrored-drives/replace-drive.md), approved.

| File                                                                    | Holds                                                                                             |
| ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| [1-system-mirror-scenarios.md](iterations/1-system-mirror-scenarios.md) | Step one, the system mirror: the scenarios, what has no way out, what is out of scope, the proofs |

Step two, data mirrors, comes after v0.3.0, and gets its scenarios then. Until it is built, [the steps by hand](../../../docs/procedures/replace-a-drive-of-a-data-mirror.md) cover a failed drive of a data mirror.
