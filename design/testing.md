# Testing and checks

How this repo is tested: what runs where, what a change must pass, and what each check guards. [docs/test-writing-guide.md](../docs/test-writing-guide.md) has the rules for writing a test or a check. What is tested is the platform's own machinery, on fixtures. Nothing here proves a change on a running cluster.

## 1. The layers

| Layer | What it proves | Where | When it runs |
|---|---|---|---|
| Static checks | The repo is well formed: formatting, secrets, topology files, overlays, alert rules, Talos configs, OpenTofu roots, Ansible | `scripts/check`, one file per check in [scripts/check.d/](../scripts/check.d/) | Before every push, and in CI |
| Module tests | Each OpenTofu module turns its inputs into the right resources, with the providers mocked | `tofu/modules/*/tests/`, run by the `tofu-test` check | Inside `scripts/check` |
| Config validation | Talos accepts every cluster's rendered configs, and kube-apiserver accepts the authentication config | [tests/talos/validate.sh](../tests/talos/validate.sh), run by the `talos-validate` check | Inside `scripts/check` |
| Script tests | Each script and Ansible role does what it says, without a cluster or a host | [tests/scripts/](../tests/scripts/), written in [bats](https://bats-core.readthedocs.io/) | Before every push, and in CI |
| BSD userland | The checks (except `talos-validate`) and the script tests pass on BSD tools, as on macOS with Homebrew's bash | [images/bsd-userland/](../images/bsd-userland/), a Chimera Linux image; `mise run check-bsd` | In CI as the advisory `bsd-userland` job, when scripts, tests or tool pins change; by hand after changing a script |

- **None of the layers needs a cluster or a real secret.** Config validation renders the configs from throwaway secrets.
- **The static layers can't see a running system.** A mocked provider, a stub tool and a rendered file show the shape of a change, not what a real host or cluster does with it.

## 2. What a change must pass

| Rule | Enforced by |
|---|---|
| Every change passes `scripts/check` and `bats tests/scripts` | `mise run pre-push`, which runs both in parallel: from the git pre-push hook, and in CI |
| The pre-push hook is installed when you enter the repo in a shell with `mise activate` | The `enter` hook in [mise.toml](../mise.toml), which runs `scripts/pre-push --install` |
| The hook checks what is pushed, not what is in the working tree | [scripts/pre-push](../scripts/pre-push), which runs the task on a copy of each pushed commit's files |
| CI runs the same task on every pull request and on `main` after each merge | [.github/workflows/check.yaml](../.github/workflows/check.yaml) |

- **While working, run the part that covers the change:** `scripts/check --only <name>`, or `bats tests/scripts/<file>.bats`. The hook runs the full set, so don't run it by hand before each commit.
- **A push is never made with `--no-verify`.** If the hook fails, fix the cause.
- **A change to what a host or cluster runs is proven live by a run,** which only a person starts and which the layers above can't replace:
  - `ansible/`: the playbook against a host, twice. The second run reports `changed=0`.
  - `topology/`, `tofu/`, `talos/`: `scripts/tofu <cluster> plan`.
  - anything Flux applies: the sync on the cluster that runs it.
- **A push that turns on policy enforcement, or narrows the core security set, reaches a cluster only once that cluster has every allow it needs.** Flux applies its layers one after another, so an allow in a later layer arrives too late. Flux can't reach DNS or the API server without the core set. See [networking/network-policies.md](networking/network-policies.md) and [bootstrap.md](bootstrap.md#5-running-it-again-and-recovery).

## 3. Principles

| Rule | Enforced by |
|---|---|
| A fix comes with a test that fails without it | Review |
| A test asserts the reason for a failure, not only the exit code | Review |
| A test that is meant to catch a fault is shown to catch it | Review |
| A test checks behaviour, never code structure | Review |

- **How to follow them,** with the pitfalls of bats, bash and mocked providers: [docs/test-writing-guide.md](../docs/test-writing-guide.md).
- **No test has a metric as its subject,** and none asserts what one cluster or app was configured to do. The `alert-rules` check holds the alert rules instead.

## 4. What the checks guard

One file per check in [scripts/check.d/](../scripts/check.d/); each file's header says what it holds. The ones whose reason isn't obvious:

- **Two checks depend on each other.** `.gitleaks.toml` skips `*.sops.yaml`. That is safe only because `sops-encrypted` fails on any value SOPS should have encrypted but didn't. Don't remove or loosen one without the other.
- **`sops-encrypted` looks at untracked files too** (those `check_files` lists), so a new `*.sops.yaml` that isn't fully encrypted blocks the pre-push hook until it is.
- **`gitleaks` scans the whole working tree,** git-ignored folders included (`gitleaks dir .`). Keep rendered charts and other scratch output outside the repo.
- **`talosctl validate` doesn't compile CEL.** A `KubeAuthenticationConfig` with a broken claim expression passes it, and kube-apiserver then refuses to start. `talos-validate` therefore runs kube-apiserver offline on the rendered config, in a container.
  - It passes only on a line that the checked step itself writes. A line logged earlier, such as an etcd dial, passes a broken config.
  - Files go into the container with `cp`, not a bind mount: CI's Docker daemon can't see the runner's `/tmp`.
  - The cleanup kills the container before removing it, because `rm -f` waits for a SIGTERM that kube-apiserver ignores.
  - Without podman or Docker the container step skips with a note.
- **`substitution` guards Flux's postBuild substitution,** which blanks any `${NAME}` that `cluster-vars` doesn't hold. It fails on such a reference unless the object carries `kustomize.toolkit.fluxcd.io/substitute: disabled`. The known names are the keys `scripts/render-cluster-vars` writes and those of `kubernetes/clusters/base/*-vars.yaml`. A name with a default, `${NAME:-x}`, is fine. The unbraced `$labels` in an alert template isn't touched by Flux.
- **`alloy-syntax`, `alertmanager-config` and `alert-rules` check what the overlays build,** not the source files: each runs `kustomize build` and reads the labelled ConfigMaps and `PrometheusRule`s from the output.
  - `alloy-syntax` runs `alloy validate` on each ConfigMap labelled `autark8s.org/alloy-config: "true"`, written out as one directory the way `alloy run` combines the files. It catches a reference to a component no file defines.
  - `alertmanager-config` runs `amtool check-config` on each key of a ConfigMap labelled `autark8s.org/alertmanager-config: "true"`, one tenant's config per key.
  - `alert-rules` holds every alert to the [guidelines](observability/alerting.md#1-guidelines), and runs `promtool check rules` on each rule, or `lokitool rules lint` on a rule labelled `autark8s.org/ruler: loki`.
- **`lb-pools` compares the address blocks across layers:** the topology, the pool inputs a cluster's folder builds, the pools `flux-operator build rset` renders, the L2 policy and Cilium's values, and the `EnvoyProxy`'s Service labels against the pools' selector. A cluster with no block is never rendered, because the CLI fails on an empty input.
- **`storage-classes` keeps a cluster's TopoLVM files in step with its topology:** `scripts/render-storage <cluster> --check` passes, and the folder's `kustomization.yaml` lists the rendered files. Without the second half, rendered files that nothing applies would pass. See [storage/topolvm.md](storage/topolvm.md).
- **`dashboards` reads every file under `dashboards/`** as a dashboard in either of Grafana's forms, classic (`uid`, `title`) or a resource (`metadata.name`, `spec.title`). Both values must be non-empty strings, and no uid may appear twice.
- **`editorconfig` checks every file against `.editorconfig`:** UTF-8, LF, a final newline, no trailing whitespace, spaces not tabs. Indent size isn't checked, because Markdown lists, continuation lines and vendored files align to other widths.
- **`tofu-validate` runs `tofu init -backend=false` and `tofu validate` on every root in `tofu/clusters/`,** each with its own `TF_DATA_DIR` and `-lockfile=readonly`, and one shared provider cache per run. It catches a root that passes a module an input it doesn't take. It can't catch wrong provider wiring in a root, such as one host's provider for every VM.
- **`network-agreement` compares two derivations of the network rules:** the topology module, run through the test-only root `tofu/tests/network` over the real `topology/`, and the bash rules in `scripts/lib.sh`. Both print sorted lines, and a difference prints both sides. Its fixtures break a copy of `lib.sh` with `sed` and name only the lines that rule changes: a `sed` that matches nothing fails the test, and so does one that matches a second rule.
- **Deliberate exceptions:**
  - `kustomize` skips a folder with no `kustomization.yaml`, and `base` folders, which are components, not overlays.
  - kubeconform skips `CustomResourceDefinition` (`kubeconform_manifests` in `scripts/lib.sh`): the API server validates those.
  - The SOPS metadata block is dropped before kubeconform.
  - `ansible-lint` runs with `--offline`, so it never installs `ansible/requirements.yml` itself. `mise run ansible-deps` does.

## 5. What the tests cannot show

- **Mocks and stubs pin a shape,** and only a real run shows what a provider, a kernel or a tool does with it: a libvirt attribute's canonical form, a stub's output against a tool's, a firewall rule against real packets.
- **The activation of the network role, the storage role's apply steps and the install playbook's install and reboot** are tested against stubs and scenarios. A real host is their only proof.
- **The public-address path** is proven by [scripts/prove-public-reply](../scripts/prove-public-reply) on a running cluster: it captures both NICs of the lease holder and of each node behind the Service, and prints `PASS` or one line naming what failed. Its bats test replays captures through stub tools. See [public-address-not-answering.md](../docs/troubleshooting/public-address-not-answering.md).
- **The SSH unlock at early boot** is proven by hand on a real host ([host-boot-and-unlock.md](../docs/troubleshooting/host-boot-and-unlock.md)). The test of `scripts/unlock` types into a stub prompt.
- **A container's lifecycle hook** runs only live: no check runs a chart's `postStart` against its image.
- **An app overlay no cluster lists isn't built,** because the `kustomize` check builds what the cluster folders list.
- **Ansible collections** are pinned by version only: `ansible-galaxy` checks no checksum.
