# Ingress

How traffic from outside reaches an app: one Gateway, HTTPS only, with the app bringing its own listener, certificate and name. It builds on the layers below it: public addresses ([networking/cni.md](networking/cni.md#4-public-addresses)) and policies ([networking/network-policies.md](networking/network-policies.md)).

## 1. The rules

| Rule                                                                                                      | Enforced by                                                                    |
| --------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| Outside traffic reaches a pod only through a Gateway's proxies                                            | The world deny: only the proxies carry the world-ingress label                 |
| The proxies reach only pods labelled `autark8s.org/gateway-backend: "true"`                               | The cluster-wide policy `envoy-proxy-egress`                                   |
| Only namespaces labelled `autark8s.org/gateway-attach: "true"` add listeners to the Gateway               | The Gateway `public`, in `allowedListeners`                                    |
| A listener takes routes from its own namespace only                                                       | Each listener's `allowedRoutes`                                                |
| Plain HTTP is never served: port 80 answers with a redirect to HTTPS, and responses carry HSTS for a year | The Gateway's port-80 listener and the policies beside it in `configs/gateway` |

## 2. Choices

- **One shared Gateway per cluster,** Envoy Gateway's `public`, on the cluster's public address. A cluster that serves nothing runs none.
  - A cluster has few public addresses, and each one costs.
  - One set of proxies is the only thing in the cluster open to the world, so it is guarded once, and the redirect to HTTPS and HSTS are set once.
  - The cost: every app shares those proxies, so one app's traffic can slow another's.
- **Envoy Gateway, not Cilium's own Gateway.** Both implement the standard Gateway API. Envoy Gateway adds what a shared front door needs beyond routing, as resources of its own: sign-in for a route (OIDC, JWT, basic auth, API keys, external authorisation), rate limiting, retries and timeouts per backend, and backends outside the cluster. An app with no sign-in of its own can be put behind one. Cilium's Gateway documents none of these; the alternative there is raw Envoy configuration.
  - The cost: a second Envoy to run beside the one Cilium has, and its own resource definitions to keep up to date.
- **The Gateway has no hostnames or certificates of its own; each app brings them.** An app then owns everything about its name in one place, is added or removed without touching shared files, and one app's certificate failing doesn't affect another.
  - **Why a `ListenerSet`, and not a listener patched onto the Gateway.** A patch would put each app's hostname and certificate into the Gateway, which lives in the `configs` layer, while the app lives in `apps`. Adding an app would then change two layers and a file every app shares, and removing one would leave its listener behind unless someone remembered it. A patch on a list is also tied to the order of the list.
  - With a `ListenerSet` the listener sits in the app's namespace beside its routes and comes and goes with the app. A hostname the settings build, such as `radar.${CLUSTER_NAME}.${DNS_DOMAIN}`, keeps it the same in every cluster. An app on a name of its own sets the listener's hostname in each cluster's folder for it, and the Gateway stays untouched.
  - The cost: `ListenerSet` is a newer part of the Gateway API, and cert-manager can't yet read a certificate request from one, so each app writes a `Certificate` of its own.
- **HTTPS only.** With port 80 holding nothing but a redirect, no app can serve plain HTTP by mistake. HSTS with subdomains covers every name under a domain after one visit.
- **Certificates come from ACME issuers by DNS-01** (Let's Encrypt by default), so a name gets a certificate before anything answers on it, and wildcard names work. cert-manager proves the name and external-dns writes its record, in the same zone.
- **A backend opts in twice:** by the label, and by its own policy. The label alone opens nothing, and a broad policy alone opens nothing.
- **The gateway-attach label is a marker, not a guard.** A namespace sets it on itself, so review of the repo is what decides who may add a listener.

## 3. Exposing an app

An app brings three things, all in its own namespace.

- **Its listener and certificate.** An HTTPS listener as a `ListenerSet`, beside its routes and its `Certificate`.
  - The namespace carries `autark8s.org/gateway-attach: "true"`.
  - A route sits in its backend's namespace.
  - Two ListenerSets must not claim one hostname: Gateway API serves the older one and says so only in the other's status.
  - Each listener has a `hostname`, terminates TLS with a Secret in its own namespace, and takes routes from that namespace only (`allowedRoutes.namespaces.from: Same`).
  - The `Certificate` is an object of its own. No cert-manager annotation goes on a Gateway or a ListenerSet.
  - **A policy for one listener** (a `SecurityPolicy` or a `ClientTrafficPolicy`) sits in the app's namespace and targets the `ListenerSet`, with `sectionName` for one listener of several. A `ClientTrafficPolicy` there replaces the Gateway's, so it repeats the HSTS header (`kubernetes/apps/lgtm/ingest/clienttrafficpolicy.yaml`).
  - **A backend in a namespace the repo can't label,** such as `flux-system`: the listener, certificate and route go in a namespace of their own, the route names the Service's namespace, and a `ReferenceGrant` in the backend's namespace admits that route to that one Service by name. No app here needs it.
- **The backend label,** `autark8s.org/gateway-backend: "true"`:
  - on its pods;
  - in its Service's selector, so a pod without the label drops out of the Service instead of being dropped by policy. A third-party chart takes it through its pod-labels value, and a HelmRelease post-renderer patch on the Service.
- **Its own NetworkPolicy,** beside the Service: `podSelector` exactly the Service's selector, ingress from the proxies' pods in `envoy-gateway-system`, on the Service's `targetPort` only. Only the app knows which ports its routes target.
  - **The proxies are selected by three labels:** `app.kubernetes.io/name: envoy`, `app.kubernetes.io/component: proxy` and `app.kubernetes.io/managed-by: envoy-gateway`. To admit one Gateway's proxies only, add `gateway.envoyproxy.io/owning-gateway-name` and `owning-gateway-namespace`.
  - **The port is the pod's, never the Service's.** The proxies dial pod addresses, so a Service that maps 80 to 3000 needs `port: 3000`, and one with `targetPort: http` needs `port: http`. A range is a numeric `port` with `endPort`.
  - **The protocol follows the route:** UDP for a `UDPRoute`, TCP for every other kind.
  - **The backend writes ingress only.** The proxies' own egress to labelled backends is the platform's (`configs/gateway/policies/proxy-egress.yaml`).

`kubernetes/apps/radar/` is a small complete example: namespace, listener, certificate, route and both policies.

## 4. What the platform does

- **Envoy's proxies** all run in `envoy-gateway-system`, whatever namespace a listener is in, and answer the world only on their listener ports (`configs/gateway/policies/world-ingress.yaml`).
  - **The policy opens only the ports of HTTP and HTTPS.** Envoy's proxies run without root and can't open a port below 1024, so a listener on 80 is served in the pod on 10080, and one on 443 on 10443. Policies match the pod's port, so the policy allows those two.
  - **A listener on any other port is dropped until the cluster allows it:** add the port to that policy with a patch in `<cluster>/configs/gateway/`. A port below 1024 is allowed as itself plus 10000; a port from 1024 up as itself.
  - **The proxies' own ports stay out of it:** stats, readiness and the shutdown manager answer the cluster only ([research/envoy-gateway.md](research/envoy-gateway.md)).
- **Envoy's Service allocates no NodePorts,** so it answers only on its announced address. NodePorts would open the Gateway on every node's address as well.
- **A Service takes a public address only with the public-address label,** which the platform puts on Envoy's Service. Public addresses are a limited resource, and without that second key any `LoadBalancer` Service that anyone creates would take one. A cluster with addresses to spare gives the label to another Service the same way. Nothing pins an address by annotation: the pools decide.
- **A backend never carries the world-ingress label,** and a host-network pod can't be a backend: it has its node's identity.
- **A route to a host outside the cluster** uses Envoy Gateway's `Backend`, beside the route. The proxies reach that host only by a CiliumNetworkPolicy the app writes: namespace `envoy-gateway-system`, the proxies as `endpointSelector`, `toFQDNs` with the exact hosts.
  - The `Backend` names the host by FQDN and port, with `tls` for an HTTPS host. The route names it in `backendRefs` with `group: gateway.envoyproxy.io` and `kind: Backend`.
  - When the outside host serves by name, the route's rule rewrites the host header with a `URLRewrite` filter.
  - The policy gives the port as a number and each host by `matchName`, with no wildcard.

## 5. Names

Nothing enforces a name. This is the convention the platform's own services follow, and what an app needs for a name of its own.

- **The platform's services live in a zone of their own,** `dns.infra.zone`, which the manifests name `DNS_DOMAIN`: with `example.com` as the organisation's domain, `infra.example.com`.

  | What                                  | Name                                                 | Example                                                                                 |
  | ------------------------------------- | ---------------------------------------------------- | --------------------------------------------------------------------------------------- |
  | A cluster's Kubernetes and Talos APIs | `k8s.<cluster>.<dns.infra.zone>`                     | `k8s.ci.infra.example.com`                                                              |
  | A service people open in a browser    | `<service>.<cluster>.<dns.infra.zone>`               | `grafana.observability.infra.example.com`, `radar.ci.infra.example.com`                 |
  | A service machines call               | The cluster's own name, `<cluster>.<dns.infra.zone>` | `observability.infra.example.com`, where the other clusters send their metrics and logs |
  - **Why a zone apart:** the credentials that write these records, the cluster's and OpenTofu's, can then be limited to that zone, and can't touch the organisation's main names.
  - **Why the cluster is in the name:** it says where a service runs, and the same service on two clusters never collides.

- **An app's name is free:** `foo.example.com`, or a domain of its own, `foo.com`. The name belongs to the product, not to the cluster it happens to run on, and it shouldn't change when the app moves.
  - What it needs: its zone stated in `dns.zones` of `autark8s.yaml` and named in the cluster's `dns.app_zones`; the cluster writes only the zones it names, as shipped its own.
- **The zone is stated, not searched for.** `autark8s cluster sync` renders external-dns's domain filters, the bridge's zones and the issuer's solvers from the cluster's own zone and its `dns.app_zones`. A zone per cluster, `<cluster>.<dns.infra.zone>`, lets each cluster's credentials be limited to its own.
- **Sync makes a zone it has a `parent` for,** delegated from that parent, and never deletes one. A zone without a `parent` must exist already: sync writes only its own records there, never its apex ([DNS](../docs/project/dns.md)).
- **The APIs' name is not served by the Gateway** ([networking/cni.md](networking/cni.md#4-public-addresses)).
- **Hosts have no DNS names.** Ansible and SSH reach them by the address in `topology/hosts/`.

## 6. Samples

- **The DNS provider and ACME issuers are stated** in `dns.providers` and `certificates.issuers` of `autark8s.yaml`, and each cluster chooses its issuers (including predefined `selfsigned`) under `certificates.issuers` in `topology/clusters/<cluster>.yaml`: `autark8s cluster sync` writes the cluster's `external-dns`, `ClusterIssuer`s in `configs/generated/clusterissuers.yaml` (`selfsigned` even without DNS writer files), and the standalone ADI bridge when an opted-in ACME issuer has a DNS writer file. Each provider signs in with the keys of its writer file, a Secret in the cluster's folder ([DNS](../docs/project/dns.md#the-clusters-records-and-certificates)).
- **The domain and the legacy ACME email** are `dns.infra.zone` and `certificates.issuers.letsencrypt-dns01.acme.email` in `autark8s.yaml`: `autark8s cluster sync` writes `DNS_DOMAIN` and (when set) `ACME_EMAIL` to each cluster's `cluster-vars.yaml`, where every layer of the platform and of the project substitutes from. `dns-vars.yaml` is v0.1's file; one that still sets either is refused.
- **Shipped listeners** use `${CLUSTER_ISSUER}` in Forgejo, LGTM and Radar certificates. Kustomize patches apply before Flux substitution, so a literal issuer on a patched listener wins. [DNS](dns.md) describes the choice and validation.
- [Quickstart](../docs/quickstart.md) walks through each, and shows other providers.
