# Creating a cluster

- **The goal:** a new cluster that Flux manages.
- **Triggered by:** a new environment or workload that needs a cluster of its own.

This is one more cluster in a repo that is already your own: the keys, the state bucket, the DNS zone and the settings Flux syncs from are set up as [the quickstart](../quickstart.md) says (steps 1 and 3), and `autark8s doctor admin` passes. This page is the order in which a new cluster uses them.

Run every command from the repo root. If a result is not what a step says, stop, and answer no when a command asks. [Troubleshooting](../troubleshooting/README.md) lists its pages by what you see.

## 1. The topology and the hosts

The cluster's file says which hosts its VMs run on, and that decides what each host is given ([hosts, clusters and nodes](../concepts/hosts-clusters-and-nodes.md)).

1. **A host the repo doesn't know:** [describe-a-host.md](../procedures/describe-a-host.md) writes its host file.
2. **The cluster,** with `.sops.yaml` current (`autark8s secret sync --check`):

   ```sh
   autark8s cluster add <cluster> --host <host> --api-hostname k8s.<cluster>.<dns.infra.zone> …
   ```

   - **Add at least one worker** to `topology/clusters/<cluster>.yaml`, as [the quickstart](../quickstart.md#3-describe-the-cluster) shows in item 3: without one the bootstrap stops at the Flux Operator, which has no node to run on ([docs/project/topology.md](../project/topology.md) has every field).
   - **It shows what it will write, and asks:** `topology/clusters/<cluster>.yaml` (next free cluster ID, each `--host` under `hosts`, one control plane node on the first), the Kubernetes folder ([docs/project/kubernetes.md](../project/kubernetes.md#making-a-clusters-folder)), the OpenTofu root ([docs/project/opentofu.md](../project/opentofu.md#making-a-clusters-root)), and the cluster's [secrets](../../design/secrets.md) (its age key and Flux deploy key in `talos/<cluster>/bootstrap.sops.yaml`, its [Talos](../concepts/talos-linux.md) secrets, and its state passphrase). It also adds the cluster's age recipient to `autark8s.yaml` and its rule to `.sops.yaml`. `cluster sync` makes the cluster's DNS from `dns` in `autark8s.yaml` ([DNS](../project/dns.md)).
   - **State bucket:** uses the project's default unless `--state-s3-*` flags name another.
   - **Certificate issuer:** Forgejo, LGTM and Radar use the only entry of `certificates.issuers` in the cluster's file. With several, choose the [default](../project/topology.md#certificatesissuers-which-issuers-a-cluster-runs) with `autark8s cluster issuer default <cluster> <issuer>`.

3. **A cluster on more than one host, or with a public address,** on a [vSwitch](../concepts/networks.md): [put-a-cluster-on-a-vswitch.md](../procedures/put-a-cluster-on-a-vswitch.md). At Hetzner, follow the [Hetzner vSwitch guide](../procedures/hetzner-vswitch.md).
4. **The generated files:** `cluster add` leaves them to the sync. Once the topology says what you want, and after each later edit of it, `autark8s cluster sync <cluster> --files-only` writes `cluster-vars.yaml` and `lb-pools.yaml` under `kubernetes/<cluster>/`, `repo-vars.yaml` (Flux repository) and `generated/observability-vars.yaml` (ingest) under `kubernetes/settings/`, `kubernetes/<cluster>/controllers/generated/` (including TopoLVM and its storage classes when a node has a data disk; for a default class, [add a patch](../../design/storage/storage-classes.md#4-the-clusters-default-class), or let each app set a class), and `kubernetes/<cluster>/configs/generated/` (when the cluster selects `selfsigned`, or has DNS writer files and opted-in ACME issuers). A refusal names the node and the disk.
5. Check that the VMs fit, and that the generated files are current: `autark8s check --only topology-schema --only host-capacity --only cluster-files --only kustomize --only certificate-issuers`, and `autark8s host capacity` shows how much of each host the VMs take. Commit.
6. **Each host:** a new one is installed with [install-a-host.md](../procedures/install-a-host.md). One that already runs gets the cluster's bridge, and its API proxy the cluster's API name, with `autark8s host configure <host> --apply`. The apply below reaches the new control planes through that proxy.

## 2. The cluster's secrets

1. **The deploy key,** which [Flux](../concepts/flux-and-the-three-layers.md#the-deploy-key) reads the repository with: add the public key `cluster add` printed to your repository as a read-only deploy key named `flux-<cluster>` ([the quickstart](../quickstart.md#3-describe-the-cluster), item 1).
2. **The [state's](../concepts/opentofu-roots-and-state.md) credentials:** fill in `tofu/clusters/<cluster>/backend.sops.yaml` with the `sops edit` command `cluster add` printed, as [the OpenTofu page](../project/opentofu.md#the-credentials) says.
   - **With `dns.providers`:**
     - Add each DNS provider once for the project with `autark8s dns provider add`, which writes its credentials at the path in `dns.providers.<provider>.credentials` (for example `dns/main.sops.yaml`) and pins its driver in `mise.toml`.
     - Give a cluster each app zone it uses with `autark8s cluster dns add <cluster> <zone>`, which creates the writer too.
     - A cluster with no app zone at the provider of your domain (`dns.infra.provider`) takes `autark8s cluster dns writer add <cluster> <provider>` instead. The same command replaces a writer's credentials or identity ([DNS](../project/dns.md#the-clusters-writer)).
     - Sync writes no `external-dns` until the cluster has a writer file, and writes the standalone ADI bridge and the ACME `ClusterIssuer`s selected under `certificates.issuers` in `topology/clusters/<cluster>.yaml` only when both that file and opted-in ACME issuers exist (`selfsigned` renders without DNS writer files).
3. **Its telemetry,** in a project with an [ingest](../concepts/the-observability-ingest.md) that is not this cluster: [add-an-observability-tenant.md](add-an-observability-tenant.md) has what is left. The sync of step 1 made the cluster's password and its tenant, unless the ingest is outside the project. Its alerts are sent nowhere until you give them a Slack webhook or a config of their own.
4. **The workloads' secrets:** each `*.sops.yaml` the cluster's overlays list gets its values with `sops edit`. List them with `find kubernetes -path '*/<cluster>/*' -name '*.sops.yaml'`.

Commit and push them: Flux reads its secrets from git.

## 3. The apply

From `main`:

```sh
autark8s cluster sync <cluster>
```

- It sets up the S3 backend, with no lock, lists what it will do, and asks first. `--verbose` adds OpenTofu's whole plan.
- **With `dns.infra.provider`,** the list has the cluster's DNS, which it makes first: the infra zone, the API's A record with one address per host that runs a control plane, the app zones and the delegations ([DNS](../project/dns.md)). Without it, it prints the API's record for you to make, and makes the app zones the cluster names.
- Under `Machines` it only makes: each node on its host, the cluster's network and the Talos ISO there, `register the Talos image at the Image Factory`, and `BOOTSTRAP the cluster, with a new etcd`.
- **Answer no** if a line there starts with `change`, `START`, `RESTART` or `DELETE`.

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
- `kubectl get clusterissuer`: ready.

For the cluster that runs LGTM, also:

- `kubectl get certificate -A`: every certificate ready, and each name resolves to the Gateway's address.
- `curl -sI https://grafana.<cluster>.<dns.infra.zone>/`: the response redirects to your provider's sign-in or serves its page, over a certificate from the issuer that `kubernetes/<cluster>/cluster-vars.yaml` names as `CLUSTER_ISSUER`. `curl` refuses one your machine doesn't trust, such as a `selfsigned` one: add `-k` for it.
- Grafana: sign in through your OpenID Connect provider; the Mimir, Loki and Tempo data sources test green.
- Radar, with `app:radar`: `https://radar.<cluster>.<dns.infra.zone>/` signs you in through the same provider.
- The dead man's switch URL in `alertmanager-dead-mans-switch` receives a ping about every minute.
