# Quickstart

From an empty folder to a first cluster that [Flux](concepts/flux-and-the-three-layers.md) keeps in line with your repository. The path below uses one server, for one control plane and one worker; [More than one server](#more-than-one-server) says what changes with two or more. Each step is short, and names the page that has the details. The Project pages describe each folder of a project, and the Capabilities pages add what a cluster can do beyond the base.

A project is your own repository ([a project and the platform](concepts/project-and-platform.md)). It holds what is yours: the hosts, the clusters, the settings and the secrets. The platform's parts arrive by version: the `autark8s` CLI and tools, the host collection for Ansible, the [OpenTofu](concepts/opentofu-roots-and-state.md) modules, and the Kubernetes artifact Flux applies. [examples/reference/](../examples/reference/README.md) is a whole project to read beside this page.

## What you need

- **One or more bare-metal servers** you can reinstall, meeting [what the install needs](procedures/install-a-host.md#1-a-system-to-start-from):

  | Resource | Minimum for a first cluster (1 control plane + 1 worker)                                     |
  | -------- | -------------------------------------------------------------------------------------------- |
  | CPU      | `x86_64` with hardware virtualization (KVM) and at least 4 cores / 8 threads                 |
  | Memory   | 32 GiB: the two VMs take 14 GiB, and `host add` keeps 8 GiB for the host                     |
  | Storage  | One SSD/NVMe drive of at least 120 GiB (erased during install; two drives for RAID 1)        |
  | Network  | Public IPv4 address and root SSH access; a private VLAN (vSwitch) if spanning multiple hosts |

  A [host](concepts/hosts-clusters-and-nodes.md) runs AlmaLinux 10, which the install playbook puts on it from whatever Linux it runs.

- **A workstation** with Linux or macOS, bash 5 or later, git and [mise](https://mise.jdx.dev/).
- **A Git repository** for the project, on GitHub or another host that serves it over SSH. Flux reads it with a deploy key.
- **An S3-compatible bucket** for the OpenTofu state, such as AWS S3, MinIO or Hetzner Object Storage.
- **A DNS zone** at any provider with an [ADI driver](project/dns.md#built-in-driver-reference) (AWS Route 53, Azure DNS, Google Cloud DNS, or an RFC 2136 server such as BIND, Knot, PowerDNS, or Technitium).
- **Access to `ghcr.io` from your machine and your clusters.** Each release publishes the platform's Kubernetes artifact and its OpenTofu module package there, under the release's tag, such as `@AUTARK8S_TAG@`.
  - **Your machine also reaches `api.github.com` and `tuf-repo-cdn.sigstore.dev`,** to check a release's signature and that its tag is on `main` or its release branch.
  - **Your clusters also reach `rekor.sigstore.dev`,** where Flux checks the release's signature ([project/kubernetes.md](project/kubernetes.md#how-the-platform-and-your-files-meet)), and more hosts as they take components ([what a cluster reaches outside](concepts/networks.md#what-a-cluster-reaches-outside)).
- **Access from your hosts to their package sources:** `rpm.autark8s.org`, `rpm.grafana.com`, and AlmaLinux's and EPEL's mirrors. dnf picks those mirrors from a list that changes, so they can't be allowed by name.

## 1. Start a project

1. Get the CLI:

   <!-- tabs -->

   **mise** (default)

   ```sh
   mise use -g github:a-h-i/autark8s@@AUTARK8S_TAG@
   ```

   This installs the CLI of the release these docs describe and puts `autark8s` on your `PATH`, with mise activated in your shell (`mise activate`, from [mise's install page](https://mise.jdx.dev/installing-mise.html)).

   **Release archive**

   Get the archive `autark8s-<version>-<os>-<arch>.tar.gz` from [the release](https://github.com/a-h-i/autark8s/releases/tag/@AUTARK8S_TAG@), where `<version>` is the tag without its `v`. Verify it against the release workflow, with the GitHub CLI:

   ```sh
   gh attestation verify autark8s-*-<os>-<arch>.tar.gz --repo a-h-i/autark8s \
     --signer-workflow a-h-i/autark8s/.github/workflows/release.yaml --source-ref refs/tags/@AUTARK8S_TAG@
   ```

   It exits with status 0; anything else, don't run it. The archive holds `bin/autark8s`: put it on your `PATH`.
   <!-- /tabs -->

2. Make the project and install its tools:

   ```sh
   autark8s init my-infra
   cd my-infra
   mise trust && mise install && mise lock && mise install
   ```

   `init` writes `autark8s.yaml` (the project's settings), `mise.toml` and `.mise/autark8s.toml` (the CLI and the tools of its release, pinned), `AGENTS.md` (the rules for coding agents working in the project), `dashboards/` (the dashboards for the CLI's release), the settings under `kubernetes/settings/` and `talos/oidc.yaml` with placeholder values, and makes the folder a git repository. It keeps existing files. To start on a different release, run that release’s CLI. `mise install` installs the CLI and its dependencies, and `mise lock` records each tool's checksum. The second `mise install` is needed: mise keeps a locked `ansible-core` or `prettier` apart from an unlocked one.

3. Set your domain, `dns.infra.zone`, and the certificates' contact address, `dns.acme_email`, in `autark8s.yaml`. `autark8s cluster sync` writes them to each cluster as `DNS_DOMAIN` and `ACME_EMAIL`. Hosts and clusters send their metrics and logs to `https://observability.<your domain>`, the observability cluster, which you build later with [Observability](capabilities/observability.md); until then nothing receives them, and that is fine. If your [ingest](concepts/the-observability-ingest.md) is elsewhere, set `observability.base_remote_url` in `autark8s.yaml` ([Project settings](project/settings.md#observabilitybase_remote_url)).
4. Name the project's repository, which every cluster's Flux syncs from, on the branch `main`:

   ```sh
   git branch -M main
   git remote add origin <the repository's SSH URL>
   autark8s repo set
   ```

   `repo set` takes the URL of the remote, or the one you give it: `autark8s repo set ssh://git@github.com/<org>/<project>`. It shows the fingerprints of the host's SSH keys and asks before it writes both to `autark8s.yaml`. Compare them with the ones your Git host publishes ([the repository Flux syncs from](project/kubernetes.md#the-repository-flux-syncs-from)).

5. Check the machine:

   ```sh
   autark8s doctor admin
   ```

   It checks the `admin` [role](concepts/admin-and-repo-roles.md), and says what is missing to decrypt secrets and run OpenTofu: your age key (its line fails until step 2 makes it), `XDG_RUNTIME_DIR` in memory, `xorriso`. On macOS, `autark8s` makes the in-memory folder itself, a RAM disk, the first time it decrypts a file. [Setting up a workstation](runbooks/set-up-a-workstation.md) has the commands for each: [`xorriso`](runbooks/set-up-a-workstation.md#2-the-root-step-admin), [bash 5 on macOS](runbooks/set-up-a-workstation.md#3-the-tools) and [the folder in memory](runbooks/set-up-a-workstation.md#5-a-folder-in-memory-admin).

## 2. Add yourself as an admin

An admin can decrypt the project's [secrets](concepts/secrets.md) and log in to its hosts.

1. Make your age key, and keep the file private and backed up:

   ```sh
   mkdir -p ~/.config/sops/age
   age-keygen -o ~/.config/sops/age/keys.txt
   ```

   It prints your public key, which starts with `age1`.

2. Add both of your public keys to the project:

   ```sh
   autark8s admin add <your name> --age <age1...> --ssh ~/.ssh/id_ed25519.pub
   ```

   They go into `autark8s.yaml`, and the CLI writes `.sops.yaml` from it: who can decrypt what, by path. Never edit `.sops.yaml` by hand.

[design/secrets.md](../design/secrets.md) says which key opens which file. [Adding an admin](procedures/add-an-admin.md) is the same step for the next person.

## 3. Describe and install a host

1. Write the host's file:

   ```sh
   autark8s host add host-1 --address <public IPv4> --region <region> --read-hardware
   ```

   `--region` is a name of your choosing for where the server is, such as `fsn1.hetzner`; the nodes on the host get it as `topology.kubernetes.io/region`. The command reads the server over SSH as `root` and writes `topology/hosts/host-1.yaml` with its memory, its drives and every CPU shared, and no storage. Leave every CPU shared for this cluster ([Hosts](../design/hosts.md#5-cores) says when to split off `cpus.exclusive`), and add a `storage` block—for a single drive whose `hardware.drives[].id` is `<drive-id>`, the minimal layout is:

   ```yaml
   storage:
     system: { on: <drive-id>, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
     volume_groups:
       vms: { on: <drive-id>, encrypted: true }
   ```

   [Topology](project/topology.md) explains RAID 1 arrays and multi-drive layouts, and [describing a host](procedures/describe-a-host.md) walks through every field.

   It also gives the host its disk passphrase, in `ansible/inventory/host_vars/host-1.sops.yaml`, encrypted to the admins' age keys. Commit it: a lost passphrase loses the host's encrypted drives.

2. Give the hosts their password for the ingest, once for all hosts. [Observability](capabilities/observability.md#the-hosts) has the command. With no observability cluster yet, set a random one: it goes into that cluster's `ingest-htpasswd` once you build it.
3. Install the host and set it up:

   ```sh
   mise run ansible-deps
   autark8s host install host-1
   autark8s host unlock host-1                  # with an encrypted root
   autark8s host pull host-1
   autark8s host configure host-1
   autark8s host reboot host-1
   ```

   Each of `install`, `configure` and `reboot` shows a dry run, then asks before it changes anything. The dry run of `install` prints what it would erase. **The real install erases every drive of the server.** A real install also gives the host a new passphrase: commit `ansible/inventory/host_vars/host-1.sops.yaml` after it. With an encrypted root, the new system waits for its passphrase at every boot: `host unlock` gives it ([an encrypted root](concepts/encrypted-root.md)), and `host reboot` unlocks for you. `host pull` compares the installed host with its file; commit what it changes. [Hosts](project/hosts.md) describes each playbook, and [Installing a host](procedures/install-a-host.md) the whole procedure.

## 4. Describe a cluster

1. State the clusters' DNS in `autark8s.yaml`, once for the project: `dns.infra.zone`, the domain you set in step 1.3, which each cluster's zone goes under, its provider, and the provider's credentials in `dns/<provider>.sops.yaml`. Pin the provider's driver in `mise.toml`. [DNS](project/dns.md) says how. `autark8s cluster sync` then makes each cluster's zone and its API's record.

2. Add the cluster: its topology, Talos, OpenTofu and Kubernetes folders, its keys and its secrets, in one command. Name the S3-compatible bucket that keeps the cluster's OpenTofu state:

   ```sh
   autark8s cluster add <cluster> --host host-1 --api-hostname k8s.<cluster>.<dns.infra.zone> \
     --state-s3-bucket <bucket> --state-s3-endpoint <https URL> --state-s3-region <region>
   ```

   The API's name is below `<cluster>.<dns.infra.zone>`, the zone you set in step 1.3. In a terminal, `cluster add` asks for what you leave out. The first cluster's bucket becomes the project's default, `state.default` in `autark8s.yaml`, so the next cluster needs no `--state-s3-*` flags.

   `cluster add` makes the cluster's age key, which lets it decrypt its own secrets and nobody else's, its [Talos](concepts/talos-linux.md) secrets, the passphrase that encrypts its OpenTofu state, and its Flux deploy key, each encrypted to the admins. Commit them: **a lost passphrase loses the state**. It takes the CLI's own release of the modules and the platform; `--modules` and `--tag` pick another. [Talos](project/talos.md) and [OpenTofu](project/opentofu.md) describe the folders.

3. Add a worker. `cluster add` writes one control-plane node, and Kubernetes keeps ordinary workloads, Flux among them, off control planes: without a worker the cluster never syncs. In `topology/clusters/<cluster>.yaml`, add the pool `workers` under `node_pools`, after `controlplane`:

   ```yaml
   node_pools:
     # controlplane: stays as cluster add wrote it
     workers:
       role: worker
       nodes:
         <cluster>-worker-1:
           host: host-1
           vcpu: 4
           cpu_pool: shared
           cpu_shares: 1024
           memory_mib: 8192
           storage_pool: vms
           system_disk_gib: 20
           ip_last_octet: 11
   ```

   `storage_pool` is a volume group of the host's file. Volumes for stateful apps need `data_disks` on the worker too ([Topology](project/topology.md#node_poolspoolnodesname)).

4. Fill in the credentials it left empty, the bucket's in `backend.sops.yaml`, with the `sops edit` command it prints ([the credentials](project/opentofu.md#the-credentials)). A store that needs no keys needs no `backend.sops.yaml`: delete it. `mise run check` fails on a value left empty.

5. Run the host's setup again: now that the cluster lists the host, it makes the cluster's bridge and, for a control plane, the API proxy the apply in step 6 goes through:

   ```sh
   autark8s host configure host-1
   ```

## 5. Say what the cluster runs

1. `cluster add` wrote the files that follow from the topology: the cluster's name, node network and address pools, the ingest every cluster sends to, and, for a cluster whose nodes have data disks, TopoLVM and its storage classes. After you change the topology, the domain or `observability.base_remote_url`, write them again:

   ```sh
   autark8s cluster sync <cluster> --files-only
   ```

   Every cluster gets Cilium, cert-manager, metrics and Alloy.

2. Say where the cluster sends its metrics and logs. Alloy doesn't start without a writer, and Flux then never finishes, so this step is needed before you have an observability cluster too:

   ```sh
   autark8s cluster component add <cluster> infra:alloy:write-remote
   autark8s secret new --k8s-secret alloy/alloy-ingest \
     kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml username password
   sops edit kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml
   ```

   `username` is the cluster's name, and `password` a random one, such as `openssl rand -hex 32` prints. The observability cluster takes the same pair [once you build it](capabilities/observability.md#6-what-sends-to-the-ingest). The observability cluster itself takes `infra:alloy:write-local` instead.

3. Add the optional parts the cluster needs:

   ```sh
   autark8s cluster component add <cluster> <component>
   ```

   | To get                                    | Add                                                                                                                                                                                                          |
   | ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
   | Shared Envoy Gateway for HTTPS routes     | `infra:envoy-gateway`, and state `dns.providers` in `autark8s.yaml`: `cluster sync` writes external-dns and cert-manager's issuer through ADI ([DNS and certificates](capabilities/dns-and-certificates.md)) |
   | Postgres                                  | `infra:cloudnative-pg`                                                                                                                                                                                       |
   | A secret store, with a path per namespace | `infra:external-secrets`, then `infra:openbao`                                                                                                                                                               |

   `autark8s cluster component add --help` lists them all. Each prints the secrets it needs and the values to change. [Kubernetes](project/kubernetes.md) explains the folder.

4. Check, commit and push:

   ```sh
   tofu -chdir=tofu/clusters/<cluster> init -backend=false
   mise run check
   git add -A && git commit -m "Add the <cluster> cluster" && git push -u origin main
   ```

   `tofu init` writes the root's `.terraform.lock.hcl`, which pins the providers' checksums and which the check needs. Commit it.

## 6. Build the cluster

```sh
autark8s cluster sync <cluster>
```

It decrypts the state's passphrase and the bucket's keys, mints a short-lived Talos certificate, shows OpenTofu's plan and asks. On your yes, the apply creates the VMs on the hosts, boots Talos, forms the cluster and writes the API's DNS record.

## 7. Hand the cluster to Flux

Flux can't install itself, and nothing schedules on a new cluster until it has a network. The bootstrap does what comes in between, once per cluster.

1. Add the cluster's deploy key to your repository, read-only (on GitHub: Settings, Deploy keys), with the title `flux-<cluster>`. `cluster add` printed its public key; it is also in plain text in `talos/<cluster>/bootstrap.sops.yaml`, as `flux_deploy_key_pub_unencrypted`.

2. Run the bootstrap:

   ```sh
   autark8s cluster bootstrap <cluster>
   ```

   It shows what it would do and asks. On your yes it installs Cilium, applies the cluster-wide network policies, then installs Flux with the deploy key, the Git host's keys and the cluster's age key. A second run changes nothing. Without a worker it stops after 10 minutes at the Flux Operator, which has no node to run on: do step 4.3, run `autark8s cluster sync <cluster>`, then the bootstrap again. [design/bootstrap.md](../design/bootstrap.md#3-the-order-and-why) explains the order.

3. Watch Flux take over:

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   kubectl get nodes
   kubectl -n flux-system get kustomizations
   ```

   For the first minute or two `kubectl` may answer that it doesn't know the type `kustomizations`: Flux is still installing it, so run it again. Two nodes are `Ready`, `<cluster>-cp-1` and `<cluster>-worker-1`.

   `infra-controllers` becomes Ready first, then `infra-configs`, then `apps`. If a layer stays unready, `kubectl -n flux-system describe kustomization <name>` says why. A fetch error usually means the deploy key isn't on the repository, `repo.url` in `autark8s.yaml` is wrong, or the Git host has new SSH keys: `autark8s repo host-keys` shows the difference.

From here, a push to `main` is a deploy.

## More than one server

A cluster on several servers needs a private network between them, a [vSwitch](concepts/networks.md), and lists every server as a host. (A cluster on one server needs a vSwitch only for public addresses of its own.) Follow the same steps, with these changes:

1. **Step 3, for each server:** `autark8s host add host-2 …`, its `storage` block, the install and the setup. The hosts' password for the ingest is set once for all of them. Each server needs the memory of its own VMs and the 8 GiB `host add` keeps: one with 16 GiB holds the control plane, but not the worker.
2. **Step 4.2:** give `cluster add` each host: `--host host-1 --host host-2`. The control plane goes on the first.
3. **Step 4.3:** put the worker on the other server, with `host: host-2`. Each further node is one more entry under a pool's `nodes`, with its own name and `ip_last_octet`.
4. **Before step 4.5,** declare the vSwitch, add the cluster to it, and connect the servers in your provider's panel or API: steps 1 to 3 of [putting a cluster on a vSwitch](procedures/put-a-cluster-on-a-vswitch.md). At Hetzner, the CLI connects them ([Hetzner vSwitch](procedures/hetzner-vswitch.md)).
5. **Step 4.5, for each server:** `autark8s host configure host-1`, then `host-2`.
6. **Step 6:** if the sync stays at `talos_machine` for several minutes for a worker on another server, check that the servers are connected on the vSwitch and that no firewall blocks its VLAN, then run the sync again.

With three servers, run three control planes, one on each, so that the API survives the loss of a server ([how many control planes](project/topology.md#node_poolspool)). To add a server to a cluster that already runs, follow [adding a host to a cluster](runbooks/add-a-host-to-a-cluster.md).

## Where to go next

| You want                                               | Read                                                                                                          |
| ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------- |
| Understand every file in your project repo             | [Project](project/README.md)                                                                                  |
| HTTPS for your apps, with DNS records and certificates | [DNS and certificates](capabilities/dns-and-certificates.md)                                                  |
| Dashboards, logs, traces and alerts for every cluster  | [Observability](capabilities/observability.md)                                                                |
| Replicated PostgreSQL clusters beside your apps        | [Postgres](capabilities/postgres.md)                                                                          |
| GitHub Actions runners on your own hardware            | [CI runners](capabilities/ci-runners.md)                                                                      |
| Automatic deploys when container images are pushed     | [Image automation](capabilities/image-automation.md)                                                          |
| Trust an internal or private CA across hosts and pods  | [Trusted roots](capabilities/trusted-roots.md)                                                                |
| People signing in with your identity provider          | [Talos](project/talos.md#oidcyaml-sign-in-to-the-api-servers)                                                 |
| Your first app                                         | [Adding an app](runbooks/add-an-app.md)                                                                       |
| One more cluster, host or admin                        | [Runbooks](runbooks/README.md) and [procedures](procedures/README.md)                                         |
| To find out what is wrong                              | [Troubleshooting](troubleshooting/README.md)                                                                  |
| A server to rent, when you use Hetzner                 | [`autark8s hetzner auction init` then `autark8s hetzner auction list`](cli/autark8s-hetzner-auction-watch.md) |
