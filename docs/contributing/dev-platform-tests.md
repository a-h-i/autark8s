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

`mise run e2e`, or `tests/e2e/run services`, does section 1 for you and judges a small project against the services. It:

- makes the namespace with its S3, Git and OIDC services, and works on a temporary copy of [fixture-projects/small](../../fixture-projects/small/), whose state it points at the namespace's bucket, and whose secrets its own test key (`age.key`) reads;
- judges four steps, each failing as `FAIL <step>: <why>`:
  - `trust`: `trust.roots` names a file that holds the user's root, and `autark8s-check --only trust-roots` and `cluster sync --files-only` accept it;
  - `state`: `autark8s tofu` keeps the cluster's state in the namespace's bucket, and an object lands there;
  - `repository`: `autark8s repo set` takes the Git service's host keys, the copy is pushed with them checked, and a clone reads the same commit back;
  - `issuer`: the OIDC discovery document answers over the system's trust, with no flag that turns checking off;
- removes the namespace and the copy on every exit, and names the namespaces of earlier runs it finds with no live process. `--keep` leaves both.

It starts no VM and prints no credential. `--break <step>` makes one step fail on purpose, by leaving its root unnamed or stopping its service, to show that the judgement can fail.

## 3. A session older than its group

A session that started before the user joined the group `autark8s-dev` cannot reach the network daemon, even when `id` names the group, and the script refuses. Start a new login session, and run it again.

## 4. Posting the result

Under `Proven live:` in the pull request: the command, where it ran, and its output. A run that shows a step failing, with `--break`, goes there too.

## 5. What it proves, and what not

- **The CLI and the tools** are the tree's own: the script builds the CLI. **The dev platform** is the one installed, which may be the published package: a change to its code is proven by [its live tests](../../dev-platform/tests/) on a source build.
- **Not covered:** servers, a host install and a cluster. Those are later stages.
- **A sign that the machine failed, not the change:** `No route to host` once, from a service that had just started. The steps wait for a service to answer, with a limit.
