# Creating a cluster

- **The goal:** a new cluster that Flux manages.
- **Triggered by:** a new environment or workload that needs a cluster of its own.

This is one more cluster in a repo that is already your own: the keys, the state bucket, the DNS zone and the settings Flux syncs from are set up as [getting started](../getting-started.md) says (sections 2, 4 and 5), and `autark8s-doctor admin` passes. The facts the steps below share with it are there; this page is the order in which a new cluster uses them.

Run every command from the repo root. Steps marked **(person)** create or decrypt secrets, or change an outside account, so a person runs them.

## 1. The topology and the hosts

The cluster's file says which hosts its VMs run on, and that decides what each host is given.

1. **The cluster:** write `topology/clusters/<cluster>.yaml` ([topology/README.md](../../topology/README.md)), with the next free cluster ID and each VM's host under `hosts`.
2. **A host the repo doesn't know:** [describe-a-host.md](../procedures/describe-a-host.md) writes its host file.
3. **A cluster on more than one host, or with a public address:** [put-a-cluster-on-a-vswitch.md](../procedures/put-a-cluster-on-a-vswitch.md).
4. **The generated files:**
   1. `autark8s-render-cluster-vars <cluster>` writes `cluster-vars.yaml` and `lb-pools.yaml` into `kubernetes/clusters/<cluster>/`.
   2. `autark8s-render-storage <cluster>`. For a cluster without data disks it writes nothing, and the rest of this step is skipped. Otherwise it writes `storage-classes.yaml` and `topolvm-nodes-patch.yaml` into `kubernetes/infrastructure/controllers/<cluster>/topolvm/`. A refusal names the node and the disk.
   3. Copy the rest of that folder from another cluster's (`kustomization.yaml`, `helmrelease-patch.yaml`, `default-storage-class-patch.yaml`), and list `topolvm` in the cluster's `kubernetes/infrastructure/controllers/<cluster>/kustomization.yaml`. The default class is a patch that sets `storageclass.kubernetes.io/is-default-class: "true"` on one class, or each app sets a class.
5. **The cluster's folders,** as [kubernetes/clusters/README.md](../../kubernetes/clusters/README.md#add-a-cluster) says for the Flux side, and [tofu/clusters/README.md](../../tofu/clusters/README.md#adding-a-clusters-root) for the OpenTofu root. The root also takes the state bucket and the DNS zone: [getting started](../getting-started.md#4-set-up-the-cluster-roots) section 4.
6. Check that the VMs fit, and that the generated files are current: `autark8s-check --only topology-schema --only host-capacity --only cluster-vars --only storage-classes --only kustomize`, and `autark8s-host-capacity` shows how much of each host the VMs take. Commit.
7. **Each host:** a new one is installed with [install-a-host.md](../procedures/install-a-host.md). One that already runs gets the cluster's bridge, and its API proxy the cluster's API name, with `autark8s-ansible host <host> --apply`. The apply below reaches the new control planes through that proxy.

## 2. The cluster's secrets

1. **Its keys and Talos secrets (person),** with your age key in place and `XDG_RUNTIME_DIR` in memory, in this order:

   ```
   autark8s-cluster-key-init <cluster>
   autark8s-talos-secrets-init <cluster>
   autark8s-deploy-key-init <cluster>
   ```

   `cluster-key-init` prints the cluster's age recipient. Put it under `x-cluster-keys` in `.sops.yaml`, and copy another cluster's rule under `creation_rules` for the new cluster's folders, with its recipient. [design/secrets.md](../../design/secrets.md) says what each file holds.

2. **The deploy key (person):** add the public key `deploy-key-init` printed to your GitHub repository as a read-only deploy key named `flux-<cluster>` ([getting started](../getting-started.md#6-bootstrap-a-cluster), section 6).
3. **The state's secrets (person):** `autark8s-tofu-state-init <cluster>` writes `tofu/clusters/<cluster>/state.sops.yaml`; write `backend.sops.yaml` and `dns.sops.yaml` beside it as [getting started](../getting-started.md#4-set-up-the-cluster-roots) section 4 says.
4. **Its telemetry credential (person),** for a cluster that sends its metrics and logs to the observability cluster: the Secret `alloy-ingest` in `kubernetes/infrastructure/controllers/<cluster>/alloy/`, with the cluster's name as the user ([getting started](../getting-started.md#7-say-where-the-hosts-and-clusters-send-their-telemetry), section 7). The ingest has to know the same pair: [add-an-observability-tenant.md](add-an-observability-tenant.md) adds the cluster's tenant to the observability cluster as well.
5. **The workloads' secrets (person):** each `*.sops.yaml` the cluster's overlays list gets its values with `sops edit`. List them with `find kubernetes -path '*/<cluster>/*' -name '*.sops.yaml'`.

Commit and push them: Flux reads its secrets from git.

## 3. The apply (person)

From `main`:

```
autark8s-tofu <cluster> init
autark8s-tofu <cluster> plan -out="$XDG_RUNTIME_DIR/autark8s/<cluster>/plan.tfplan"
autark8s-tofu <cluster> apply "$XDG_RUNTIME_DIR/autark8s/<cluster>/plan.tfplan"
```

- `init` sets up the S3 backend, with no lock.
- The plan only adds:
  - the cluster's network, and its VMs as the topology sizes them;
  - the API's A records, one per host that runs a control plane, in the hosted zone of `dns.tf`.
- The plan's path is absolute, because `autark8s-tofu` runs tofu in the root's folder. The plan is encrypted like the state.
- Apply within 2 hours. The plan holds the Talos client certificate `autark8s-tofu` minted for it, which lasts that long.

Check: `dig +short <api_hostname>` gives the address of each host that runs a control plane.

## 4. The bootstrap

```
autark8s-cluster-bootstrap <cluster>
```

It waits for the API, installs Cilium and waits for every node to be Ready. Then it applies the security policies, installs the Flux Operator, its secrets and the FluxInstance ([getting started](../getting-started.md#6-bootstrap-a-cluster) says what each phase does). From then on Flux applies `kubernetes/clusters/<cluster>/` from `main`.

## 5. Check

```
eval "$(autark8s-kubeconfig <cluster>)"
kubectl get nodes
flux get kustomizations -A
flux get helmreleases -A
kubectl get pvc -A
kubectl -n kube-system rollout status ds/cilium
kubectl -n kube-system rollout status deploy/cilium-operator
```

For `ci`, also `kubectl get autoscalingrunnersets -A`: `autark8s-ci-lite` and `autark8s-ci-heavy`, `Running`.

Expected:

- Every node `Ready`.
- Every Kustomization and HelmRelease `True`, the Kustomizations at `main`'s latest commit.
- Every PVC `Bound`.
- Cilium and its operator rolled out.

For the cluster that runs the Gateway (`observability` here), also:

- `kubectl get gateway -A`: the Gateway `public` is programmed, with an address from the vSwitch.
- `kubectl get clusterissuer letsencrypt-dns01`: ready.

For `observability`, also:

- `kubectl get certificate -A`: every certificate ready, and each name resolves to the Gateway's address.
- `curl -sI https://grafana.observability.<DNS_DOMAIN>/`: the response redirects to your provider's sign-in or serves its page, over a certificate from `letsencrypt-dns01`.
- Grafana: sign in through your OpenID Connect provider; the Mimir, Loki and Tempo data sources test green.
- Radar: `https://radar.observability.<DNS_DOMAIN>/` signs you in through the same provider.
- The dead man's switch URL in `alertmanager-dead-mans-switch` receives a ping about every minute.
