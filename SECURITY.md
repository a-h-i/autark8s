# Security policy

## Supported versions

A fix ships as a patch release of a minor line, such as `v0.1.2` for the line `v0.1`. Move to the line's latest patch to take it. ADI's bridge and each of its drivers have lines of their own, such as `adi/drivers/azure/v0.1`, under the same rules.

- **The newest minor line** gets security fixes, other fixes, and new features that are not breaking.
- **While on `v0.x`, the previous minor line** gets security fixes and fixes for data loss until the minor after it ships or 90 days after the newest minor's first release, whichever comes first. Older `v0.x` lines get none.
- **From `v1.0`, an older minor line** gets security fixes and fixes for data loss until 90 days after the next minor line's first release. After that it gets none.
- **A fix from upstream** reaches a line only while upstream still patches the version that line uses. When a project autark8s builds on, such as Kubernetes, Talos Linux or Cilium, fixes a problem only in a version an older line cannot take, the fix ships in a newer line.

Only the newest version of the Go module `github.com/a-h-i/autark8s/adi` gets fixes.

## Reporting a vulnerability

Prefer a private report to a public issue, pull request or discussion, so that adopters get a fix before attackers learn of the flaw:

- **GitHub:** [report a vulnerability](https://github.com/a-h-i/autark8s/security/advisories/new) on the repository's Security tab.
- **Email:** security@autark8s.org. To encrypt it, use the OpenPGP key in [.github/security-key.asc](.github/security-key.asc), fingerprint `6274 6855 4F71 71FB 7C1F B16B C9DF 19FD 8B08 6E29`.

Include what is affected (the component, file or release), how to reproduce it, and what an attacker gains.

## What to expect

- **Acknowledgement within 72 hours.** This is a commitment.
- **An assessment within 7 days:** whether it is a vulnerability, its severity, and the plan. A target, not a commitment.
- **A fix within 30 days** for a high or critical severity. A target, not a commitment. You hear how it is going until it ships.

## Disclosure

- A fix is published as a GitHub Security Advisory with the release that fixes it, with a CVE where one applies, and a line in that release's notes.
- You are credited in the advisory unless you ask not to be.
- If no fix has shipped 90 days after your report, you may publish it.

## Scope

In scope: everything in this repository and what it publishes:

- The platform's Kubernetes manifests, OpenTofu modules, the host Ansible collection, the `autark8s` CLI and the tools.
- ADI: the bridge and the DNS drivers, with their images and archives, and its SDK.
- The SELinux policy packages and the package repositories at `rpm.autark8s.org` and `deb.autark8s.org`.
- The release artifacts and how they are signed.
- How autark8s configures the projects it uses: a default that leaves a cluster or host exposed.

Out of scope:

- A vulnerability in a project autark8s uses (Talos, Cilium, OpenBao and the others): report it to that project. Tell us too if autark8s should act before it is fixed upstream.
- A CVE that is already public in a pinned tool or image: open a normal issue or pull request.
- An adopter's own project, hosts or clusters.
