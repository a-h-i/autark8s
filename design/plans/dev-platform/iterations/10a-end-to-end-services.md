# Step 10, first stage: a small project against the dev platform's services

Status: approved 2026-12-18

The lines this serves: [design.md](../design.md), section 8, step 10, and [decisions.md](../decisions.md), "The end-to-end test is run by hand, not in CI". Size: ordinary. One pull request.

## Outcome

A change to the CLI, the tools or the dev platform is run against real services before it merges, with one command, run by an agent or a person on a workstation or the test rig, with the result posted under `Proven live:` in the pull request. This stage starts no VM.

## Read first

- [docs/contributing/live-proofs.md](../../../../docs/contributing/live-proofs.md) and [testing.md](../../../../docs/contributing/testing.md).
- [dev-platform/README.md](../../../../dev-platform/README.md): namespaces, services, and installing the package.
- [fixture-projects/README.md](../../../../fixture-projects/README.md) and `scripts/check-fixture`.

## Files

| File                      | Responsible for                                                                                                                                                                                                        |
| ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `fixture-projects/small/` | a project with one host of 8 GiB and one cluster with one control plane, taking few parts; made with `autark8s init` and the commands an adopter runs, its secrets mock ones as the other fixture's                    |
| `tests/e2e/run`           | the stages: making a namespace of its own with the services, pointing a copy of the fixture at them, running the adopter's commands, judging the results, and removing the namespace; `services` is the only stage now |
| `tests/e2e/` beside it    | what `run` needs, such as a library of its judgements                                                                                                                                                                  |
| `mise.toml`               | a task, `e2e`                                                                                                                                                                                                          |
| docs                      | below                                                                                                                                                                                                                  |

## Steps

1. **The fixture.** The static checks pass on it (`scripts/check-fixture` takes the fixture to run on). Its host file holds no hardware written by hand: the file says so, and the host stage will probe it.
2. **The script's frame.** `tests/e2e/run services` makes a namespace named after the branch and the run, works on a temporary copy of the fixture, and removes the namespace and the copy on any exit. A second run at the same time does not collide. Bats tests with a stub `autark8s-dev` cover the names, the cleanup on failure and the refusal when the dev platform is not installed or not reachable, which names what to do.
3. **Trusted roots.** The copy's `trust.roots` names a file the script writes from the namespace's CA. `autark8s check` passes on the copy, and `cluster sync --files-only` writes the roots under `kubernetes/`; the script compares them with the CA byte for byte.
   - Built as: the roots sync writes are the ConfigMap `project-roots` in `kubernetes/<cluster>/controllers/generated/trust-roots.yaml` (trust-manager's source for the bundle `autark8s-trust-roots`); the script compares its `roots.pem` with the CA.
4. **State behind the root.** The copy's OpenTofu state goes to the namespace's S3 store: the state command an adopter runs succeeds, and an object is in the bucket.
5. **The repository behind the namespace.** The copy is pushed to the namespace's Git service with the commands an adopter runs, and read back.
6. **The issuer.** The namespace's OIDC issuer answers its discovery document over a certificate the namespace's CA signed, with the system's trust and no flag that turns checking off.
7. **Each judgement fails when it should.** For every step from 3 to 6, a run with the service absent or the root not named fails with that step's name. Shown once by hand in the pull request, and for the frame in bats.
8. **The pages.** Below.

## What could bite

- **A session older than its group** cannot reach the network daemon: on a workstation the script refuses and says what to do. It never uses root.
- **The registry service fails on Ubuntu** for a known reason. This stage does not use it.
- **A service can answer "No route to host" once,** as the spike saw. A step waits for its service to answer before it judges, with a limit.
- **A credential in a log.** The script never echoes one.
- **The installed package may be behind the tree.** A change to the dev platform itself is proven by its own live tests on a source build; the page says which proves what.
- **A leftover namespace** on a shared machine. Cleanup runs on every exit, and the script lists namespaces it made and no longer finds a run for.
- **`scripts/update-reference`, the image scan and other loops over fixtures** may assume one fixture. Built as: `scripts/update-reference` is for `examples/` only. `scripts/scan-cluster-images`, `tests/talos/validate.sh`, `scripts/outdated`'s allowed commands, `scripts/check.d/network-agreement.sh` and the CLI's bootstrap test read `forgejo` only, so they ignore `small`; that is intended, since `small` is not rendered, scanned or bootstrapped, and the checks that matter to it run through `scripts/check-fixture --fixture small`. Renovate's `fixture-projects/[^/]+/` patterns already cover it.

## Where it will be described

- A new `docs/contributing/` page: how to run a dev platform test, on a workstation and on the test rig, and how a session that predates its group gets in.
- `live-proofs.md`: the row for a CLI command or a project's use of the platform names `mise run e2e`.
- `testing.md`: the two fixtures and what each is for.
- `fixture-projects/README.md`: the new row.
- The plan's README: the goal line, and step 10's state.

## Out of scope

Servers, a host install and a cluster: the `host` and `cluster` stages. The dev platform already does all three by hand ([findings.md](../findings.md), "A cluster on two dev platform hosts"). The dev platform's own code.

## Decisions this plan makes

1. **The CA is written at run time,** not committed: each namespace has its own.
2. **The script refuses, and does not repair, a workstation that is not ready.** It needs no root, so it runs on a workstation with the published package as on the test rig.
3. **Nobody runs it in CI.** An agent or a person runs it, and posts the result under `Proven live:`.
