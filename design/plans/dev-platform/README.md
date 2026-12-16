# The dev platform: plan

**Goal:** end-to-end tests and development environments for autark8s on a workstation, with practically no limit on how closely they simulate a real environment. For local development and testing, not for CI.

**Where it runs:** a Linux workstation, the only supported platform.

**It is also the sandbox:** the way someone evaluating autark8s tries it on a workstation, with a project of their own whose hosts are small.

**Where it lives:** `dev-platform/`, a top-level folder. [dev-platform/README.md](../../../dev-platform/README.md) describes what exists and how to install and run it.

**Tracked in:** [#140](https://github.com/a-h-i/autark8s/issues/140).

**State:** steps 1 to 5, 7 and 8 of [design.md](design.md) section 8 are done: the root daemon with its removals, the engine with namespaces, servers, force reboot and vSwitches, services with DNS, and the cluster spike ([findings.md](findings.md), "A cluster on two dev platform hosts"). Step 6 waits until it is needed. Step 9, the remaining services, has begun: the Git service is built ([decisions.md](decisions.md), "A local Git service and an OCI registry"). The private CA is built too ([decisions.md](decisions.md), "A private CA: a root the root daemon makes and keeps no key of, and the engine's intermediate"). So is the ACME service ([decisions.md](decisions.md), "The ACME service is step-ca, and every HTTPS service takes its certificate from it"); and object storage, the first service that takes its certificate from it ([decisions.md](decisions.md), "Object storage is RustFS, with its certificate from the ACME service"). The OCI registry is built ([decisions.md](decisions.md), "The registry is zot, open to pull, and mirrors the public registries"). The OIDC service is built ([decisions.md](decisions.md), "The OIDC stand-in is a ready-made mock server, in the first iteration"). The order the spike proposes for the rest is a guideline. Every name of a namespace is under its user and the namespace ([decisions.md](decisions.md), "Names are under the user and the namespace"). A namespace's network is in a network namespace of its user, with one link from root ([decisions.md](decisions.md), "A namespace is a network namespace of its user, and root keeps one link to it"). Each service's own address there, at its natural port, is designed and not built. An architecture review of `dev-platform/` on `main` runs every Monday and Thursday ([decisions.md](decisions.md), "Architecture reviews").

| File                         | Holds                                                      |
| ---------------------------- | ---------------------------------------------------------- |
| [design.md](design.md)       | The design as it stands, rewritten as it changes           |
| [decisions.md](decisions.md) | The decisions in force, by topic, with why and who decided |
| [questions.md](questions.md) | What is still open, and who has to answer                  |
| [findings.md](findings.md)   | Facts looked up or tried for the plan, with their sources  |
