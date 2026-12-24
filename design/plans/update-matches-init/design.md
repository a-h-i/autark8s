# Design

Status: approved 2026-12-23

## Goals

- An adopter on the oldest supported version reaches the latest release, and then `main`, with the files a new project has, but for the versions that are the adopter's.
- A change to a starter file reaches existing projects, or a test fails and names the file.
- A release's manual steps are run too, and one that is missing shows as a difference.

The journey that shows this is built: [update-journey.md](../../../docs/contributing/update-journey.md).

## Iterations

4. **A project that leaves `dns.tf` after the update:** `cluster sync` takes out a provider nothing else uses when it deletes `dns.tf`.
   - **Why:** v0.2.1's update step does it only for a project that has left `dns.tf` already.
   - **Shown by:** a project that states its DNS provider on v0.2.1 has the `versions.tf` and lock of a new one after `cluster sync`, and a provider that another file uses stays.
