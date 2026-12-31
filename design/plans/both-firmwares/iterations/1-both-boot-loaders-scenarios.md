Status: approved 2026-12-31

# Both boot loaders: scenarios

For [#1973](https://github.com/a-h-i/autark8s/issues/1973). ★ marks the critical ones: a fault there leaves a server that doesn't boot. Scenarios 1 to 5 are built: [hosts with mirrored drives](../../../mirrored-drives/README.md) has the layout and both boot loaders.

**6. ★ An update of GRUB reaches both**

- **Given** a host started with UEFI whose BIOS boot loader is older than the installed package
- **When** `host update` has ended, or the host has started again after a plain `dnf update`
- **Then** every system drive has the current one
- **And** where all of them are current, nothing is written

**7. ★ That update fails on one drive**

- **Given** the boot loader can't be written on one of the drives
- **When** the update runs
- **Then** the other drive's boot loader still works
- **And** the failed service is visible on the host, and `host update` ends with an error that names the drive

**8. Existing hosts stay as they are**

- **Given** a host with one boot loader, from an earlier release or from Hetzner's `installimage`
- **When** I run `configure`, `update`, `prove mirror` or `replace-drive`
- **Then** each does what it does today
