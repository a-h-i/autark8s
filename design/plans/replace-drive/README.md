# Replacing a drive of a data mirror with a command: plan

**Goal:** a person who has never done it replaces a failed drive of a data mirror with `autark8s host replace-drive`, and the command never destroys the copy that still works.

**Tracked by:** [#1821](https://github.com/a-h-i/autark8s/issues/1821).

- **What works already:** the command replaces a drive of the system mirror. How, and why so: [replace-drive.md](../../mirrored-drives/replace-drive.md).
- **What is left:** data mirrors, [the second of its two steps](../../mirrored-drives/replace-drive.md#two-steps), after v0.3.0. They need a proof of their own first, and scenarios that the maintainer approves. Neither is written.
- **Until then** [the steps by hand](../../../docs/procedures/replace-a-drive-of-a-data-mirror.md) cover them.
