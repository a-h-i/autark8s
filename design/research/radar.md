# Radar

What Radar (Skyhook) 1.21.2 ships, how it signs people in, what its service account may do, and how it finds metrics. Chart `radar` 1.21.2, checked on 2026-11-24. The Prometheus facts under [Impersonation and RBAC](#impersonation-and-rbac) were checked again on 1.21.4 on 2026-11-25. **V** is read in the cited source, **I** is inference.

## The chart and the image

- **Chart:** `radar` from the Helm repository `https://skyhook-io.github.io/helm-charts`; 1.21.2 is the newest, released 2026-11-23. Releases come every few days. V: https://skyhook-io.github.io/helm-charts/index.yaml, https://github.com/skyhook-io/radar/releases
- **Licence:** Apache 2.0. V: https://github.com/skyhook-io/radar/blob/v1.21.2/LICENSE
- **Image:** `ghcr.io/skyhook-io/radar`, tag the chart's `appVersion` by default. V (code): https://github.com/skyhook-io/radar/blob/v1.21.2/deploy/helm/radar/values.yaml
- **Port:** the Service listens on 9280 (`service.port`), ClusterIP. V (code): same `values.yaml`
- **Pod labels:** `podLabels` labels the pods; the Service's selector is the chart's own, so a label the selector must carry needs a post-renderer. V (code): same `values.yaml`
- **Pod security:** non-root UID 65532, read-only root filesystem, no privilege escalation, all capabilities dropped. V (code): same `values.yaml`
- **Resources:** requests 200m CPU and 256Mi, limits 2 CPU and 1Gi; `GOMEMLIMIT` follows the limit. V: https://github.com/skyhook-io/radar/blob/v1.21.2/deploy/helm/radar/README.md
- **One replica,** `replicaCount: 1`. The timeline is in memory by default (`timeline.storage: memory`), and `persistence.enabled` is false. V (code): same `values.yaml`
- **Routing:** `ingress` or `httpRoute`, one or the other; both off by default. V (code): same `values.yaml`
- **Usage reporting** is off unless `usageReporting.enabled: true`. V (code): same `values.yaml`
- **MCP:** `mcp.enabled` is true by default; its exec and HTTP tools are off. V (code): same `values.yaml`

## Sign-in

- **Modes:** `auth.mode` is `none` (default), `proxy` (trusted headers) or `oidc`. V (code): same `values.yaml`
- **OIDC values:** `auth.oidc.issuerURL`, `clientID`, `existingSecret` with `clientSecretKey` (default `client-secret`), `redirectURL`, `usernameClaim`, `groupsClaim` (default `groups`), `scopes`, `usernamePrefix`, `groupsPrefix`, `enablePKCE` (default false), `backchannelLogout` (default false). V (code): same `values.yaml`
- **The callback** is `<host>/auth/callback`. V: https://github.com/skyhook-io/radar/blob/v1.21.2/docs/authentication.md
- **Default scopes** are `openid`, `profile`, `email` and `groups`; set `scopes` when the IdP rejects `groups`. V (code): https://github.com/skyhook-io/radar/blob/v1.21.2/internal/auth/oidc.go
- **Claims to identity:** the groups claim may be a string or a list. The prefixes are prepended to the username and to every group; nothing filters or renames a value. An identity with a `system:` user or group is refused. V (code): same `oidc.go`
- **`usernameClaim`:** empty uses `email`, falling back to `sub`. When set, a token without that claim is refused. V (code): same `values.yaml`
- **The session** is a cookie signed with `auth.secret` or `auth.existingSecret`. Empty, Radar generates a key at start, so a restart ends every session. V (code): same `values.yaml`
- **`auth.cookieTTL`** (default 4h) is sliding: a request past half the TTL re-issues the cookie with the same user and groups. A session in use doesn't expire, and its groups are those of sign-in. V (code): https://github.com/skyhook-io/radar/blob/v1.21.2/internal/auth/middleware.go
- **Logout** follows the IdP's `end_session_endpoint` when discovery lists one. V: same `authentication.md`
- **Radar's docs advise a client of Radar's own,** apart from the API server's. V: same `authentication.md`

## Impersonation and RBAC

- **With sign-in on,** reads come from a shared cache under the service account and are filtered per person by SubjectAccessReview: namespaced kinds by the namespaces the person may see, cluster-scoped kinds by the person's own `list`. Writes, logs, exec, port-forward and Helm actions impersonate the person. V: same `authentication.md`
- **The service account** gets `impersonate` on users and groups and `create` on SubjectAccessReviews. Kubernetes can't limit `impersonate` to some users, so its token is effectively cluster-admin; the docs say to run Radar in its own namespace behind NetworkPolicy. V (code): https://github.com/skyhook-io/radar/blob/v1.21.2/deploy/helm/radar/templates/clusterrole.yaml; V: same `authentication.md`
- **Secrets:** with sign-in on, the service account always gets cluster-wide `get`, `list`, `watch` on Secrets, whatever `rbac.secrets` says; each read is re-checked as the person. `rbac.viewRBAC` and `rbac.viewWebhooks` also turn on. V (code): same `values.yaml`
- **Opt-ins:** `rbac.podLogs` (default true), `rbac.podExec`, `rbac.portForward` (default false), `rbac.helm` (default false; grants the service account `create`, `update`, `patch`, `delete` on `*/*` in no-auth installs), `rbac.traffic` (default true; reads only the Secret `hubble-relay-client-certs`). `disableExec` turns shells off for everyone. V (code): same `values.yaml` and `clusterrole.yaml`
- **Metrics:** `rbac.metrics` (default true) reads the `metrics.k8s.io` API. Charts from Prometheus are discovered in the cluster, or set with `traffic.prometheusUrl`. V (code): same `values.yaml`
- **Discovery finds Prometheus, VictoriaMetrics and Thanos only:** a fixed list of Service names and namespaces, then a scan that admits a Service only on a Prometheus-family name, label or port name. Mimir's Services (`app.kubernetes.io/name: mimir`) match none. It probes each candidate directly at its Service address, not through the API server's proxy. V (code): https://github.com/skyhook-io/radar/blob/v1.21.4/pkg/prom/discovery.go, https://github.com/skyhook-io/radar/blob/v1.21.4/internal/prometheus/discovery.go
- **Headers need an explicit URL:** `traffic.prometheusHeaders` (such as a tenant's `X-Scope-OrgID`) is sent only to `traffic.prometheusUrl`, never to a discovered Service. `traffic.prometheusClusterLabels` keeps every chart to series with those labels; a tenant header alone doesn't prove one cluster. V (code): same `values.yaml`; V: https://github.com/skyhook-io/radar/blob/v1.21.4/docs/workload-metrics.md
- **Who sees which metrics:** Radar queries Prometheus with its own access, and checks each request as the person (1.21.4; `auth.go` is unchanged since 1.21.2). A chart of one resource needs `get` on that resource. Raw PromQL, metric discovery, alert rules and the cluster-wide aggregate need `list` on pods in every namespace, which `view` grants, so whoever holds `view` on the whole cluster sees every series the backend holds for it, `kube-system` and nodes included. V (code): https://github.com/skyhook-io/radar/blob/v1.21.4/internal/prometheus/auth.go; V: https://github.com/skyhook-io/radar/blob/v1.21.4/docs/authentication.md
- **The cluster label is verified, not only sent:** with `traffic.prometheusClusterLabels` set, Radar reads the labels back on each metric's series. It withholds a view whose series carry another cluster's value, or inconsistent project or location labels, and pins the labels it verified on later queries. V (code): https://github.com/skyhook-io/radar/blob/v1.21.4/internal/prometheus/view_scope.go; V: https://github.com/skyhook-io/radar/blob/v1.21.4/docs/workload-metrics.md
- **The traffic map** dials Hubble Relay with the client certificate in `hubble-relay-client-certs`; Hubble flows aren't filtered by the person's RBAC. V (code): same `values.yaml`; I: `authentication.md` gates Kubernetes objects and Prometheus queries, and names no check on flows

## Observed (2026-11-24)

- **Shells and followed logs** work through Envoy Gateway, with a `BackendTrafficPolicy` of `requestTimeout: 0s` and `streamIdleTimeout: 3600s` on the route. V: observed on two clusters
- **Prometheus:** with `traffic.prometheusUrl` empty, Radar discovers none in the cluster, and its Prometheus charts stay empty. The cause: discovery doesn't recognise Mimir, and a tenant header needs an explicit URL (above). V: observed on two clusters

## Several clusters

- **One Radar per cluster;** the open-source edition has no search across clusters. Radar Cloud and Radar Hub join clusters through an outbound tunnel (`cloud.*`). V: https://radarhq.io/docs/configuration/in-cluster
