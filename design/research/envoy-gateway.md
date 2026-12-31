# Envoy Gateway (v1.10.0, current stable)

What Envoy Gateway's release, install, proxy, address, auth, header and certificate behaviour is. Gathered on 2026-11-09. **V** is read in the cited source, **I** is inference.

## Release and compatibility

- **Current stable:** v1.10.0, marked "Latest" on GitHub, published 2026-11-06. The release announcement dates it November 5, 2026. V: https://github.com/envoyproxy/gateway/releases/tag/v1.10.0 and https://gateway.envoyproxy.io/news/releases/notes/v1.10.0/
- **Supported lines:** v1.10 is supported until 2027/05/05, v1.9 until 2027/02/14. v1.8 reached end of life on 2026/11/08. V: https://gateway.envoyproxy.io/news/releases/matrix/
- **Kubernetes:** v1.10 supports Kubernetes v1.34, v1.35, v1.36 and v1.37. The release adds CI tests for Kubernetes 1.37 (#9887). V: same page, and the v1.10.0 release page above
- **Gateway API:** v1.10 is built against Gateway API v1.6.1. V: same page, and https://github.com/envoyproxy/gateway/blob/v1.10.0/go.mod#L78
- **Gateway API v1.6.2 and v1.6.3** change conformance tests, one conformance level (redirect status codes 303, 307 and 308 are Extended) and the build. Neither release lists an API change. V: https://github.com/kubernetes-sigs/gateway-api/releases/tag/v1.6.2 and https://github.com/kubernetes-sigs/gateway-api/releases/tag/v1.6.3
- **Envoy proxy:** v1.10 runs Envoy distroless v1.40.x. The default image is `docker.io/envoyproxy/envoy:distroless-v1.40.2`, pinned by digest. V: https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/shared_types.go#L30

## Installation

- **Chart:** `oci://docker.io/envoyproxy/gateway-helm`, version `v1.10.0`, installed into `envoy-gateway-system` in the docs. V: https://gateway.envoyproxy.io/v1.10/install/install-helm/
- **CRDs in the chart:** by default the chart applies both the Gateway API CRDs and Envoy Gateway's own CRDs. They come from a `crds` subchart with `condition: crds.enabled`. V: same page, and https://github.com/envoyproxy/gateway/blob/v1.10.0/charts/gateway-helm/Chart.yaml#L30
- **The bundled Gateway API CRDs** are v1.6.1 from the experimental channel. They include the `x-k8s.io` resources XBackend, XBackendTrafficPolicy and XMesh. The subchart also renders Gateway API's `safe-upgrades` ValidatingAdmissionPolicy and its binding. V (code): https://github.com/envoyproxy/gateway/tree/v1.10.0/charts/gateway-helm/charts/crds
- **Turning the CRDs off:** `crds.enabled: false` skips the Envoy Gateway CRDs, the Gateway API CRDs and the safe-upgrade policy together. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/charts/gateway-helm/values.tmpl.yaml#L41-L43
- **Helm skips a disabled subchart's `crds/`:** Helm applies dependency conditions before it collects CRDs. V (code): https://github.com/helm/helm/blob/v3.22.1/pkg/action/install.go#L252-L263
- **When something else installs the Gateway API CRDs:** the docs say to check their version and channel against the matrix, then install only the Envoy Gateway CRDs and set `crds.enabled=false`. V: https://gateway.envoyproxy.io/v1.10/install/install-helm/
- **The CRDs chart:** `oci://docker.io/envoyproxy/gateway-crds-helm`, also `v1.10.0`.
  - `crds.gatewayAPI.enabled`, `crds.gatewayAPI.channel` (`standard` or `experimental`) and `crds.envoyGateway.enabled`. All are off by default.
  - The docs install only Envoy Gateway's CRDs with `crds.gatewayAPI.enabled=false` and `crds.envoyGateway.enabled=true`.
  - The docs render it with `helm template` and `kubectl apply --server-side`, "due to a known Helm limitation related to large CRDs in the `templates/` directory".
  - V: same page, and https://github.com/envoyproxy/gateway/blob/v1.10.0/charts/gateway-crds-helm/values.yaml
- **Envoy Gateway's CRDs:** Backend, BackendTrafficPolicy, ClientTrafficPolicy, EnvoyExtensionPolicy, EnvoyPatchPolicy, EnvoyProxy, HTTPRouteFilter and SecurityPolicy, all `gateway.envoyproxy.io/v1alpha1`. V (code): https://github.com/envoyproxy/gateway/tree/v1.10.0/charts/gateway-helm/charts/crds/crds/generated
- **CRD upgrades:** Helm doesn't upgrade CRDs in a chart's `crds/` folder. The docs upgrade the CRDs first, then Envoy Gateway. V: https://gateway.envoyproxy.io/v1.10/install/install-helm/
- **Standard channel:** the docs don't require the experimental channel; the CRDs chart offers both. V: same page
- **Missing CRDs:** at startup the controller checks for each optional CRD and skips its watch if it's absent. These include ListenerSet, GRPCRoute, TLSRoute, TCPRoute, UDPRoute and BackendTLSPolicy at `gateway.networking.k8s.io/v1`, and each Envoy Gateway CRD. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/provider/kubernetes/controller.go#L2487-L3236
- **GatewayClass:** the chart creates none. The docs' quickstart creates one, `eg`. The controller's name is `gateway.envoyproxy.io/gatewayclass-controller`. V (code): https://github.com/envoyproxy/gateway/tree/v1.10.0/charts/gateway-helm/templates and https://github.com/envoyproxy/gateway/blob/v1.10.0/charts/gateway-helm/values.tmpl.yaml#L181-L185

## Data plane

- **One Deployment and one Service per Gateway:** they're created in the controller's namespace by default, not the Gateway's. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/gatewayapi/translator.go#L839-L868
  - V: observed in a lab, 2026-11-19: the proxy for the Gateway in namespace `gateway` runs in `envoy-gateway-system`, labelled `gateway.envoyproxy.io/owning-gateway-namespace: gateway`.
- **Proxy labels:** every Envoy resource carries `app.kubernetes.io/name: envoy`, `app.kubernetes.io/component: proxy` and `app.kubernetes.io/managed-by: envoy-gateway`. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/infrastructure/kubernetes/proxy/resource.go#L52-L59
- **A route to a Service with no endpoints** answers 503 with an empty body. V: observed in a lab, 2026-11-19
- **The Service:** `LoadBalancer` by default. Its ports are the Gateway's listener ports. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/kubernetes_helpers.go#L89
- **externalTrafficPolicy:** `Local` by default. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/kubernetes_helpers.go#L98-L100
- **EnvoyProxy:** links to a GatewayClass through `spec.parametersRef`, or to one Gateway through `spec.infrastructure.parametersRef`. The docs say to create the EnvoyProxy first, "to avoid temporary disruption". V: https://gateway.envoyproxy.io/v1.10/tasks/operations/customize-envoyproxy/
- **Service settings** go under `spec.provider.kubernetes.envoyService`:
  - `type` (`LoadBalancer`, `ClusterIP` or `NodePort`);
  - `annotations` and `labels`;
  - `loadBalancerClass`, `allocateLoadBalancerNodePorts`, `loadBalancerSourceRanges` (at most 64);
  - `loadBalancerIP`, IPv4 only, described as deprecated in Kubernetes;
  - `externalTrafficPolicy` (`Local` or `Cluster`);
  - `name`, and `patch` for anything else.
  - V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/shared_types.go#L330-L400
- **Deployment settings** go under `spec.provider.kubernetes.envoyDeployment`: `replicas`, `strategy`, `pod` (annotations, labels, securityContext, affinity, tolerations and more), `container` (image, resources, securityContext, env, volume mounts), `initContainers`, `name` and `patch`. A DaemonSet, an HPA and a PDB are alternatives or additions (`envoyDaemonSet`, `envoyHpa`, `envoyPDB`). V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/shared_types.go#L100-L141 and https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/envoyproxy_types.go#L660-L696
- **Defaults:** 1 replica, with requests of 100m CPU and 512Mi memory. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/shared_types.go#L23-L27
- **Gateway annotations:** a Gateway's `spec.infrastructure.annotations` are copied onto the Envoy Service, Deployment and other generated objects. The EnvoyProxy's `envoyService.annotations` are added to the Service on top. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/gatewayapi/translator.go#L842-L844 and https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/infrastructure/kubernetes/proxy/resource_provider.go#L358-L366
- **`spec.infrastructure`** is in the repo's Gateway API v1.6.3 standard-channel Gateway CRD. V (code): `kubernetes/controllers/gateway-api-crds/crds.yaml`

## Gateway addresses with Cilium LB-IPAM

- **Envoy Gateway and `spec.addresses`:** it accepts the `IPAddress` and `Hostname` types. Only `IPAddress` values reach the Service. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/gatewayapi/address.go and https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/gatewayapi/translator.go#L924-L933
- **They become `externalIPs`:** for a `LoadBalancer` or `NodePort` Service, the addresses go into `spec.externalIPs`. For `ClusterIP`, the first one becomes the cluster IP. Envoy Gateway doesn't set `loadBalancerIP` or any annotation from them. V: https://gateway.envoyproxy.io/v1.10/tasks/traffic/gateway-address/ and V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/infrastructure/kubernetes/proxy/resource_provider.go#L387-L398
- **Gateway status:** with `spec.addresses` set, the Gateway's status lists only those addresses, read from the Service's `externalIPs`. Otherwise it lists the Service's load balancer ingress. V: same page, and V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/gatewayapi/status/gateway.go#L111-L140
- **What Cilium 1.20 LB-IPAM reads:** a Service's `spec.loadBalancerIP` and the annotation `lbipam.cilium.io/ips` (alias `io.cilium/lb-ipam-ips`), comma-separated. It doesn't read `externalIPs`. V (code): https://github.com/cilium/cilium/blob/v1.20.4/operator/pkg/lbipam/lbipam.go#L778-L803 and https://github.com/cilium/cilium/blob/v1.20.4/pkg/annotation/k8s.go#L274-L275
- **Cilium's docs:** `.spec.loadBalancerIP` is "the legacy way", deprecated in Kubernetes v1.24 "but is supported until its future removal". "The new way of requesting specific IPs is to use annotations, `lbipam.cilium.io/ips`." V: https://docs.cilium.io/en/v1.20/network/lb-ipam/. The same page says not to request a pool's first or last IP, but 1.20.4 allows both: a /32 block is valid and the pool's first and last addresses are assignable. V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/k8s/apis/cilium.io/v2/lbipam_types.go#L73-L78
- **So with `spec.addresses`:** LB-IPAM still assigns the Service a different pool address in `status.loadBalancer.ingress`, and the requested address is only an `externalIP`. I: from the two code paths above.
- **Ways to pin an address:** the annotation `lbipam.cilium.io/ips: <ip>` on the Service, set through the Gateway's `spec.infrastructure.annotations` or the EnvoyProxy's `envoyService.annotations`. Or EnvoyProxy `envoyService.loadBalancerIP`, which LB-IPAM also reads. I: from the code paths above.
- **L2 announcements and the two address kinds:** a `CiliumL2AnnouncementPolicy` with `loadBalancerIPs: true` announces `status.loadBalancer.ingress`, and one with `externalIPs: true` announces `spec.externalIPs`. The repo's policy sets only `loadBalancerIPs: true`. V: https://docs.cilium.io/en/v1.20/network/l2-announcements/ and V (code): `kubernetes/configs/lb-ipam/l2-policy.yaml` (the `CiliumL2AnnouncementPolicy` `public`)
- **externalIPs in Cilium's datapath:** the kube-proxy replacement implements "services with externalIPs" when `kubeProxyReplacement=true`, with a default mitigation for CVE-2020-8554 (`bpf.disableExternalIPMitigation` turns it off). V: https://docs.cilium.io/en/v1.20/network/kubernetes/kubeproxy-free/
- **The L2 page names a Helm option `externalIPs.enable=true`,** but Cilium 1.20.4's `values.yaml` has no `externalIPs` key. V: https://docs.cilium.io/en/v1.20/network/l2-announcements/ and V (code): https://github.com/cilium/cilium/blob/v1.20.4/install/kubernetes/cilium/values.yaml

## SecurityPolicy basic auth

- **Attachment:** a SecurityPolicy targets a Gateway, a ListenerSet, an HTTPRoute, a GRPCRoute, a TCPRoute or a UDPRoute, in its own namespace only. Route-level policies take precedence over Gateway-level ones. V: https://gateway.envoyproxy.io/v1.10/concepts/gateway_api_extensions/security-policy/
- **Secret format:**
  - An Opaque Secret with the htpasswd data under the key `.htpasswd`, referenced by `basicAuth.users`.
  - Only the SHA format is accepted: `user:{SHA}<base64 SHA-1>`, unsalted, as `htpasswd -s` writes it.
  - Bcrypt, MD5 (`$apr1$`) and crypt hashes are rejected with "unsupported htpasswd format: please use {SHA}".
  - V: https://gateway.envoyproxy.io/v1.10/tasks/security/basic-auth/ and V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/basic_auth_types.go#L16-L26 and https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/gatewayapi/securitypolicy.go#L3204-L3230
- **Cross-namespace Secret:** the Secret reference goes through Envoy Gateway's cross-namespace check, as any `SecretObjectReference`. I: from https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/gatewayapi/securitypolicy.go#L3171-L3178, which checks it against a ReferenceGrant in the usual Gateway API way.
- **Forwarding the username:** `basicAuth.forwardUsernameHeader: <header>` adds the authenticated username to the request in that header. It was added in v1.4.0. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/basic_auth_types.go#L28-L34 and V: https://gateway.envoyproxy.io/news/releases/notes/v1.4.0/
- **It overwrites a client's value:** Envoy's basic auth filter sets the header with `setCopy`, which removes every existing value of that header and adds the username. V (code): https://github.com/envoyproxy/envoy/blob/v1.40.2/source/extensions/filters/http/basic_auth/basic_auth_filter.cc#L122-L124 and https://github.com/envoyproxy/envoy/blob/v1.40.2/envoy/http/header_map.h#L441-L453
- **Failed authentication** gets a 401 from the filter, so the request isn't forwarded. V: https://gateway.envoyproxy.io/v1.10/tasks/security/basic-auth/

## Forwarded headers, redirects and HSTS

Checked on 2026-11-14.

- **Edge mode by default:** Envoy Gateway sets `use_remote_address: true` unless client IP detection is configured, with zero trusted hops. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/xds/translator/listener.go#L368-L395 and #L144-L150 of the same file
- **`X-Forwarded-Proto`:** with zero trusted hops, Envoy replaces the client's value with `http` or `https`, from whether the downstream connection is TLS. V: https://github.com/envoyproxy/envoy/blob/v1.40.2/docs/root/configuration/http/http_conn_man/headers.rst (section `x-forwarded-proto`)
- **`X-Forwarded-For`:** with `use_remote_address: true`, Envoy appends the peer's address; a client's own entries stay in front of it. V: same page (section `x-forwarded-for`)
- **`Host`:** Envoy changes `:authority` only for a host rewrite, and only then appends the original to `X-Forwarded-Host`. V: same page (section `x-forwarded-host`). Envoy Gateway configures a host rewrite only from a URLRewrite filter or a BackendTrafficPolicy (I).
- **`X-Real-IP`:** Envoy Gateway doesn't set it, and Envoy passes a client's on. I: not found in the translator.
- **Redirect port:** a `RequestRedirect` with `scheme: https` and no `port` redirects to port 443. V: the Gateway API v1.6 `HTTPRequestRedirectFilter.port` field, in the vendored CRDs
- **Gateway-wide response headers:** ClientTrafficPolicy `spec.headers.lateResponseHeaders` (`set`, `add`, `remove`) becomes a header-mutation HTTP filter on the listener. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/clienttrafficpolicy_types.go#L188-L191 and https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/xds/translator/header_mutation.go#L135-L156
- **HSTS over plain HTTP:** browsers ignore `Strict-Transport-Security` received over a non-secure connection. V: https://www.rfc-editor.org/rfc/rfc6797#section-8.1

## Backends outside the cluster (v1.10.0, checked 2026-11-22, not run)

- **`Backend` is off by default.** The controller reconciles it only with `extensionApis.enableBackend: true` in the `EnvoyGateway` config, which the chart takes under `config.envoyGateway`. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/envoygateway_types.go#L423-L433 and https://github.com/envoyproxy/gateway/blob/v1.10.0/charts/gateway-helm/values.tmpl.yaml#L181-L191
- **An endpoint is an FQDN, an IP or a Unix socket,** each with its port. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/backend_types.go#L58-L130
- **TLS to the backend is set on the `Backend` itself:** CA references or the system's well-known CAs, and the SNI. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/backend_types.go#L207-L264
- **`EnvoyPatchPolicy` is a separate switch** in the same block, with a warning that it lets its users inject any proxy configuration. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/envoygateway_types.go#L424-L430
- I: that Envoy resolves an FQDN endpoint through the pod's DNS, so Cilium's `toFQDNs` sees the lookup. Not run here.

## Pod Security on Talos

- **Talos** enforces Pod Security `baseline` cluster-wide (see [talos.md](talos.md)).
- **Envoy containers:** the Envoy and shutdown-manager containers always start from a hardened default:
  - `privileged: false`, `allowPrivilegeEscalation: false`, all capabilities dropped;
  - `runAsNonRoot: true`, user and group 65532;
  - seccomp `RuntimeDefault`.
  - Overrides from the EnvoyProxy are merged on top of it.
  - V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/infrastructure/kubernetes/proxy/resource.go#L512-L565 and https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/infrastructure/kubernetes/resource/resource.go#L113-L128
- **No host access:** the generated proxy Deployment sets no `hostNetwork`, `hostPort` or `hostPath`. V (code): same files
- **Listener ports inside the pod:** a listener on a privileged port (below 1024) listens on the port plus 10000. So 80 becomes 10080 and 443 becomes 10443, with no `CAP_NET_BIND_SERVICE` needed. The Service maps the listener port to it. EnvoyProxy `useListenerPortAsContainerPort: true` turns the shift off. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/gatewayapi/listener.go#L1440-L1458 and https://github.com/envoyproxy/gateway/blob/v1.10.0/api/v1alpha1/envoyproxy_types.go#L686-L691
- **Envoy's other ports:**
  - readiness on 19003 (`/ready`);
  - Prometheus metrics on 19001, unless metrics are disabled;
  - admin on 127.0.0.1:19000.
  - V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/xds/bootstrap/bootstrap.go#L38-L52 and https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/infrastructure/kubernetes/proxy/resource.go#L70-L103
  - The shutdown-manager sidecar listens on `:19002`. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/internal/cmd/envoy/shutdown_manager.go#L33 and #L59
  - Readiness, metrics and the shutdown-manager listen on every address, so they answer on the pod IP. The LB address forwards only the Service's ports. V: observed in a lab, 2026-11-18
- **Controller and certgen:** the chart's controller and certgen Job set:
  - `privileged: false`, `allowPrivilegeEscalation: false`, all capabilities dropped;
  - `readOnlyRootFilesystem`, `runAsNonRoot`, user 65532;
  - seccomp `RuntimeDefault`.
  - The chart templates have no `hostNetwork`, `hostPort` or privileged container.
  - V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/charts/gateway-helm/values.tmpl.yaml#L70-L81
- **Controller ports:** xDS 18000, rate limit 18001, Wasm 18002, metrics 19001, and the webhook on 9443. V (code): https://github.com/envoyproxy/gateway/blob/v1.10.0/charts/gateway-helm/values.tmpl.yaml#L114-L126
- **Pod Security level:** these settings meet `baseline`, and also `restricted`. I: from the security contexts above, checked against the Pod Security Standards' fields.

## Cilium 1.20 alongside Envoy Gateway

- **`gatewayAPI.enabled`:** defaults to `false`. With it on, the chart sets `enable-envoy-config`, and creates the `cilium` GatewayClass (`gatewayAPI.gatewayClass.create: auto`). V (code): https://github.com/cilium/cilium/blob/v1.20.4/install/kubernetes/cilium/values.yaml (the `gatewayAPI` block), https://github.com/cilium/cilium/blob/v1.20.4/install/kubernetes/cilium/templates/cilium-configmap.yaml#L269-L274 and https://github.com/cilium/cilium/blob/v1.20.4/install/kubernetes/cilium/templates/cilium-gateway-api-class.yaml
- **Cilium's own Gateways** use `gatewayAPI.externalTrafficPolicy: Cluster` by default. V (code): same `values.yaml`
- **Cilium's Envoy:** it serves L7 policy, Ingress, Gateway API and L7 visibility. It runs either in the agent pod or as the `cilium-envoy` DaemonSet. V: https://docs.cilium.io/en/v1.20/security/network/proxy/envoy/
- **Whether the DaemonSet runs:** it's off when `l7Proxy: false`. Otherwise `envoy.enabled` decides, and it defaults to on for new installs. `l7Proxy` defaults to `true` ("Enable Layer 7 network policy"). V (code): https://github.com/cilium/cilium/blob/v1.20.4/install/kubernetes/cilium/templates/_helpers.tpl#L172-L184
- **`envoy.enabled: false` with `l7Proxy: true`** runs Envoy in the agent pod instead. I: from the Envoy page above.
- **`l7Proxy: false`** starts no Envoy at all, and turns off L7 policy and L7 visibility. I: from the helper above and the value's description.
- **LB-IPAM** assigns addresses to every `LoadBalancer` Service with no `loadBalancerClass`, or a class Cilium handles (`io.cilium/bgp-control-plane`, `io.cilium/l2-announcer`). It ignores a Service with any other class. V: https://docs.cilium.io/en/v1.20/network/lb-ipam/ and V (code): https://github.com/cilium/cilium/blob/v1.20.4/operator/pkg/lbipam/lbipam.go#L1141-L1158
- **L2 announcements** select Services whose `loadBalancerClass` is unset or `io.cilium/l2-announcer`. With no `serviceSelector`, a policy selects every Service. Neither depends on Gateway API. V: https://docs.cilium.io/en/v1.20/network/l2-announcements/
- **L2 announcements and `externalTrafficPolicy: Local`:** the docs say "The feature is incompatible with the externalTrafficPolicy: Local on services", and that the IP is announced on all matching nodes. V: https://docs.cilium.io/en/v1.20/network/l2-announcements/. The code at v1.20.4 differs: a `Local` Service is announced only from nodes with an alive local backend, so the lease holder has an Envoy pod ([cilium.md](cilium.md#two-nics-replies-devices-and-l2-announcements-cilium-1204-checked-2026-11-21)). V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/l2announcer/l2announcer.go#L412-L414. A Cilium upgrade can change this.
- **`Local` and where Envoy runs:** `Local` answers with one Envoy pod on any node the L2 policy selects, because the lease follows a ready backend, and Envoy logs the client's own address. V: observed on a cluster, 2026-11-21 ([cilium.md](cilium.md#two-nics-observed-cilium-1204-talos-1146-2026-11-21)). With Envoy as a DaemonSet (`envoyDaemonSet`) on exactly those nodes, every possible lease holder has a local Envoy. I: untested.

## cert-manager

- **Gateway support in cert-manager:**
  - It reads Gateways (and ListenerSets) with cert-manager annotations such as `cert-manager.io/cluster-issuer`.
  - It needs `config.gatewayAPI.enabled: true`, and the Gateway API CRDs installed before it starts.
  - It has been beta, not feature-gated, since 1.15.
  - V: https://cert-manager.io/docs/usage/gateway/
- **Listener requirements:** a hostname, `tls.mode: Terminate`, and the Secret in the Gateway's namespace. V: same page
- **ListenerSet support** is alpha, behind `gatewayAPI.enableListenerSet: true` and the `ListenerSets` feature gate. V: same page
- **Envoy Gateway specifics:**
  - A listener's `tls.certificateRefs` can list several Secrets, but Envoy Gateway "only uses one".
  - When cert-manager updates the Secret, Envoy Gateway reloads the proxies with it.
  - V: https://gateway.envoyproxy.io/v1.10/tasks/security/tls-cert-manager/
- **cert-manager in the repo:** chart `v1.21.3`, with `config.gatewayAPI.enabled: true`. V (code): `kubernetes/controllers/cert-manager/`

## Signing writers in at a listener

Run in spikes on Envoy Gateway 1.10.1 on 2026-12-29 and 2026-12-30, on local clusters and the `full` stage; the scripts are on the branches `ingest-sign-in-spike` and `mtls-sign-in-spike`. **R** is run there, **V** is read in the cited source.

- **A policy that Envoy cannot load still reports `Accepted`.** Envoy keeps the old configuration, and a restarted proxy has none. Seen with a JWT key set that is not JSON, and with a CEL rule too large to compile. R
- **A refusal can be answered with 503** by a `BackendTrafficPolicy` with `responseOverride` for 401 and 403. R
- **Basic auth and JWT cannot share one `SecurityPolicy`.** A second route that repeats the paths and matches a bearer token, or the header `X-Forwarded-Client-Cert`, can stand beside the password route. R; V: envoyproxy/gateway#8491
- **JWT:** a policy takes at most 16 providers, with keys inline (`localJWKS`) or fetched. A claim written straight to a header (`claimToHeaders`) removes that header for every request on the listener that carries no token, password writers included. R
- **Client certificates:** `ClientTrafficPolicy.tls.clientValidation` with `mode: VerifyIfGiven` takes certificates of another CA than the listener's own. The listener can write a header from the certificate (`headers.earlyRequestHeaders` with `%DOWNSTREAM_PEER_DNS_SAN%`), and a CEL rule can check `connection.dns_san_peer_certificate`. A CA bundle that is not valid closes that listener's routes and says so in the policy's status. Envoy takes no Ed25519 client certificate. The check is at the handshake, so an open connection outlives its certificate. R
- **A stronger password hash is not coming soon:** envoyproxy/gateway#8969 and envoyproxy/envoy#36278 are open with no milestone. V, read on 2026-12-29
