# Testing against the dev platform's services

How to run an adopter's commands on a small project against the dev platform's services, on a workstation, on the test rig and in CI. For anyone who changes the CLI, the tools or the dev platform. [live-proofs.md](live-proofs.md) says when a change needs it.

## 1. What the run does

`tests/e2e/run services`, or `mise run e2e`:

- makes a namespace named after the branch and the run, with its S3, Git and OIDC services, and works on a temporary copy of [fixture-projects/small](../../fixture-projects/small/);
- points the copy's OpenTofu state at the namespace's bucket, and reads its secrets with the fixture's own test key (`age.key`, which protects nothing real);
- judges four steps, each failing with its own name, `FAIL <step>: <why>`:
  - `trust`: `trust.roots` names a file that holds the user's root, `autark8s-check --only trust-roots` and `cluster sync --files-only` accept it;
  - `state`: `autark8s tofu` keeps the cluster's state in the namespace's S3 bucket, and an object lands there;
  - `repository`: `autark8s repo set` takes the Git service's host keys, the copy is pushed with them checked, and a clone reads the same commit back;
  - `issuer`: the OIDC discovery document answers over the system's trust, with no flag that turns checking off;
- removes the namespace and the copy on every exit, and names the namespaces of earlier runs it finds with no live process. `--keep` leaves both.

It starts no VM, and prints no credential. `--break <step>` makes one step fail on purpose, by leaving its root unnamed or stopping its service, so a judgement that passes can be shown to fail.

## 2. On a workstation

The script prepares nothing, and refuses a machine that is not ready, saying what to do.

1. Install the dev platform's package and join its group: [dev-platform/README.md](../../dev-platform/README.md#install-it).
2. Start a new login session. The engine has the groups the systemd user session started with, so `id` naming the group is not enough.
3. Install the repo's tools (`mise install`), then run `mise run e2e`.

## 3. A session older than its group

A session that started before the user joined the group cannot reach the network daemon, and the script refuses. On the test rig, which allows root, so give the engine access to the socket for the length of the run, without a new session:

```sh
sudo -n setfacl -m "u:$USER:rw" /run/autark8s-dev/net.sock # lasts until the network daemon makes the socket again
mise run e2e
sudo -n setfacl -x "u:$USER" /run/autark8s-dev/net.sock
```

Other sessions work in the same systemd session: do not log out or restart it.

## 4. In CI

The `e2e` workflow ([.github/workflows/e2e.yaml](../../.github/workflows/e2e.yaml)) runs the same on a hosted runner, when a pull request or `main` changes `cli/`, `autark8s-tools/`, `dev-platform/`, `fixture-projects/small/`, `tests/e2e/` or the workflow. `ci / gate` treats it as the other path-filtered workflows: skipped counts as passed.

- It installs the published package. The runner's user manager started before the group, so the workflow restarts it and runs the script as the user through `sudo -u`.
- It reads no secret and prints no credential: the services' credentials are the namespace's and stay in the script's variables.

## 5. What it proves, and what not

- **The CLI and the tools** are the tree's own: the script builds the CLI. **The dev platform** in CI is the published package, so a change to its code is proven by [its live tests](../../dev-platform/tests/) on a source build, on the test rig.
- **Not covered:** servers, a host install and a cluster. Those are later stages.
- **A sign that the machine, not the change, failed:** `No route to host` once, from a service that had just started. The steps wait for a service to answer, with a limit.
