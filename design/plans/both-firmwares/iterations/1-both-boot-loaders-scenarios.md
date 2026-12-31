Status: approved 2026-12-31

# Both boot loaders: scenarios

For [#1973](https://github.com/a-h-i/autark8s/issues/1973). ★ marks the critical ones: a fault there leaves a server that doesn't boot.

**1. ★ The firmware mode no longer matters**

- **Given** a host installed from a system that was started in one mode, with one system drive or two
- **When** the server starts in the other mode
- **Then** it boots, asks to be unlocked, and runs as before

**2. ★ Either drive alone is enough**

- **Given** a mirrored host with one of its system drives gone
- **When** it starts, with BIOS or with UEFI
- **Then** it boots from the drive that is left

**3. Setting up leaves the boot layout alone**

- **Given** a newly installed host
- **When** I run `host configure`, and then run it again
- **Then** it accepts the layout, and the second run changes nothing

**4. ★ A replaced drive gets both boot loaders**

- **Given** a mirrored host whose drive was replaced
- **When** `host replace-drive --new` has ended
- **Then** the server boots from the new drive alone, with BIOS and with UEFI

**5. `host prove mirror` checks both**

- **Given** a mirrored host on which one drive lacks one of the boot loaders
- **When** I run `host prove mirror`
- **Then** it fails, and names the drive and the boot loader
- **And** a BIOS boot loader that is only out of date gives a warning, not a failure
- **And** on a host that runs in BIOS mode it checks that the file UEFI falls back to is there, and says nothing of boot entries, which can't be read in that mode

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

## What no test shows

- That the UEFI of every real server finds `EFI/BOOT/BOOTX64.EFI`. A host installed in BIOS mode relies on it at its first start with UEFI.
- Secure Boot.
