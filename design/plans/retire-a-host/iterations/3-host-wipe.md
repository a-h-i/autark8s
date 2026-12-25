# Iteration 3: `autark8s host wipe`

Status: approved 2026-12-25

## Outcome

An operator erases every drive of a host with one command, at any provider. Afterwards the server is off and nothing readable of theirs is on it.

## The scenarios

**1. The preview changes nothing.**

- **Given** a host that runs, installed by autark8s
- **When** the operator runs `autark8s host wipe <host>`
- **Then** it lists the drives it would erase and what they hold, says how to go on, and asks nothing. The host runs on as before.
- **Test: live.**

**2. Nothing readable is left.**

- **Given** a host with a mirrored system, an encrypted volume group and one that isn't
- **When** the operator runs it with `--apply`
- **Then** it says that every drive was erased, and the server is off. Its disks, read from outside, hold no partition, no signature, no key and nothing of what was written on them before.
- **Test: live.**

**3. The wrong server is refused.**

- **Given** a server whose drives or SSH key are not those the project holds for the host
- **When** the operator runs it, with or without `--apply`
- **Then** it says what differs and erases nothing.
- **Test: script.**

**4. A drive that can't discard is overwritten.**

- **Given** a host with a drive that refuses a discard, as a hard disk does
- **When** the operator runs it with `--apply`
- **Then** that drive is overwritten from start to end, and the output says so.
- **Test: live.**

**5. A failure is never a success.**

- **Given** a drive that can't be erased
- **When** the wipe reaches it
- **Then** it goes on with the other drives, names the one that failed, exits non-zero, and leaves the server on.
- **Test: script.**

## What no run here shows

- **Real drives.** A discard asks a drive to forget and doesn't prove that it did. Data that was never encrypted can stay in places an SSD keeps to itself: the preview says so for a host that has such data.
- **A provider's rescue system** as the start, and hardware that doesn't power off when told to.
