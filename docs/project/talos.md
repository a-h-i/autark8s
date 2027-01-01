# Talos

A project's `talos/` folder: the settings the [Talos](../concepts/talos-linux.md) machine configs are rendered from, beyond `topology/`. The module [`tofu/modules/talos-config`](../../tofu/modules/talos-config/README.md) renders one config per VM; its README lists what every node gets.

- `oidc.yaml`: the OpenID Connect provider every cluster's API server trusts, for signing in with your identity provider.
- `<cluster>/patches/`: the cluster's own patches, on top of what the module renders.
- `<cluster>/bootstrap.sops.yaml`, `<cluster>/secrets.sops.yaml` and `<cluster>/kubernetes-ca.crt`: the cluster's secrets and public Kubernetes CA, made by `autark8s cluster add` (below).

## `oidc.yaml`: sign-in to the API servers

With `issuer_url` empty, as shipped, the API servers trust no OIDC tokens. Fill in the file to let your identity provider's users in:

| Key               | Meaning                                                                                                                                                        |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `issuer_url`      | The issuer, an `https://` URL with no query or fragment. Empty: no OIDC sign-in.                                                                               |
| `client_id`       | The token audience: the client ID your provider gave the clusters. Required with `issuer_url`.                                                                 |
| `username_claim`  | The claim the user name comes from. Default `preferred_username`.                                                                                              |
| `groups_claim`    | The claim the groups come from, a list of strings. Default `roles`. A token without a group is refused.                                                        |
| `prefix`          | Put before every user name and group, so RBAC names them as `oidc:<name>`. Default `oidc:`. A token whose name or group then starts with `system:` is refused. |
| `required_claims` | Claims a token must carry, each with an exact value: text, or `true` or `false`. Default none.                                                                 |

The `oidc-schema` check in `autark8s check` holds the file to the built-in schema: no unknown key, so a typo fails; claim names start with a letter or underscore and use only letters, digits and underscores; `prefix` allows only letters, digits, `_`, `.`, `:`, `/` and `-`; `required_claims` values are non-empty with no `'`, `\`, or control characters; `issuer_url` is empty or starts with `https://`, with no whitespace, `?`, `#` or `@`.

[design/sign-in-and-roles.md](../../design/sign-in-and-roles.md) says how sign-in is designed, and has examples of the file for two kinds of provider.

## `<cluster>/patches/`: the cluster's own patches

Each file is a Talos config patch: one or more config documents, separated by `---`. A document is merged into the rendered document of the same kind and name, or added when there is none. Patches apply in this order, so a later one wins:

1. the module's `common` patch, on every node;
2. the module's patch for the node's role, `controlplane` or `worker`;
3. `all/*.yaml`: every node of the cluster;
4. `controlplane/*.yaml` or `worker/*.yaml`: every node of that role;
5. `pools/<pool>/*.yaml`: every node of the node pool `<pool>` in `topology/clusters/<cluster>.yaml`;
6. `nodes/<vm>.yaml`: the one VM of that name.

Within a folder, files apply in name order. A missing folder means no patches.

`autark8s cluster patch add <cluster> <name>` writes a new patch in `all/`, in `<role>/` with `--role`, or in `pools/<pool>/` with `--pool`; `autark8s cluster patch add <cluster> --node <vm>` writes `nodes/<vm>.yaml`. The file changes nothing until you edit it.

For example, a label on one node of `ci`, in `talos/ci/patches/nodes/ci-services.yaml`:

```yaml
apiVersion: v1alpha1
kind: KubeNodeConfig
labels:
  example.com/rack: a
```

Labels and taints that a whole node pool shares belong in `topology/clusters/<cluster>.yaml` instead, as the pool's `labels` and `taints`.

`autark8s check` does not render configs or run `talosctl validate` on a project's cluster patches (`talos-validate` runs only in the autark8s platform repository itself).

