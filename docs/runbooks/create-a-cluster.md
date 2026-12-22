# Creating a cluster

- **The goal:** a new cluster that Flux manages.
- **Triggered by:** a new environment or workload that needs a cluster of its own.

This is one more cluster in a repo that is already your own: the keys, the state bucket, the DNS zone and the settings Flux syncs from are set up as [the quickstart](../quickstart.md) says (sections 2, 4 and 5), and `autark8s doctor admin` passes. The facts the steps below share with it are there; this page is the order in which a new cluster uses them.

Run every command from the repo root. Steps marked **(person)** create or decrypt [secrets](../concepts/secrets.md), or change an outside account, so a person runs them.

## 1. The topology and the hosts

The cluster's file says which hosts its VMs run on, and that decides what each host is given ([hosts, clusters and nodes](../concepts/hosts-clusters-and-nodes.md)).

1. **A host the repo doesn't know:** [describe-a-host.md](../procedures/describe-a-host.md) writes its host file.
2. **The cluster (person),** with `.sops.yaml` current (`autark8s secret sync --check`): `autark8s cluster add <cluster> --host <host> --api-hostname k8s.<cluster>.<dns.infra.zone> …` writes every part of it in one run; `cluster sync` makes the cluster's DNS from `dns` in `autark8s.yaml` ([DNS](../project/dns.md)). `topology/clusters/<cluster>.yaml` gets the next free cluster ID, each `--host` under `hosts`, and one control plane node on the first. Add at least one worker to it, as [the quickstart](../quickstart.md#3-describe-the-cluster) shows in step 3.3: without one the bootstrap stops at the Flux Operator, which has no node to run on ([docs/project/topology.md](../project/topology.md) has every field). The command also writes the Kubernetes folder ([docs/project/kubernetes.md](../project/kubernetes.md#making-a-clusters-folder)), the OpenTofu root with its state bucket ([docs/project/opentofu.md](../project/opentofu.md#making-a-clusters-root)), and the cluster's [secrets](../../design/secrets.md): its age key and Flux deploy key in `talos/<cluster>/bootstrap.sops.yaml`, its [Talos](../concepts/talos-linux.md) secrets, and its state passphrase. It sets the cluster's age recipient in `autark8s.yaml` and gives the cluster its rule in `.sops.yaml`. The state bucket is the project's default unless the `--state-s3-*` flags name another.
3. **A cluster on more than one host, or with a public address,** on a [vSwitch](../concepts/networks.md): [put-a-cluster-on-a-vswitch.md](../procedures/put-a-cluster-on-a-vswitch.md). At Hetzner, follow the [Hetzner vSwitch guide](../procedures/hetzner-vswitch.md).
4. **The generated files:** after each edit of the topology, `autark8s cluster sync <cluster> --files-only` writes them. A refusal names the node and the disk.
   - `cluster-vars.yaml` and `lb-pools.yaml` in `kubernetes/<cluster>/`, and in `kubernetes/settings/`, `observability-vars.yaml`, the ingest every cluster sends to, and `repo-vars.yaml`, the repository Flux syncs from.
   - `kubernetes/<cluster>/controllers/generated/`, which lists TopoLVM with its storage classes when a node has a data disk. For a default class, [add a patch](../../design/storage/storage-classes.md#4-the-clusters-default-class), or let each app set a class.
5. **The providers' lock file:** `tofu -chdir=tofu/clusters/<cluster> init -backend=false` writes `.terraform.lock.hcl`, which `mise run check` needs. Commit it.
6. Check that the VMs fit, and that the generated files are current: `autark8s check --only topology-schema --only host-capacity --only cluster-files --only kustomize`, and `autark8s host capacity` shows how much of each host the VMs take. Commit.
7. **Each host:** a new one is installed with [install-a-host.md](../procedures/install-a-host.md). One that already runs gets the cluster's bridge, and its API proxy the cluster's API name, with `autark8s host configure <host> --apply`. The apply below reaches the new control planes through that proxy.

## 2. The cluster's secrets

1. **The deploy key (person),** which [Flux](../concepts/flux-and-the-three-layers.md#the-deploy-key) reads the repository with: add the public key `cluster add` printed to your repository as a read-only deploy key named `flux-<cluster>` ([the quickstart](../quickstart.md#3-describe-the-cluster), step 3.1).
2. **The [state's](../concepts/opentofu-roots-and-state.md) credentials (person):** fill in `tofu/clusters/<cluster>/backend.sops.yaml` with the `sops edit` command `cluster add` printed, as [the OpenTofu page](../project/opentofu.md#the-credentials) says.
   - **With `dns.providers`:** each DNS provider has its credentials in `dns/<provider>.sops.yaml` and its driver pinned in `mise.toml`, once for the project, and each cluster using it has its writer credentials in `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`, as [DNS](../project/dns.md#the-clusters-records-and-certificates) says. Sync writes no `external-dns`, ADI bridge or `letsencrypt-dns01` until that file exists. If the cluster uses app zones, set `dns.app_zones` and `dns.writers` in `topology/clusters/<cluster>.yaml` first.
3. **Alloy's writer, and its telemetry credential (person):** every cluster needs one writer, or Alloy doesn't start and Flux never finishes. The observability cluster takes `infra:alloy:write-local`, with no credential. Any other sends to the observability cluster's [ingest](../concepts/the-observability-ingest.md): `autark8s cluster component add <cluster> infra:alloy:write-remote`, and the Secret `alloy-ingest` in `kubernetes/<cluster>/controllers/alloy/`, with the cluster's name as the user ([the observability page](../capabilities/observability.md#6-what-sends-to-the-ingest), section 6). The ingest has to know the same pair: [add-an-observability-tenant.md](add-an-observability-tenant.md) adds the cluster's tenant to the observability cluster as well.
4. **The workloads' secrets (person):** each `*.sops.yaml` the cluster's overlays list gets its values with `sops edit`. List them with `find kubernetes -path '*/<cluster>/*' -name '*.sops.yaml'`.

Commit and push them: Flux reads its secrets from git.

## 3. The apply (person)

From `main`:

```sh
autark8s cluster sync <cluster>
```

- It sets up the S3 backend, with no lock, shows the plan, and asks before it applies it.
- **With `dns.infra.provider`,** it shows the cluster's DNS with the plan, lines starting `dns:`, and makes it first: the infra zone, the API's A record with one address per host that runs a control plane, the app zones and the delegations ([DNS](../project/dns.md)). Without it, it prints the API's record for you to make, and makes the app zones the cluster names.
- The plan only adds the cluster's network, and its VMs as the topology sizes them.
- **Answer no** if the plan changes or destroys anything.

Check: `dig +short <api_hostname>` gives the address of each host that runs a control plane once the record exists.

## 4. The bootstrap

```sh
autark8s cluster bootstrap <cluster>
```

It waits for the API, shows what it would do and asks. On your yes it installs Cilium and waits for every node to be Ready. Then it applies the security policies, installs the Flux Operator, its secrets and the FluxInstance ([design/bootstrap.md](../../design/bootstrap.md#3-the-order-and-why) says what each phase does). From then on Flux applies `kubernetes/<cluster>/` from `main`.

- **It stops before it changes the cluster** when `repo.known_hosts` in `autark8s.yaml` has no key for the repository's host: `autark8s repo host-keys` fetches it. A repository on github.com needs none.
- **A run that stopped halfway** can be run again: each phase leaves alone what Flux manages already.
- **It stops after 10 minutes at the Flux Operator** when the cluster has no worker: add one, run `autark8s cluster sync <cluster>`, then the bootstrap again.
- **A layer that stays unready:** `kubectl -n flux-system describe kustomization <name>` says why. A fetch error usually means the deploy key isn't on the repository, `repo.url` in `autark8s.yaml` is wrong, or the Git host has new SSH keys: `autark8s repo host-keys` shows the difference.

## 5. Check

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl get nodes
flux get kustomizations -A
flux get helmreleases -A
kubectl get pvc -A
kubectl -n kube-system rollout status ds/cilium
kubectl -n kube-system rollout status deploy/cilium-operator
```

For a cluster with `app:arc-runners`, also `kubectl get autoscalingrunnersets -A`: `autark8s-ci-lite` and `autark8s-ci-heavy`, `Running`.

Expected:

- Every node `Ready`.
- Every Kustomization and HelmRelease `True`, the Kustomizations at `main`'s latest commit.
- Every PVC `Bound`.
- Cilium and its operator rolled out.

For a cluster with `infra:envoy-gateway`, also:

- `kubectl get gateway -A`: the Gateway `public` is programmed, with an address from the vSwitch.
- `kubectl get clusterissuer letsencrypt-dns01`: ready.

For the cluster with `app:lgtm`, also:

- `kubectl get certificate -A`: every certificate ready, and each name resolves to the Gateway's address.
- `curl -sI https://grafana.<cluster>.<dns.infra.zone>/`: the response redirects to your provider's sign-in or serves its page, over a certificate from `letsencrypt-dns01`.
- Grafana: sign in through your OpenID Connect provider; the Mimir, Loki and Tempo data sources test green.
- Radar, with `app:radar`: `https://radar.<cluster>.<dns.infra.zone>/` signs you in through the same provider.
- The dead man's switch URL in `alertmanager-dead-mans-switch` receives a ping about every minute.
