# Step 10, first stage: a small project against the dev platform's services

Status: approved 2026-12-18

The lines this serves: [design.md](../design.md), section 8, step 10, and [decisions.md](../decisions.md), "The end-to-end test runs in CI too". Size: ordinary. One pull request.

## Outcome

A change to the CLI, the tools or the dev platform is run against real services before it merges, with one command: in CI on a hosted runner, and by anyone on a workstation or the test rig. This stage starts no VM.

## Read first

- [docs/contributing/live-proofs.md](../../../../docs/contributing/live-proofs.md) and [testing.md](../../../../docs/contributing/testing.md).
- [dev-platform/README.md](../../../../dev-platform/README.md): namespaces, services, and installing the package.
- [fixture-projects/README.md](../../../../fixture-projects/README.md) and `scripts/check-fixture`.
- `.github/workflows/host-vm.yaml`: a heavy workflow with a path filter, and how `ci / gate` treats a skipped one.
- The spike's findings in [findings.md](../findings.md), "The dev platform on a hosted runner".

## Files

| File                         | Responsible for                                                                                                                                                                                                        |
| ---------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `fixture-projects/small/`    | a project with one host of 8 GiB and one cluster with one control plane, taking few parts; made with `autark8s init` and the commands an adopter runs, its secrets mock ones as the other fixture's                    |
| `tests/e2e/run`              | the stages: making a namespace of its own with the services, pointing a copy of the fixture at them, running the adopter's commands, judging the results, and removing the namespace; `services` is the only stage now |
| `tests/e2e/` beside it       | what `run` needs, such as a library of its judgements                                                                                                                                                                  |
| `.github/workflows/e2e.yaml` | installing the published dev platform on the runner and running the stage, when a watched path changes                                                                                                                 |
| `mise.toml`                  | a task, `e2e`                                                                                                                                                                                                          |
| docs                         | below                                                                                                                                                                                                                  |

## Steps

1. **The fixture.** The static checks pass on it (`scripts/check-fixture` takes the fixture to run on). Its host file holds no hardware written by hand: the file says so, and the host stage will probe it.
2. **The script's frame.** `tests/e2e/run services` makes a namespace named after the branch and the run, works on a temporary copy of the fixture, and removes the namespace and the copy on any exit. A second run at the same time does not collide. Bats tests with a stub `autark8s-dev` cover the names, the cleanup on failure and the refusal when the dev platform is not installed or not reachable, which names what to do.
3. **Trusted roots.** The copy's `trust.roots` names a file the script writes from the namespace's CA. `autark8s check` passes on the copy, and `cluster sync --files-only` writes the roots under `kubernetes/`; the script compares them with the CA byte for byte.
   - Built as: `cluster sync --files-only` writes no roots under `kubernetes/` until #731 merges, so the script judges the root by the `trust-roots` check, `cluster sync --files-only` succeeding, and the named file equal to the CA. The byte comparison of the written roots is added when #731 is in `main`.
4. **State behind the root.** The copy's OpenTofu state goes to the namespace's S3 store: the state command an adopter runs succeeds, and an object is in the bucket.
5. **The repository behind the namespace.** The copy is pushed to the namespace's Git service with the commands an adopter runs, and read back.
6. **The issuer.** The namespace's OIDC issuer answers its discovery document over a certificate the namespace's CA signed, with the system's trust and no flag that turns checking off.
7. **Each judgement fails when it should.** For every step from 3 to 6, a run with the service absent or the root not named fails with that step's name. Shown once by hand in the pull request, and for the frame in bats.
8. **The workflow.** `e2e` runs on a pull request and on `main` when `cli/**`, `autark8s-tools/**`, `dev-platform/**`, `fixture-projects/small/**`, `tests/e2e/**` or its own file changes; `ci / gate` treats it as the other heavy workflows. It installs the dev platform from the published package, as the spike did, and prints no credential.
9. **The pages.** Below.

## What could bite

- **The runner's user needs its groups in a new session.** The spike restarted the user's manager; the workflow does the same, and the script does not: on a workstation it refuses with what to do.
- **The registry service fails on Ubuntu** for a known reason. This stage does not use it.
- **A service can answer "No route to host" once,** as the spike saw. A step waits for its service to answer before it judges, with a limit.
- **A credential in a log.** The script never echoes one; the workflow masks what it reads.
- **The published package is behind the tree.** A change to the dev platform itself is proven by its own live tests on a source build, not by this job. The page says which proves what.
- **A leftover namespace** on a shared machine. Cleanup runs on every exit, and the script lists namespaces it made and no longer finds a run for.
- **`scripts/update-reference`, the image scan and other loops over fixtures** may assume one fixture. Find each and say what it does with the second.

## Where it will be described

- A new `docs/contributing/` page: how to run a dev platform test, on a workstation, on the test rig and in CI, and how a session that predates its group gets in.
- `live-proofs.md`: the row for a CLI command or a project's use of the platform names `mise run e2e`.
- `testing.md`: the two fixtures and what each is for; the dev platform's services in CI.
- `fixture-projects/README.md`: the new row.
- The plan's README: the goal line, and step 10's state.

## Out of scope

Servers, a host install and a cluster: the `host` and `cluster` stages, planned after the Talos spike. The dev platform's own code.

## Decisions this plan makes

1. **The CA is written at run time,** not committed: each namespace has its own.
2. **The script refuses, and does not repair, a workstation that is not ready.** Only the workflow prepares its runner.
3. **CI uses the published package.** A source build needs root steps the live tests already own.
