# talos-config

Renders each VM's Talos machine config from the topology and the cluster's Talos secrets. It needs no cluster and no network, so the configs can be rendered and validated offline and in CI.

- **Inputs:**
  - `cluster` and `vms`: the topology module's outputs;
  - `secrets_bundle`: the decrypted `talosctl gen secrets` YAML, which is sensitive;
  - `installer_image`: the Image Factory installer image;
  - `extra_patches_dir`: the cluster's own patches;
  - `oidc`: the OpenID Connect provider every API server trusts, from `talos/oidc.yaml`. Optional: without `issuer_url`, the API servers trust no OIDC tokens.
    - `issuer_url`: the issuer, an `https://` URL with no query, fragment or user;
    - `client_id`: the token audience, required with `issuer_url`;
    - `username_claim` (default `preferred_username`) and `groups_claim` (default `roles`): the claims the user name and the groups come from;
    - `prefix` (default `oidc:`): put before every user name and group (a resulting name or group starting with `system:` is refused by the API server);
    - `required_claims` (default none): claims a token must carry, each with an exact value, text or `true` or `false`.
    - The file's shape is checked against `cli/internal/check/home/share/schemas/oidc.schema.json`, as the `oidc-schema` check. The module itself refuses only what would break the expressions it builds: a claim name that isn't letters, digits and underscores, and a prefix or value with a single quote, backslash or control character.
  - `trust_roots`: PEM text of the `CERTIFICATE` blocks every node trusts besides its own roots, the topology module's `trust_roots`. Optional: empty renders no document.
- **Outputs,** both sensitive:
  - `machine_configs`: each VM's config, a multi-document YAML, keyed by VM name;
  - `machine_secrets`: the secrets in the talos provider's `machine_secrets` shape.
- **Provider:** `siderolabs/talos` 0.12.0, through the data source `talos_machine_configuration`.

## The secrets mapping

`secrets.tf` maps the bundle's names onto the provider's: `crt` → `cert`, `k8saggregator` → `k8s_aggregator`, `k8sserviceaccount` → `k8s_serviceaccount`, `bootstraptoken` → `bootstrap_token`, `secretboxencryptionsecret` → `secretbox_encryption_secret`, and `aescbcencryptionsecret` → `aescbc_encryption_secret`, which is null when absent.

## The patches, in order

