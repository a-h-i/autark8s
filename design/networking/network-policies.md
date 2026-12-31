# Network policies

What may talk to what: default deny for every pod, where an allow lives, which kind of policy to write, and what pods may reach outside the cluster. How outside traffic reaches an app is one layer up, in [ingress.md](../ingress.md).

## 1. The rules

| Rule                                                                                                                    | Enforced by                                                                                                           |
| ----------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| Every pod is in default deny, in both directions: it reaches, and is reached by, only what a policy allows              | Cilium, with `policyEnforcementMode: always` in the base values                                                       |
| Traffic from outside the cluster reaches only pods labelled `autark8s.org/world-ingress: "true"`                        | The cluster-wide policy `deny-world-ingress`. In Cilium a deny beats every allow, so no allow policy can exempt a pod |
| Pods reach the API server only from `kube-system` and from namespaces labelled `autark8s.org/api-server-access: "true"` | The two policies in `configs/security/api-server/`                                                                    |
| A policy names only kinds and fields that exist                                                                         | The `kustomize` check                                                                                                 |

Nothing offline proves that a policy lets the right traffic through. Verify with Hubble, which shows every verdict ([cni.md](cni.md#5-hubble)).

## 2. Choices

- **Default deny everywhere,** including the platform's own namespaces.
  - On a shared network, another cluster's machines can reach pod addresses directly, and CI runners run code nobody reviewed. Default deny limits each pod to what it needs.
  - An allow is written down beside what needs it, so the repo shows who talks to whom.
- **The world deny stays on top of default deny.** A deny beats every allow, so it still holds when someone writes an allow that is too broad.
- **A connection between two pods needs two allows:** egress at the sender and ingress at the receiver. Each is written beside its own component, so each side states what it expects.
- **A label opts a pod or a namespace into a well-known kind of access,** where one cluster-wide policy then grants its side. Where the other end isn't a pod, such as the API server, the label is all it takes. Where it is a pod, such as a Gateway backend, the label covers one side and the pod's own policy the other. One rule is easier to review than a copy per app. [The labelling convention](../labelling-convention.md) lists them.
- **API server access is a label on the namespace, not on the pod.** Most components' pods all need it. A namespace label is one line in the repo, where a pod label needs every chart to pass it through, and anyone who can create a pod could give it to themselves.

## 3. Where an allow lives

- **The core set is cluster-wide, in `kubernetes/configs/security/`.** It holds what every pod, or the system itself, needs before anything else can run:
  - DNS: every pod may ask CoreDNS, through Cilium's DNS proxy, which is what makes name-based egress work;
  - the API server, for `kube-system` and labelled namespaces;
  - Cilium's health checks between nodes;
  - the world deny.
  - A cluster adds to it only in its own `<cluster>/configs/security/`, which includes the base's.
- **Every other allow sits beside the component it serves, in that component's layer.** A controller's allows are in `controllers/`, an app's in `apps/`. The `configs` layer waits for `controllers` to be ready, so a controller whose allows were in `configs` could never become ready.
- **Flux brings its own policies** for `flux-system` (`networkPolicy: true` on the FluxInstance). The repo writes none for it.
- **The core set is applied before Flux exists,** by the bootstrap: Flux can't reach DNS or the API server without it. [bootstrap.md](../bootstrap.md) has the order, and the recovery for a cluster that has lost either.

### Which kind of policy

- **A Kubernetes NetworkPolicy by default.** It works on any cluster, and every reviewer can read one.
- **A Cilium policy only for what only Cilium has:** names (`toFQDNs`), entities (`world`, `host`, `remote-node`, `kube-apiserver`), L7 rules, deny rules, or cluster-wide scope.
- **Egress ports are numbers.** Cilium resolves an egress port name across all pods, so a name two charts use for different ports breaks the rule. An ingress rule may name the selected pod's own port.
- **A policy names the pod's port, never the Service's:** Cilium checks ports after Service translation.

## 4. What pods may reach outside

- **By name where the set of hosts is fixed:** `toFQDNs` on 443 to the hosts the component calls. A name list limits what a compromised pod, a data source's URL or a plugin can reach; pods that hold keys gain most. A host outside the list fails visibly, and is added when it does.
  - `*` matches one DNS label; `**.` matches one or more, but never the bare domain.
- **`world` on 80 and 443 only where the set is open-ended:** CI runners and BuildKit, whose jobs pull from mirrors and CDNs that change, so a list would break with every new Dockerfile.
- **`world` on every port for what talks to DNS providers:** cert-manager, external-dns and the ADI bridge's drivers. The provider is yours to choose, and its API or server can use any port; cert-manager also asks DNS servers on 53 whether a record is there.
- **An object store belongs to the app that uses it,** not to the platform. One cluster can use several, hosted or its own, so there is no shared store and no label for one. Each app names its store and writes the egress to it beside itself, in the cluster's folder, by host name on 443. The store's credentials decide which buckets. `examples/reference/kubernetes/observability/apps/lgtm/object-storage-egress.yaml` is the example.

## 5. Host-network pods

A host-network pod has its node's identity: `host` on its own node, `remote-node` from others. No policy can select it.

- **A node's own host reaches every pod on that node,** since Cilium's host firewall is off. Each node's Alloy scrapes only its own node, so scraping needs no policy.
- **The node Alloy's writes** to Loki, Mimir and Tempo are admitted at those backends from `host` and `remote-node`.
- **Pods reach the node Alloy's OTLP receiver** on 4317 and 4318 on their node's address. The allow is the sender's egress, and Talos's firewall admits those ports from the pod range ([firewalls.md](firewalls.md#4-talos)).

## 6. Samples

- **The observability stack's object store, and where its alerts go:** the ConfigMap and the egress policies in `examples/reference/kubernetes/observability/apps/lgtm/`.
- **The hosts each component calls by name:** in its own policy, beside it.
