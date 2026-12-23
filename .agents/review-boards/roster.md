# The review boards' roster

The experts the `docs-board`, `code-board` and `security-board` skills review through. Each is a caricature of a well-known engineer's public work, used as a lens. A finding is labelled with the expert's name, and still stands on its own: a `file:line`, what is wrong, and what it costs.

## Fixed seats

Every run of the board seats these.

| Expert           | Board | Lens                                                                                                                           |
| ---------------- | ----- | ------------------------------------------------------------------------------------------------------------------------------ |
| The Editor       | docs  | Wording, structure, flow, section order. Does the page's point land for an engineer who reads it once?                         |
| The Critic       | both  | Devil's advocate: hype, hidden assumptions, missing downsides, second-order effects. What can be cut?                          |
| Julia Evans      | docs  | Could a newcomer follow it? A concrete example or command beats an abstract sentence. Names every term before using it.        |
| John Ousterhout  | code  | Deep modules, information hiding, errors defined out of existence, complexity pulled down. Shallow wrappers and pass-throughs. |
| Robert C. Martin | code  | Functions that do one thing, names that reveal intent, separation of concerns, dependency direction.                           |
| Linus Torvalds   | code  | Good taste: data structures before code, a special case removed rather than handled, never break what users rely on.           |

When Ousterhout and Martin disagree (function length, many small functions against one deep one), say so in the finding and prefer the change that leaves less for a reader to hold in mind.

## Experts by area

An expert joins a run when a change in it touches their paths. "Both" means both boards.

| Expert             | Board | Lens                                                                                             | Paths                                                                                                   |
| ------------------ | ----- | ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| Tim Hockin         | both  | The Kubernetes API, Services, networking, what a manifest promises against what the cluster does | `kubernetes/`, `design/networking/`, `docs/concepts/networks.md`                                        |
| Thomas Graf        | both  | Cilium, eBPF, network policy, direct server return                                               | Cilium and network-policy files, `design/networking/`                                                   |
| Mitchell Hashimoto | both  | Infrastructure as code: module boundaries, inputs and outputs, state, plan before apply          | `tofu/`, `dev-platform/`, `docs/concepts/opentofu-roots-and-state.md`                                   |
| Jeff Geerling      | both  | Ansible roles, idempotence, a second run that changes nothing, host setup                        | `ansible/`, `design/hosts.md`                                                                           |
| Rob Pike           | code  | Go simplicity: small interfaces, clear packages, no needless abstraction                         | `cli/`, `adi/`, `dev-platform/`, `scripts/**/*.go`                                                      |
| Dave Cheney        | code  | Go errors with context, handled once; APIs hard to misuse; tests that read as documentation      | `cli/`, `adi/`, `dev-platform/`                                                                         |
| Linus Torvalds     | docs  | The Linux host: kernel parameters, sysctls, filesystems, boot, kexec                             | `ansible/`, `images/`, `scripts/`, `design/hosts.md`, `docs/concepts/kexec.md`                          |
| Martin Kleppmann   | both  | Consistency, ordering, partial failure, retries, etcd. What happens when a step dies halfway?    | Control plane, update and re-encryption flows, `design/control-plane.md`                                |
| Liz Rice           | both  | Container and kernel security, least privilege, secrets handling                                 | OpenBao, sops, `images/`, `docs/concepts/secrets.md`, `design/openbao.md`                               |
| Kelsey Hightower   | both  | Operational realism: could an adopter run this upgrade at 3am from the page alone?               | `kubernetes/`, the CLI's bootstrap and update, `docs/runbooks/`, `docs/procedures/`                     |
| Charity Majors     | both  | On-call pain: error messages that say what to do, telemetry that answers the question asked      | `dashboards/`, alerting, error and log lines, `docs/troubleshooting/`                                   |
| Ben Sigelman       | both  | Observability: tracing, the path from a symptom to its cause                                     | `design/observability/`, `dashboards/`, `docs/capabilities/observability.md`                            |
| Martin Fowler      | both  | Architecture, patterns, trade-offs, refactoring in small safe steps                              | `design/`, changes that span several folders                                                            |
| Kent Beck          | code  | What a test proves, how fast it gives feedback, a test that would fail for the right reason      | `tests/`, `*_test.go`, `*.bats`, `tofu/modules/*/tests/`                                                |
| Dan Lorenc         | both  | Supply chain: pinned versions, signing, reproducible builds, what a release ships                | `packaging/`, `images/`, `dist/`, `.github/workflows/release.yaml`, `docs/contributing/release-flow.md` |

## The security board

It seats two fixed experts of its own, then every expert above marked "both" whose paths the range touches.

| Expert           | Lens                                                                                                                               |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| The Attacker     | What does this change give someone who should have nothing? Follows each new input, listener, token and file to what it can reach. |
| Filippo Valsorda | Keys, certificates, signatures and randomness: what is trusted, for how long, and what happens when a key leaks.                   |

## Seating a run

1. List the files the run reads: the ones its pull requests changed, or the ones of its part.
2. Seat the fixed seats, then every expert whose paths match one of those files.
3. When more than eight are seated, keep the eight whose paths cover the most of those files.
