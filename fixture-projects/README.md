# Fixture projects

Projects used for testing the autark8s platform. The checks and tests of this repository run on them.

- **They follow the tree, not a release.** A fixture takes the OpenTofu modules from `tofu/modules/`, the host collection from `ansible/` and the Kubernetes bases from `kubernetes/`, all of this checkout. `forgejo` pins the tools `autark8s init` pins, at the same versions, and both take the Ansible collections at its commits (the `tool-pins` check). A change to the platform is tested here before it is released.
- **A change to the platform that a project must follow is made here in the same change:** a renamed setting, a new required file, a moved path.
- **They are not examples, and are not kept in step with [examples/](../examples/).** An example shows a project on a published release; a fixture holds whatever a test needs.
- **Loops over fixtures may read `forgejo` alone.** `scripts/scan-cluster-images`, `tests/talos/validate.sh`, the allowed commands in `scripts/outdated`, `mise-tasks/check/network-agreement` and the CLI's bootstrap tests read `forgejo` only, so they ignore `small`: it is not rendered, scanned or bootstrapped, and the checks that matter to it run through `scripts/check-fixture --fixture small`. `scripts/update-reference` is for `examples/` only.
- **Every value in them is made up, and their keys are test keys.** A fixture may keep its own key in its folder, private half included, in plain text, for that fixture alone; nothing outside the fixture trusts it. `forgejo` uses the keys `scripts/example-keys` derives, which have no private half, so its secrets are mocks nobody can decrypt.

| Fixture              | What it holds                                                                                                                                                                                                                                             |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [forgejo/](forgejo/) | The `ci`, `observability` and `production` clusters on four hosts                                                                                                                                                                                         |
| [small/](small/)     | Two hosts (`small-host` of 8 GiB, `small-host-2` of 16 GiB), one vSwitch (`private`), and one cluster (`small`) with a control plane (`small-cp-1`) and a worker (`small-worker-1`), taking few parts: what `tests/e2e/run` runs against the dev platform |
