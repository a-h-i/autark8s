# The dev platform: plan

**Goal:** end-to-end tests and development environments for autark8s on a workstation, with practically no limit on how closely they simulate a real environment. For local development and testing, not for CI.

**Where it runs:** a Linux workstation, the only supported platform.

**It is also the sandbox:** the way someone evaluating autark8s tries it on a workstation, with a project of their own whose hosts are small.

**Where it lives:** `dev-platform/`, a top-level folder. [dev-platform/README.md](../../../dev-platform/README.md) describes what exists and how to install and run it.

**Tracked in:** [#140](https://github.com/a-h-i/autark8s/issues/140).

**State:** the engine is built in steps, as [design.md](design.md) section 8 says.

| Step | What it builds                                                                        | State                                                                                                                                                                                                                                                                                                                                                            |
| ---- | ------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1    | The root daemon's removals                                                            | built                                                                                                                                                                                                                                                                                                                                                            |
| 2    | The engine daemon, its record, the protocol and the CLI, with namespaces              | built                                                                                                                                                                                                                                                                                                                                                            |
| 3    | Servers                                                                               | built                                                                                                                                                                                                                                                                                                                                                            |
| 4    | Force reboot                                                                          | built                                                                                                                                                                                                                                                                                                                                                            |
| 5    | vSwitches                                                                             | built                                                                                                                                                                                                                                                                                                                                                            |
| 6    | A namespace's ranges                                                                  | waits until it is needed                                                                                                                                                                                                                                                                                                                                         |
| 7    | Services, and DNS                                                                     | built                                                                                                                                                                                                                                                                                                                                                            |
| 8    | The cluster spike ([findings.md](findings.md), "A cluster on two dev platform hosts") | done                                                                                                                                                                                                                                                                                                                                                             |
| 9    | The remaining services                                                                | in progress: the Git service, the private CA, the ACME service, object storage, the OCI registry and the OIDC service are built; each service's own address in its namespace, at its natural port, is designed and not built                                                                                                                                     |
| 10   | An end-to-end script for the fixture project                                          | in progress: the `services` and `host` stages are built, `tests/e2e/run services` and `tests/e2e/run host` ([iterations/10b-end-to-end-host.md](iterations/10b-end-to-end-host.md) goes when the host stage merges); the `cluster` stage is not; the steps they would run are proven by hand ([findings.md](findings.md), "A cluster on two dev platform hosts") |

Names, a namespace's network and each service are decided in [decisions.md](decisions.md). An architecture review of `dev-platform/` on `main` runs every Monday and Thursday ([decisions.md](decisions.md), "Architecture reviews").

| File                         | Holds                                                      |
| ---------------------------- | ---------------------------------------------------------- |
| [design.md](design.md)       | The design as it stands, rewritten as it changes           |
| [decisions.md](decisions.md) | The decisions in force, by topic, with why and who decided |
| [questions.md](questions.md) | What is still open, and who has to answer                  |
| [findings.md](findings.md)   | Facts looked up or tried for the plan, with their sources  |
