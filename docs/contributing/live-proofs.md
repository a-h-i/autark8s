# Proving a change live

How a change is run on something real before it merges, and on which machine, for anyone changing the platform. [testing.md](testing.md) says what the tests can't show; this page closes that gap for one change.

## 1. When a change needs one

- **A live proof checks a belief the tests hold about something real:** what a host, a VM, a cluster or another tool does with what we send it. Before one, ask what a real run could show that the tests did not.
- **A change to what a host, a VM or a cluster runs needs a live proof:** the host collection, the install, the OpenTofu modules, the manifests, the dev platform, and what a CLI command sends to any of them.
- **The proof is part of the iteration.** Its `Done when` names the run, the machine and the result that counts. It runs before the pull request is marked ready, and a missing proof is a finding in review.
- **`Proven live:` gives the command and its result.** It says `no` when no machine below can run the change, such as a real server's firmware, and names what would. It also says `no` when a real run could show nothing the tests did not, and names the test that ran the changed code for real.
- **Docs, checks, CI and the tests' own machinery need none.** Nor does a change to what our own code computes on the workstation, such as a path, a message or a parsed file, where a test runs that code for real. `Proven live: no` with the reason is enough.

## 2. Which run proves what

| The change touches                                                                     | Prove it with                                                                                                                                                                                                                                                                                                                                                                          |
| -------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The host playbook or its roles                                                         | `mise run host-vm`                                                                                                                                                                                                                                                                                                                                                                     |
| The install playbook                                                                   | `mise run install-vm`; `mise run jump-vm` for a change to the jump into the installer                                                                                                                                                                                                                                                                                                  |
| The wipe playbook                                                                      | `mise run wipe-vm`; `mise run install-vm` too when it changes what the install shares with it                                                                                                                                                                                                                                                                                          |
| The `host` commands, the install's unlock and recorded key, or `trust.roots` on a host | `tests/e2e/run host`: what only a real install shows, the host's SSH key, LUKS, a second `configure` changing nothing and the host's trust ([dev-platform-tests.md](dev-platform-tests.md#the-host-stage)); a role's tasks alone are shown by `mise run host-vm`, the install playbook's by `mise run install-vm`, and `host add --read-hardware` or `host pull` by `mise run jump-vm` |
| Cluster commands, the OpenTofu modules or the manifests the small project takes        | [`tests/e2e/run cluster`](dev-platform-tests.md#the-cluster-stage) on the installed dev platform. A change to TopoLVM or data disks, or a bump of Talos, of TopoLVM's chart or of anything else that changes LVM on a node: [`tests/e2e/run volumes`](dev-platform-tests.md#the-volumes-stage). For another component outside that project, use a cluster that takes it.               |
| The dev platform's code                                                                | Its live tests in [dev-platform/tests/](../../dev-platform/tests/), on a build from source, on the test rig                                                                                                                                                                                                                                                                            |
| Servers, networks or services a project runs                                           | The installed dev platform, in a namespace of your own ([dev-platform/README.md](../../dev-platform/README.md))                                                                                                                                                                                                                                                                        |
| The DNS drivers or the ADI bridge                                                      | Their live tests ([testing.md](testing.md#1-the-approach))                                                                                                                                                                                                                                                                                                                             |
| A CLI command, or how a project uses the platform                                      | `mise run e2e` shows that the trust, state, repository and issuer commands work against the dev platform's services ([dev-platform-tests.md](dev-platform-tests.md)); any other command, a throwaway project: `autark8s init` in a temporary folder, then the commands an adopter would run on it, against the dev platform where they act on servers                                  |

- **No run here proves it?** Add one: a new live test, a case in an existing one, or a CI job when it can run there, in the same pull request or as an issue it names. A proof run once by hand is worth turning into one that runs again.
- **Harden what is there.** A live run that shows something a test missed goes back into that test, as [testing.md](testing.md#1-the-approach) says. Fix a flaky or slow proof when you meet it, or file an issue.

## 3. The machines

- **The workstation, `barn`:** VMs, and the dev platform installed from its package, `autark8s-dev`. Nothing that needs root for a test runs here, so no build of the dev platform from source.
- **The test rig, `gobag`:** a shared laptop set aside for tests, reachable as `ssh gobag` and as the Orca server `gobag`. Root is allowed. A build of the dev platform from source is installed and proven here.
- **Several VMs at once are fine on either.** Check free memory first (`free -g`): other runs may be using it.
- **On the dev platform, each run makes its own namespace,** named after its branch, and removes it with `autark8s-dev namespace rm <name>` when done. Namespaces keep testers apart; nothing else needs a lock.

## 4. Sharing the test rig

Other work and other projects share `gobag`, and some run Docker there.

- **Ask whoever is using it first, and tell them after,** when you:
  - reload or restart firewalld;
  - restart Docker: their containers stay down until they bring them back;
  - load or unload `br_netfilter`;
  - reboot. The disk asks for a passphrase only the maintainer can type, so a reboot also waits for the maintainer.
- **Never `modprobe -r br_netfilter`.** It also unloads `bridge`, which deletes every bridge, Docker's too. Use `rmmod br_netfilter`.
- **Building and installing the dev platform from source goes through [dev-platform/tests/with-lock](../../dev-platform/tests/with-lock),** from the install to the end of its proof: one build in place at a time. Bridges named `a8s*` and their taps are the dev platform's.
- **The pre-push hook is off there.** Run the check that covers the change, push, and read `gh pr checks <n>` before you report done. Never report done on a red pull request, and never push with `--no-verify`.
