# Bootstrap

What must exist in a new cluster before Flux can run, why it is installed in the order it is, and how Flux takes it over. The steps to run are in the [create a cluster](../docs/runbooks/create-a-cluster.md) runbook; this page is the reasoning.

## 1. The rules

| Rule                                                                                               | Enforced by                                                                                                   |
| -------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| The bootstrap installs exactly what Flux will manage: the same chart version, values and manifests | `autark8s cluster bootstrap`, which reads them from the Flux manifests and names no version or URL of its own |
| The bootstrap leaves alone what Flux already manages, except the policies with `--only security`   | The command: each phase checks for Flux's objects first                                                       |
| The deploy key and the cluster's age key never enter git in plain text                             | The command applies them from memory; in git they exist only encrypted ([secrets.md](secrets.md))             |
| Flux trusts only the host keys the project names, or GitHub's for a github.com URL                 | The command, which stops before it reaches the cluster when the repository's host has no key                  |

## 2. Choices

- **A command installs these three, not OpenTofu and not Talos.**
  - The versions and values have one home, the Flux manifests. A Helm release in OpenTofu's state would be a second copy to keep in step, and a second owner of what Flux manages.
  - Talos can apply a manifest from the machine config, but removes what it applied once the manifest leaves the config, which is exactly the handover.
- **Flux is installed through the Flux Operator, not `flux bootstrap`.** The repo uses the operator's ResourceSets, and starting with it avoids a migration later.
- **No separate first Flux layer for the policies.** The bootstrap applies the one folder a new cluster needs, so the three layers stay as they are.
- **Flux reads the repo with a read-only deploy key.** Applying the repo never needs to write to it. The key's public half is kept readable beside the encrypted private half, so anyone can check it against the Git host without a key.
  - A cluster that runs image automation does commit to the repo. It pushes through a second source with a credential of its own, and this key stays read-only ([image automation](../docs/capabilities/image-automation.md)).

## 3. The order, and why

A cluster that Talos has just started has an API server and nothing else: no pod network, so no pod can run, Flux included. `autark8s cluster bootstrap <cluster>` installs three things, each needed by the next.

1. **Cilium** (`--only cni`). Nothing schedules without a pod network.
   - Installed with `helm`, with the chart version and values from the Flux manifests in `controllers/cilium/` and `<cluster>/controllers/cilium/`.
   - Only the agents are waited for, and every node being Ready: under default deny the chart's other pods can't become ready before the next phase.
2. **The core network policies** (`--only security`). Every pod is in default deny from the moment Cilium runs, so without them no pod reaches DNS or the API server, Flux included ([networking/network-policies.md](networking/network-policies.md#3-where-an-allow-lives)).
   - It applies `<cluster>/configs/security`, or `configs/security` for a cluster without its own. Never the whole `configs` layer: its other objects need CRDs that only Flux's `infra-controllers` installs.
   - The manifests are rendered as Flux renders them, with `cluster-vars` and the settings of `kubernetes/settings/*-vars.yaml` substituted.
3. **Flux** (`--only flux`), through the Flux Operator, because the repo uses the operator's ResourceSets.
   - The namespace `flux-system` is created first, with the label `autark8s.org/api-server-access: "true"`: that is the operator's only way to the API server until the FluxInstance installs Flux's own policies.
   - Two Secrets are applied from `talos/<cluster>/bootstrap.sops.yaml`: `flux-system`, with the deploy key and the Git host's keys (§6), and `sops-age`, with the cluster's age key.
   - The operator's chart and the cluster's FluxInstance both come from `kustomize build kubernetes/cluster`, with the Components the cluster's `<cluster>.autark8s.yaml` lists and `cluster-vars` and the settings substituted as Flux does.

## 4. The handover to Flux

Flux then applies everything from git, including what the bootstrap installed.

- **Flux adopts, and nothing should change.** The bootstrap installed the same versions and values, so Flux's first reconcile of Cilium, the policies and its own FluxInstance has nothing to alter.
- **The policies are applied under Flux's field manager.** Flux keeps other managers' fields when it adopts an object, so a field later removed from git would otherwise stay in the cluster for good.
- **The FluxInstance is applied as committed.** Flux would undo any change the bootstrap made to it.
- **Flux and the operator then upgrade themselves** from git: Flux's version is in the FluxInstance, the operator's in its ResourceSet.
- **The two Secrets stay outside Flux.** A rebuilt cluster gets them again from the bootstrap.

## 5. Running it again, and recovery

- **Every phase can be re-run,** alone or together. A phase whose objects Flux already manages does nothing: a re-run from another checkout would otherwise overwrite what Flux applied, without any conflict to warn of it.
- **A cluster that has lost DNS or the API server can't repair itself,** since Flux needs both to fetch the fix. `autark8s cluster bootstrap <cluster> --only security` applies the core policies again, even those Flux manages. Run it from a checkout of what Flux follows. A run of every phase leaves them to Flux, and says so.
- **So a change that narrows the core policies must reach a running cluster only after the allows it needs.**

## 6. The Git host

- **The URL is `repo.url` in `autark8s.yaml`.** `autark8s cluster sync` renders it into `kubernetes/settings/repo-vars.yaml`, which Flux substitutes from. The bootstrap stops when the two differ.
- **The host's keys are `repo.known_hosts`,** `known_hosts` lines, so a person can read and edit them. `autark8s repo set` and `autark8s repo host-keys` fetch them: GitHub's from its API over HTTPS, and another host's with `ssh-keyscan`, whose answer nothing vouches for. So the command shows the fingerprints and asks.
- **After either command the list holds exactly the keys of the host in an `ssh://` `repo.url`.** Flux takes the first key of each type that matches, so a pattern or an old line left there could keep a leaked key trusted. Every line that goes is listed before the question.
- **A github.com URL needs no keys.** The CLI carries GitHub's, so a new project on GitHub has nothing to set beside its URL.
- **Any other host without a key stops the bootstrap before it changes the cluster.** Flux would otherwise be installed and never sync.
- **The bootstrap owns two keys of the Secret `flux-system`,** `identity` and `known_hosts`, through server-side apply. Other keys in it stay.
