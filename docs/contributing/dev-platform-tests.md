# Use the dev platform for a test or a proof

How an agent or a person who changes autark8s (the CLI, the tools, a project's flow) runs commands against the dev platform's services, and posts the result. The dev platform is installed on the test rig and on the workstation; using it needs no root. [live-proofs.md](live-proofs.md) says when a change needs a run, and which run proves what. Changing `dev-platform/` itself, which needs root, is [Run its tests](../../dev-platform/README.md#run-its-tests) and [sharing the test rig](live-proofs.md#4-sharing-the-test-rig).

## 1. Your own namespace

Each run makes a namespace of its own, named after its branch, and removes it when done. Nothing else needs a lock.

```sh
autark8s-dev namespace create <name> --gateway 10.<n>.<m>.1/24
autark8s-dev service start s3 --namespace <name>
# the commands under test
autark8s-dev namespace rm <name>
```

[dev-platform/README.md](../../dev-platform/README.md) lists the services and their commands.

## 2. The end-to-end script

`mise run e2e`, or `tests/e2e/run services`, does section 1 for you and judges a small project against the services: the project trusts the user's root, keeps its OpenTofu state in the namespace's bucket, pushes to its Git service and reads its OIDC issuer. The header of [tests/e2e/run](../../tests/e2e/run) says each step and how to call it.

- A failing step prints `FAIL <step>: <why>` and exits 1. `--break <step>` makes one fail on purpose, to show that the judgement can.
- The namespace and the copy of [fixture-projects/small](../../fixture-projects/small/) are removed on every exit; `--keep` leaves both. The script names the namespaces of earlier runs that have no live process.
- It starts no VM, needs no root and prints no credential.

### The `host` stage

`tests/e2e/run host` runs `services`, then installs the small project's host on a dev platform server, with the adopter's commands: `host pull`, `host install`, `host unlock` and `host configure`. Every step prints the time it took.

- **Use it for** a change to the host collection, the install, the CLI's `host` commands or `trust.roots`. It takes about 20 minutes, the install 9 of them; for a change elsewhere, `services` is enough.
- **It judges** four things, each with a `--break` that fails it: `install` (the host answers as AlmaLinux with the SSH key the install recorded, and its volume groups are on LUKS), `configure` (a second run changes nothing), `trust` (the host reaches the namespace's S3 service over HTTPS, the certificate checked against the root `trust.roots` gave it) and `vms` (libvirt answers the host file's `libvirt_uri`, and the volume groups of its `storage` block exist).
- **It needs** 10 GiB of free memory and 16 GiB of disk for the server; it refuses, saying what to do, without them, with a dev platform too old to make the server, and in a session without the group. It downloads Debian's cloud image once into `~/.cache/autark8s-e2e/`.
- **Its namespace sits in a documentation range,** a /28 of one of the three, the range the fixture's host address is in and a cluster's namespace needs ([dev-platform/README.md](../../dev-platform/README.md)); a run beside a kept one takes another.
- **It stands in for** what a real host and an adopter's machine differ in, in the copy and never in the fixture: the server's own hardware replaces the host file's stand-in drive and CPUs, the project's admin key is the run's throwaway key, the host's resolver is the namespace's, and the adopter's `HOME` is a folder of the run's, so the install's `known_hosts` line stays out of your `~/.ssh`.
- **It does not prove** the cluster: no VM is made, and the libvirt provider is not run, since it reads your own `~/.ssh/known_hosts` and the install records only the host's ED25519 key there. `vms` asks libvirt with `virsh` instead.
- **To keep the host** for a proof of your own, run it with `--keep`. It prints how to reach the host over SSH, `<folder>/adopter`, which runs a command in the kept copy as the run does (`<folder>/adopter autark8s host unlock small-host` after a reboot), and how to remove everything. Change the copy's host file and run `<folder>/adopter autark8s host configure small-host --apply`. A mirror of two drives is a second drive in the server's description, `tests/e2e/host-server.json`, and an `arrays` block in the copy's host file.

## 3. A session older than its group

A session that started before the user joined the group `autark8s-dev` cannot reach the network daemon, even when `id` names the group, and the script refuses. Start a new login session, and run it again.

## 4. Posting the result

Under `Proven live:` in the pull request: the command, where it ran, and its output. A run that shows a step failing, with `--break`, goes there too.

## 5. What it proves, and what not

- **The CLI and the tools** are the tree's own: the script builds the CLI. **The dev platform** is the one installed, which may be the published package: a change to its code is proven by [its live tests](../../dev-platform/tests/) on a source build.
- **Not run by this script:** a cluster. The dev platform can run one: [the cluster spike](../../design/plans/dev-platform/findings.md#a-cluster-on-two-dev-platform-hosts-2026-12-13) installed two hosts on its servers and ran a cluster on them, by hand. The script's `cluster` stage is not built.
- **A sign that the machine failed, not the change:** `No route to host` once, from a service that had just started. The steps wait for a service to answer, with a limit.