## `<cluster>/`: the cluster's secrets

| File                  | What                                                                                                                                                                                                |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `bootstrap.sops.yaml` | The cluster's age key and Flux deploy key, encrypted to the admins, and the deploy key's public half in plain text. `autark8s cluster add` writes it and adds the age recipient to `autark8s.yaml`. |
| `secrets.sops.yaml`   | The Talos secrets bundle, encrypted to the admins. `autark8s cluster add` writes it, for the Talos version in `topology/clusters/<cluster>.yaml`.                                                   |
| `kubernetes-ca.crt`   | The Kubernetes CA's certificate, public. `autark8s cluster add` writes it, and `autark8s cluster sync <cluster>` writes it again from the bundle, after a CA rotation.                              |

`cluster add` never replaces a file that exists. [design/secrets.md](../../design/secrets.md) says who can decrypt them.

## Trusted roots

Every node gets one `TrustedRootsConfig` document, named `autark8s-trust-roots`, holding the certificates of `trust.roots` in [`autark8s.yaml`](settings.md#trustroots), in the order listed. A project that names none gets no document. Talos adds the certificates to the node's own roots, which containerd's image pulls and the API server's pod read, so the API server reaches an issuer behind your root with no CA in `oidc.yaml`.

A patch of yours with a `TrustedRootsConfig` of the same name replaces the module's certificates with its own, so the project's roots are lost. Give a document of your own another name.

### A cluster that already runs

Naming, changing or removing a root changes the config of every node, so the next `autark8s cluster sync <cluster>` shows a change on each, and applies it to every node at once. Talos takes a new root without a reboot, and containerd uses it at once; neither adding a root through `cluster sync` nor taking one away was tried.

The API server reads its roots only when its pod starts. When the issuer in `oidc.yaml` is behind the root you changed, replace that pod on each control plane, one at a time; otherwise skip it. The pod is named after the node, which is the VM's name in `topology/clusters/<cluster>.yaml` (`kubectl get nodes` lists them):

```sh
talosctl -n <control-plane address> restart --namespace cri kube-system/kube-apiserver-<control-plane name>
```

- **It worked when** `talosctl -n <control-plane address> containers -k` shows a new `kube-apiserver` container running, and its log, `talosctl -n <control-plane address> logs -k <its ID from containers -k>`, says `will use host's root CA set` with no `x509` error after it. Then go on to the next control plane.
- **If the log still shows** `x509: certificate signed by unknown authority`, check that the node holds the root: `talosctl -n <control-plane address> read /etc/ssl/certs/ca-certificates | grep -cxF "$(openssl x509 -in trust/company-root.pem | sed -n 2p)"` counts 1 or more when it does.

These steps were run on a Talos node in Docker with one control plane, not yet on a VM or a control plane of three; the `grep` of the bundle was not part of the run.

## Reaching a cluster

- **Talos:** `autark8s cluster talosconfig <cluster>` mints a client certificate from the cluster's OS CA, valid 12 hours unless `--hours` says otherwise, with `--role` taking one or several comma-separated Talos roles (default `os:admin`, e.g. `--role os:reader`). It prints the path of a talosconfig in memory (`XDG_RUNTIME_DIR` on tmpfs, or a RAM disk on macOS). Other roles than the default get a file of their own, such as `talosconfig-reader`, beside the admin's.
- **Kubernetes, as an admin:** `eval "$(autark8s cluster kubeconfig <cluster>)"` fetches an admin kubeconfig with a fresh talosconfig. Its certificate lasts 12 hours. It needs your age key.
- **Kubernetes, signed in through your provider:** `eval "$(autark8s cluster kubeconfig <cluster> --oidc)"` writes a kubeconfig that signs in with [kubelogin](https://github.com/int128/kubelogin) through the provider in `oidc.yaml`. It holds no secret, only the API's address, the cluster's public CA certificate and the issuer and client ID, so it needs no age key.