1. **`patches/common.yaml.tftpl`,** on every node:
   - the hostname, and the link aliases `net0` (the node NIC) and `net1` (the way-out NIC), matched by MAC;
   - `net0`: the node's static address and the MTU, no default route;
   - `net1`: the way-out address `10.33.<id>.<n>/24`, the MTU and the default route through `network.out_gateway` (the host);
   - for each of `cluster.network.public_routes`: a `RoutingRuleConfig` from the subnet to its table, and in that table a link-scope route to the subnet's gateway and a default via it;
   - the cluster's nameservers, with `forwardKubeDNSToHost: false`;
   - the kubelet's node IP, from the node network;
   - the cluster's pod range, `podSubnets` in `KubeNetworkConfig`;
   - labels, and taints as Talos's `key: value:Effect` map;
   - Flannel deleted, since Cilium is the CNI;
   - kubelet reservations and eviction thresholds, and `maxPods` when the VM has `max_pods`;
   - `serverTLSBootstrap`, so the kubelet's serving certificate is signed by the cluster CA;
   - installation onto the disk with serial `system`;
   - the ingress firewall set to `block`, and seven rules: kubelet (10250), metrics-server (4443), cilium-health (4240), Hubble (4244) and WireGuard (UDP 51871) from the node network; Hubble (4244, for Hubble Relay) and OTLP (4317 and 4318, for the node's Alloy) from the pod range;
   - one `LVMVolumeGroupConfig` per data disk: the whole disk, as a volume group of the disk's name, for TopoLVM;
   - the API name (`api_host`) in the node's hosts file: one `StaticHostConfig` per control plane, at its node address (`cluster.controlplane_ips`).
   - with `trust_roots`, one `TrustedRootsConfig` named `autark8s-trust-roots`, holding the text as given; Talos adds it to the node's roots, which image pulls and the API server's pod read.
2. **`patches/<role>.yaml.tftpl`:**
   - **Control plane:**
     - cert SANs (the cluster's `api_host`) for Talos and the API server;
     - etcd advertising the node network, and serving its metrics on 2381 for the node's Alloy;
     - admin kubeconfigs lasting 12 h;
     - the audit policy;
     - the API server's authentication: anonymous requests reach only `/livez`, `/readyz` and `/healthz`, as in Talos's default. With `oidc.issuer_url`, one JWT authenticator for that issuer and `client_id`: a token needs each of `required_claims` with its value, a non-empty `groups_claim` and a `username_claim`, in that order. The username is `<prefix><username_claim>`, and the groups are the `groups_claim` values, each prefixed. A token whose username or one of whose groups then starts with `system:` is refused;
     - kube-proxy off;
     - five more firewall rules, twelve in all: apid (50000) from the host's way-out address (`network.out_gateway`), where the host's API proxy connects from, and from the node network; the API (6443) from those plus the pod range (`pod_cidr`); trustd (50001), etcd (2379-2380) and etcd's metrics (2381) from the node network.
   - **Worker:** one more firewall rule, eight in all: apid (50000) from the node network. Gateway traffic reaches Envoy Gateway's pods through Cilium. When a VM of the cluster has `user_namespaces`, two more documents, for pods in a user namespace ([design/ci.md](../../../design/ci.md#a-user-namespace)): on every worker a `SysctlConfig` that raises `user.max_user_namespaces`, and on the workers that have it a `CRICustomizationConfig` with the containerd handler `user-namespaces`.
3. **The cluster's own patches:** `<extra_patches_dir>/all/*.yaml`, then `<role>/*.yaml`, then `pools/<pool>/*.yaml`, then `nodes/<vm>.yaml`. A missing folder means no patches.

## Talos 1.14 specifics

- `KubeAuthenticationConfig`'s `configuration` has no `apiVersion` or `kind`, and `talosctl validate` doesn't compile its CEL.
- API server SANs go in `KubeAPIServerConfig.certExtraSANs`. Talos 1.14 rejects a v1alpha1 `cluster.apiServer` section next to that document.
- `KubeProxyConfig` is valid on control planes only.
- The rendered configs hold the Kubernetes CA in `KubeAPIServerCAConfig`, and the secretbox key in `KubeEtcdEncryptionConfig`, not under v1alpha1 `cluster`.

## Tests

- **`tests/configs.tftest.hcl`:**
  - `setup` creates throwaway secrets with `tests/setup`, which is the mapping in reverse.
  - `render` renders configs for two VMs given inline, and checks the firewall per role, no Flannel or kube-proxy, the pod range, addresses, the link alias, the install disk, user volumes, host DNS, per-pool and per-node patches, taints, `maxPods`, the kubeconfig lifetime, the audit policy, and the authentication config with an issuer and the defaults: issuer, audience, claim rules, mappings and anonymous paths on control planes, none on workers.
  - `no_issuer`, `custom_claims` and `required_claims` check the authentication config without an issuer, with other claim names and prefix, and with required claims; `system_names_refused` checks the two rules that refuse a user name or a group starting with `system:`, with an empty prefix too; `required_claims_boolean` checks that a true or false value is compared unquoted; six runs check that the `oidc` variable refuses a claim name or a value that would break an expression.
  - `public_routes` checks the policy routing for a cluster with public subnets.
  - `two_controlplanes` checks that every node maps the API name to each control plane.
  - `user_namespaces` checks a cluster with the field on one pool: every worker allows user namespaces, only that pool's have the containerd handler, and the control plane has neither. `render` checks that without the field no node has either, in a pool called `runners` too.
  - All run in `autark8s check`, as the `tofu-test` check.
- **`tests/talos/validate.sh`,** as the `talos-validate` check:
  - renders every cluster's real configs (`fixture-projects/forgejo/topology/clusters/*.yaml`) through `tofu/tests/render`, from a throwaway bundle per cluster;
  - runs `talosctl validate --mode metal --strict` on each;
  - checks that the OS CA, the Kubernetes CA and the secretbox key in the control-plane config are the bundle's;
  - runs kube-apiserver offline in a container (podman or docker) on every control-plane config with a JWT authenticator, to check it compiles the authentication config; without either tool it says it skipped this, and passes;
  - compares the containerd handler `user-namespaces` with the default one in the Talos image of `images/talos-test-node`, with `tests/talos/cri-handler`; skipped likewise;
  - renders the first cluster once more with a test issuer, so the authenticator is checked even when `talos/oidc.yaml` sets none.
