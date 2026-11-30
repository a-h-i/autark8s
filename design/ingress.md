# Ingress

How traffic from outside reaches an app: one Gateway, HTTPS only, with the app bringing its own listener, certificate and name. It builds on the layers below it: public addresses ([networking/cni.md](networking/cni.md#4-public-addresses)) and policies ([networking/network-policies.md](networking/network-policies.md)).

## 1. The rules

| Rule | Enforced by |
|---|---|
| Outside traffic reaches a pod only through a Gateway's proxies | The world deny: only the proxies carry the world-ingress label |
| The proxies reach only pods labelled `autark8s.org/gateway-backend: "true"` | The cluster-wide policy `envoy-proxy-egress` |
| Only namespaces labelled `autark8s.org/gateway-attach: "true"` add listeners to the Gateway | The Gateway `public`, in `allowedListeners` |
| A listener takes routes from its own namespace only | Each listener's `allowedRoutes` |
| Plain HTTP is never served: port 80 answers with a redirect to HTTPS, and responses carry HSTS for a year | The Gateway's port-80 listener and the policies beside it in `configs/base/gateway` |

## 2. Choices

- **One shared Gateway per cluster,** Envoy Gateway's `public`, on the cluster's public address. A cluster that serves nothing runs none.
  - A cluster has few public addresses, and each one costs.
  - One set of proxies is the only thing in the cluster open to the world, so it is guarded once, and the redirect to HTTPS and HSTS are set once.
  - The cost: every app shares those proxies, so one app's traffic can slow another's.
- **Envoy Gateway, not Cilium's own Gateway.** Its `SecurityPolicy` adds basic auth, token checks and rate limiting to a route, so an app that has none of its own can still be put behind one. Cilium's would need a separate proxy for that.
- **The Gateway has no hostnames or certificates of its own; each app brings them.** An app then owns everything about its name in one place, is added or removed without touching shared files, and one app's certificate failing doesn't affect another.
- **HTTPS only.** With port 80 holding nothing but a redirect, no app can serve plain HTTP by mistake. HSTS with subdomains covers every name under a domain after one visit.
- **Certificates come from Let's Encrypt by DNS-01,** so a name gets a certificate before anything answers on it, and wildcard names work. cert-manager proves the name and external-dns writes its record, in the same zone.
- **A backend opts in twice:** by the label, and by its own policy. The label alone opens nothing, and a broad policy alone opens nothing.
- **The gateway-attach label is a marker, not a guard.** A namespace sets it on itself, so review of the repo is what decides who may add a listener.

## 3. Exposing an app

An app brings three things, all in its own namespace.

- **Its listener and certificate.** An HTTPS listener as a `ListenerSet`, beside its routes and its `Certificate`.
  - The namespace carries `autark8s.org/gateway-attach: "true"`.
  - A route sits in its backend's namespace.
  - Two ListenerSets must not claim one hostname: Gateway API serves the older one and says so only in the other's status.
- **The backend label,** `autark8s.org/gateway-backend: "true"`:
  - on its pods;
  - in its Service's selector, so a pod without the label drops out of the Service instead of being dropped by policy. A third-party chart takes it through its pod-labels value, and a HelmRelease post-renderer patch on the Service.
- **Its own NetworkPolicy,** beside the Service: `podSelector` exactly the Service's selector, ingress from the proxies' pods in `envoy-gateway-system`, on the Service's `targetPort` only. Only the app knows which ports its routes target.

`kubernetes/apps/base/radar/` is a small complete example: namespace, listener, certificate, route and both policies.

## 4. What the platform does

- **Envoy's proxies** all run in `envoy-gateway-system`, whatever namespace a listener is in, and answer the world only on their listener ports (`configs/base/gateway/policies/world-ingress.yaml`).
  - **The policy opens only the ports of HTTP and HTTPS.** Envoy's proxies run without root and can't open a port below 1024, so a listener on 80 is served in the pod on 10080, and one on 443 on 10443. Policies match the pod's port, so the policy allows those two.
  - **A listener on any other port is dropped until the cluster allows it:** add the port to that policy with a patch in `configs/<cluster>/gateway/`. A port below 1024 is allowed as itself plus 10000; a port from 1024 up as itself.
- **Envoy's Service allocates no NodePorts,** so it answers only on its announced address. NodePorts would open the Gateway on every node's address as well.
- **Only Envoy's Service carries the public-address label.** Without that second key, any `LoadBalancer` Service could take the cluster's only address.
- **A backend never carries the world-ingress label,** and a host-network pod can't be a backend: it has its node's identity.
- **A route to a host outside the cluster** uses Envoy Gateway's `Backend`, beside the route. The proxies reach that host only by a CiliumNetworkPolicy the app writes: namespace `envoy-gateway-system`, the proxies as `endpointSelector`, `toFQDNs` with the exact hosts.

## 5. Names

- **A cluster's names sit below `<cluster>.<DNS_DOMAIN>`:** what people open in a browser gets a name of its own, such as `grafana.<cluster>.<DNS_DOMAIN>`.
- **The APIs' name is not served by the Gateway** ([networking/cni.md](networking/cni.md#4-public-addresses)).
- **Servers have no DNS names.** Ansible and SSH reach them by the address in `topology/hosts/`.

## 6. Samples

- **The DNS provider is AWS Route 53,** for external-dns and for cert-manager's issuer `letsencrypt-dns01`. Each signs in with an IAM user's keys, in a Secret in the cluster's folder.
- **The domain, the zone, the region and the ACME email** are in `kubernetes/clusters/base/dns-vars.yaml`.
- [Getting started](../docs/getting-started.md) walks through each, and shows other providers.
