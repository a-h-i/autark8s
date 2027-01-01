# One `autark8s` command: design

Status: approved (date not recorded)

**Guided by:** [the project model](../../the-project-model.md): what you state, what follows from it, and what acts. Each rule below applies it to the CLI.

## Architecture

### Noun first

The target tree includes the proposed `host sync` and project `sync` from [iteration 8](#8-host-and-project-sync-443). Every command is `autark8s <noun> <verb>`. `autark8s <noun> --help` lists what can be done to one thing, as a flow reads. The project is the root noun: its verbs sit at the top.

```text
autark8s
  init | update | check | doctor | sync
  repo       set | host-keys
  admin      add | remove | check
  host       add | pull | install | configure | update | reboot | unlock | sync | capacity | prove
  vswitch    add
  cluster    add | sync | bootstrap | kubeconfig | talosconfig | tofu | patch | component | prove
  secret     new | sync
  hetzner    host … | vswitch … | keys | auction init | auction list | auction watch
```

- **No colon command shapes.** `add cluster:talos`, `admin add:age` and the like go. A component's id keeps its colon (`infra:topolvm`): it is a value, not a command.
- **A verb that makes a thing makes all of it.** `cluster add` writes every part of a cluster in one run: what the four `add cluster:*` commands, the four `*-init` scripts and the secret skeletons write today. `host add` makes the host's LUKS passphrase.
- **A change to a thing that exists is its own verb.** For example `cluster patch add <cluster> <name> [--role <role> | --pool <pool>]`, or `--node <vm>`, writes a Talos patch that changes nothing until it is edited, where the topology says.
- **Render steps are not commands.** `cluster sync` renders what the topology entails ([below](#what-the-topology-entails)), and `component add` what it needs; a command that changes an age key rewrites `.sops.yaml` and, from iteration 3, re-encrypts the secrets itself.
- **An old name goes with the iteration that replaces it.** No alias is kept: the iteration that brings a command removes the old command or script it replaces, and changes every caller, test and doc in the same change.
- **A proof is `<noun> prove <proof>`.** A proof tests the live host or cluster, where `check` reads the project's files: `host prove mirror <host>`, `cluster prove public-reply <cluster> <hostname>`. `autark8s <noun> prove --help` lists a noun's proofs, and a new one is another subcommand.
- **Escape hatches stay.** `cluster tofu <cluster> -- <args>` runs tofu with the cluster's state, credentials and Talos certificate, for what `cluster sync` doesn't cover. The docs use `sync`.
- **A provider's API is its own noun.** `autark8s-robot` becomes `autark8s hetzner`; another provider gets its own noun when one is added.

### Prompts, flags and confirmation

Every command follows these rules:

1. **Every value has a flag.** A prompt only fills a flag that is missing.
2. **Prompts only in a terminal.** When stdin is not a TTY and a required value is missing, the command fails with an error naming every missing flag at once. A CI job or a script never hangs.
3. **Show first, then change.** A command that changes a machine or a cluster (`host install`, `cluster sync`, `cluster bootstrap`) shows what it would do. In a terminal it then asks; outside one, it needs `--apply`.
4. **A destructive step needs nothing beyond `--apply`.** The dry run names each destructive action, such as wiping a disk, stopping a VM or cancelling a vSwitch, with the host, cluster or vSwitch it touches. `--apply`, or the yes in a terminal, carries out all of it, on every target. No command asks for a typed name or takes `--confirm`: one command acts on several hosts, and one flag says go.
5. **A command that only writes project files** writes them and prints what changed. Git is the undo.

- **One helper serves every command.** It collects every missing flag before it asks for any, so the error outside a terminal names them all; the command prints its plan, and the helper asks for the yes. A test gives it the terminal or not.
- **`--yes` goes.** `update --yes`, which installs the new tools, becomes `--apply`.

### The project's settings

- **The repository** is a `repo:` block of `autark8s.yaml`, set by `autark8s repo set` and `repo host-keys` or by hand:

  ```yaml
  repo:
    url: ssh://git@forgejo.example.com:2222/org/project
    known_hosts:
      - "[forgejo.example.com]:2222 ssh-ed25519 AAAA…"
  ```

  - `kubernetes/settings/repo-vars.yaml` is rendered from it and never edited by hand.
  - The image automation's optional settings are in `kubernetes/settings/image-automation-vars.yaml`, written by hand, until [#430](https://github.com/a-h-i/autark8s/issues/430) settles image automation.
  - `repo set` without a URL takes the checkout's SSH remote.
  - `cluster bootstrap --only security` always applies the policies, so there is no `--force`.
  - `cluster bootstrap` writes `known_hosts` into Flux's `flux-system` Secret. With a `github.com` URL and no `known_hosts`, it uses the GitHub keys the release ships. With another host and no entry for it (`[host]:port` when the port isn't 22), it stops before it changes the cluster.
  - `repo set` fetches the host's keys, prints their fingerprints and asks before writing them: GitHub's from `api.github.com/meta` over HTTPS, others with `ssh-keyscan`, which trusts the first key it sees. `repo host-keys` fetches them again and shows what differs; `--check` fails on a difference. Either leaves exactly its host's keys in the list.

- **A cluster's OpenTofu state** is the cluster's own, as each cluster's tofu root already holds it. `autark8s.yaml` keeps an optional project default, so a second cluster isn't asked again:

  ```yaml
  state:
    default:
      s3:
        bucket: example-tofu-state
        endpoint: https://s3.region-1.example.com
        region: region-1
  ```

  - A backend is one key named after it, its fields under it. `s3` is built; another (`pg`, `http`) is added beside it when a project needs it.
  - The backend's credentials stay in the cluster's `backend.sops.yaml`, their keys per backend.
  - Moving an existing cluster's state to another backend needs `tofu init -migrate-state`; no command does it yet.

### Sync

`cluster sync <cluster>` brings a cluster in line with its files: it renders the cluster's variables and storage files, runs `tofu plan`, shows the plan, and applies on the operator's yes (or `--apply`). Syncing hosts, and the whole project, is designed when it is built ("Iterations", below): a host runs VMs of several clusters, so a host's changes are not one cluster's alone.

### What the topology entails

- **The topology is the source.** What follows from a cluster's topology files is derived by `cluster sync`, on every run, not once when the cluster is made. A changed cluster is another sync: its dry run shows what the change entails, and `--apply` writes it.
- **A local data disk means TopoLVM.** A cluster with a node that has `data_disks` runs TopoLVM: `sync` lists it and renders its storage files, renders them again when the disks change, and removes both when the last disk goes. No command adds TopoLVM by hand. Network storage, such as Ceph, is designed when it comes.
- **What is derived lives in a generated file.** Each cluster has one generated kustomization, `kubernetes/<cluster>/controllers/generated/kustomization.yaml`, with the storage files beside it, listed once by its own `controllers/kustomization.yaml`. `sync` rewrites only generated files: that folder, the cluster's variables and address pools, and the ingest's settings. `check` fails when one is stale. The cluster's own kustomization stays the adopter's. v0.2.0's snapshot moves TopoLVM's entries out of a project's kustomization into it.
- **Removing TopoLVM is a stated change.** A topology without a data disk says TopoLVM goes. The dry run names the removal; when it can read the cluster and finds TopoLVM volumes, it lists them with a warning to make sure no valuable data is left on them before Flux applies the change from `main`.
- **The files need no cluster.** `sync --files-only` writes them from the topology alone, in the `repo` role too. `sync` writes them whether or not the apply succeeds.
- **The topology is written by hand.** `cluster add` and `host add` write their starter files; commands that shape it further, a VM carved from a host and edited or removed, come after these iterations ([#464](https://github.com/a-h-i/autark8s/issues/464)) and work beside hand edits.

### Where the tools come from

- The CLI carries the versions of the tools it runs, in the starter's `mise/autark8s.toml`. `init` and `update` write it to the project's `.mise/autark8s.toml`, which `mise.toml` includes, so `mise lock` covers every tool `autark8s` runs. A tool the project pins in its own `[tools]` wins.
- The `autark8s-tools` archive goes: once the scripts are commands it has nothing to deliver. The tool list moves into the CLI.
- `autark8s` puts the project's mise-pinned tools on its PATH when it runs them, as `lib.sh` does today.
- `autark8s check` embeds shell checks from `cli/internal/check/home/check.d/`. Iteration 9a registers the Go topology check alongside them. Both kinds use the same discovery, selection and reporting rules.

### Secrets

The rules the scripts keep move into Go unchanged:

- A decrypted value is written only under the runtime folder (`XDG_RUNTIME_DIR`, on tmpfs or the macOS RAM disk), mode 0600 in a 0700 folder, and removed when the command ends.
- A value reaches a tool on stdin, never on a command line. A Secret is applied server-side, so no value lands in a `last-applied-configuration` annotation.
- A command that makes a secrets file refuses to replace one that exists, and writes a temporary file beside it before moving it into place.

### One release

Every iteration ships in one release, **v0.2.0**. Each iteration removes the commands and scripts it replaces, so `main` mixes old and new flows until the last one; its checks and tests pass at every commit. An adopter only ever sees a release, cut from its own release branch.

- **`update` moves a project across.** Each iteration that changes a file an adopter holds adds its step to v0.2.0's snapshot, in order: the old command names in the starter files (the `admin check:*` tasks in `mise.toml`, the header comments of `autark8s.yaml` and `.sops.yaml`), the `autark8s-render-storage` comment `component add` writes, TopoLVM's entries into the generated kustomization, the `state:` block, `REPO_SYNC_URL` into `repo:`, the `include` and the archive.
- **`generate` goes.** `update` does not bring back a deleted starter file; it comes back from git, or from the starter files of the release the project pins.
- **A release candidate** runs v0.2.0's snapshot, so a project can try an iteration before the release.
- **Breaking:** every renamed command and every removed script gets its line in the release's `## Breaking`.

## What must keep holding

- A project stays editable by hand.
- Root and secrets stay at least as strict as they are now. A destructive step is shown in the dry run before `--apply` runs it.
- Flux verifies the Git host's key; nothing turns host-key checking off.
- The cluster's own Git source stays read-only.

## Out of scope

- **Image automation pushing over SSH** ([#430](https://github.com/a-h-i/autark8s/issues/430)), and whether a push URL survives beside `repo.url`: settled when #430 is shaped.
- **A `cluster state move` command** for moving state between backends.
- **Commands that shape the topology** ([#464](https://github.com/a-h-i/autark8s/issues/464)): a VM declared in a cluster and carved from a host's resources, edited and removed, beside hand edits.
- **A desktop app that drives the CLI** ([#131](https://github.com/a-h-i/autark8s/issues/131)).

## Iterations

The order they are built in, and the rules each one follows.

- **The order follows the first flow:** `init`, a host, a cluster, its VMs, its bootstrap. Hetzner and the wider sync aren't on it, so they come last.
- **One release:** every iteration ships in v0.2.0. Each iteration removes the commands and scripts it replaces, and changes their callers, tests and docs; no alias is kept.
- **Each iteration changes the docs it affects:** the runbooks and procedures it touches name the new commands, and `docs/cli/autark8s.md` is regenerated.
- **Each iteration that changes a file an adopter holds** adds its step to v0.2.0's snapshot, with a test from a project made at v0.1.0.
- **Each iteration fixes the [#374](https://github.com/a-h-i/autark8s/issues/374) findings in the code it moves.**
- **Nothing here proves a command on a live host or cluster.** The tests are static; an iteration that reaches a machine says which run on a real host or cluster it needs.

### 1. Conventions and the rename ([#436](https://github.com/a-h-i/autark8s/issues/436))

- **Holds:** The shared helper for prompts, flags and `--apply`; the existing commands noun-first: `host add`, `vswitch add`, `admin add` (a name and at least one of `--age`, `--ssh`), `admin check`, `admin remove`; the old names removed; `update --yes` becomes `--apply`; v0.2.0's snapshot step that rewrites the old names in a project's `mise.toml` tasks and in the header comments of `autark8s.yaml` and `.sops.yaml`.
- **Done when:** `autark8s admin add` outside a terminal fails naming every missing flag, and with them writes the keys and `.sops.yaml`; no old name is left in the CLI, the scripts that call one, the tests or the docs; a project made at v0.1.0 updates to names that exist.

### 2. Host verbs ([#437](https://github.com/a-h-i/autark8s/issues/437))

- **Holds:** `host install`, `configure`, `update`, `reboot` (the playbooks `autark8s-ansible` runs, `storage` folded into `configure`), `host unlock`; several hosts per command and a dry run by default ([#130](https://github.com/a-h-i/autark8s/issues/130)); the inventory's failure fails the command ([#417](https://github.com/a-h-i/autark8s/issues/417)); `host add` makes the LUKS passphrase; `autark8s-ansible`, `autark8s-unlock` and `autark8s-host-luks-init` removed.
- **Done when:** `host configure a b` shows a dry run of both hosts and changes nothing without `--apply`; a broken inventory exits non-zero; a new host's `host_vars` secrets hold its passphrase; a run on a real host.

### 3. `cluster add`, all in one ([#438](https://github.com/a-h-i/autark8s/issues/438))

- **Holds:** One command writes the cluster's topology, Talos, tofu and Kubernetes folders, its age key, Talos secrets, state passphrase, deploy key and secret skeletons; the state backend per cluster with `state.default`; the runtime folder and the secret rules in Go; a command that changes an age key re-encrypts the secrets (`sops updatekeys`, and `sops rotate` when it removes one); v0.2.0's snapshot step for the `state:` block; `add cluster:*`, `cluster add:age`, `state set` and the four `*-init` scripts removed.
- **Done when:** `cluster add` with flags only writes a cluster that `autark8s check` passes; asked in a terminal, it prompts for the same values; a second cluster takes the project default; a project made at v0.1.0 gets `state.default.s3`.

### 4. Cluster access and a first sync ([#439](https://github.com/a-h-i/autark8s/issues/439))

- **Holds:** `cluster talosconfig`, `kubeconfig`, `tofu`; `cluster sync`: the cluster's variables and storage rendered, `tofu plan` shown, applied on yes; TopoLVM listed or removed by the cluster's data disks, in the cluster's generated kustomization, and its removal named in the dry run, with the TopoLVM volumes the cluster still holds; `component add` stops writing the `autark8s-render-storage` comment, and v0.2.0's snapshot rewrites it and moves TopoLVM's entries into the generated kustomization; `autark8s-talosconfig`, `autark8s-kubeconfig`, `autark8s-tofu` and the two render scripts removed.
- **Done when:** `cluster sync` on an unchanged cluster renders nothing new and shows an empty plan; after a topology edit it shows the change and applies it with `--apply`; a data disk added lists TopoLVM and renders its files, and the last one removed names TopoLVM's removal in the dry run.

### 5. The repository and bootstrap ([#440](https://github.com/a-h-i/autark8s/issues/440))

- **Holds:** `repo set`, `repo host-keys`; the `repo:` block; `repo-vars.yaml` rendered; the platform pulled and verified in Go; `cluster bootstrap` in Go, with `known_hosts` from `repo:` and the GitHub fallback ([#429](https://github.com/a-h-i/autark8s/issues/429), [#415](https://github.com/a-h-i/autark8s/issues/415)); v0.2.0's snapshot step moving `REPO_SYNC_URL` into `repo:` and the image automation's settings into a file of their own; `autark8s-cluster-bootstrap` removed.
- **Done when:** A cluster bootstrapped from the dev platform's Git service (a release candidate) syncs; with no entry for its host, the bootstrap stops before it changes the cluster; a github.com project needs no `known_hosts`; `repo host-keys --check` fails on a changed key.

### 6. The rest of the tree ([#441](https://github.com/a-h-i/autark8s/issues/441))

- **Holds:** `check` (the checks embedded), `doctor`, `secret new`, `secret sync`, `cluster patch`, `cluster component`, `cluster prove public-reply`, `host capacity` and `host prove mirror`; `cluster sync` writes the Kubernetes CA certificate; the scripts it replaces and the `sops` noun removed.
- **Done when:** Every runbook and procedure but the Hetzner tabs runs with `autark8s` alone.

### 7. `hetzner` ([#442](https://github.com/a-h-i/autark8s/issues/442))

`hetzner host rescue` previews changes without `--apply`, even in a terminal. The separate `--last` read reports historical activation evidence without checking admin keys or establishing current state or SSH trust. A hardware reset can stop every workload. Require explicit `--reset --apply` and Robot confirmation of the selected number, IPv4, active Linux rescue and exact admin fingerprints. Never retry a write automatically.

`hetzner host reset` uses the same server identity checks and hardware reset confirmation. It leaves boot settings alone. Preview and apply both refuse pending or uncertain Robot boot modes. Only `--apply` can request a reset after a fresh check. Acceptance establishes neither disk boot nor unlock.

- **7a:** [Host list and status](iterations/7a-hetzner-host-reads.md) use strict workstation key checks. Unknown or changed keys give unreachable without retry.
- **7b:** [Host creation and Robot names](iterations/7b-hetzner-host-add-name-scenarios.md) share the hardware reader and check identities before renaming.
- **7c:** [Admin SSH keys](iterations/7c-hetzner-keys-scenarios.md) are compared by fingerprint. Apply adds missing keys and stops at the first unconfirmed addition.

- **7e:** [vSwitches](iterations/7e-hetzner-vswitch-scenarios.md) keep local declaration offline. Explicit import, inspection, exact membership sync and immediate cancellation replace the last Robot script commands. See the [operator guide](../../../docs/procedures/hetzner-vswitch.md).
- **Done when:** The Hetzner tabs of the runbooks run with `autark8s` alone.

### 8. Host and project sync ([#443](https://github.com/a-h-i/autark8s/issues/443))

- **Holds:** Designed when it is reached: what syncing a host, and the whole project, shows and changes.
- **Done when:** Set when it is designed.

### 9. The archive goes ([#444](https://github.com/a-h-i/autark8s/issues/444))

[Iteration 9a](https://github.com/a-h-i/autark8s/pull/972) generates `hosts.yaml` in the temporary Ansible inventory directory. The CLI validates topology before rotating install passphrases or starting a playbook. An explicit `ANSIBLE_INVENTORY` bypasses generation and retains project host selection. There is no public inventory command.

The [auction commands](auction.md) have merged. The [migration sequence](migration.md) removes the Python watcher together with the tools archive and covers dependency pins, Renovate and upgrade tests.

- **Holds:** `autark8s-tools/bin/` and `lib/` gone; the [auction iteration](auction.md) complete; the tool list moved out of `autark8s-tools/`; the archive out of the release; v0.2.0's snapshot step removing the archive from `mise.toml` and moving the `include`; `## Breaking` for every renamed command and removed script.
- **Done when:** A project made by `init` has no `autark8s-tools` download; a project made at v0.1.0 updates to one that installs and passes `autark8s check`; no runbook, procedure or the quickstart names an `autark8s-*` script.
