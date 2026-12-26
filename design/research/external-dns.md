# external-dns (chart 1.23.0, app v0.23.0)

What external-dns reads from Gateway API routes, how it filters, owns and syncs records, and how its chart is set. Gathered on 2026-11-13. **V** is read in the cited source, **I** is inference.

## Release and chart

- **Chart to pin:** `external-dns` 1.23.0, `appVersion` 0.23.0, published 2026-09-30. It is the newest chart release published on or before 2026-10-30. V: https://github.com/kubernetes-sigs/external-dns/releases/tag/external-dns-helm-chart-1.23.0 and V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/Chart.yaml
- **Newer app, no chart yet:** app v0.24.0 and v0.23.1 were published 2026-10-23. No chart release after 1.23.0 existed on 2026-11-13. V: https://github.com/kubernetes-sigs/external-dns/releases
- **Repository:** `helm repo add external-dns https://kubernetes-sigs.github.io/external-dns/`, chart name `external-dns`. V: https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/README.md
- **Replicas:** `replicaCount` is 1 and the schema allows at most 1. external-dns has no leader election, so a second replica would clash. V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/values.yaml
- **Docs for the app:** the Gateway API tutorial and the flag list were read at v0.23.0. V (code): https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/flags.md

## Gateway API sources

- **Sources:** `gateway-httproute`, `gateway-grpcroute`, `gateway-tlsroute`, `gateway-tcproute`, `gateway-udproute`. The chart default is `sources: [service, ingress]`. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/flags.md and V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/values.yaml
- **API versions read:** Gateway, HTTPRoute, GRPCRoute and ListenerSet at `v1`; TLSRoute at `v1alpha2`, deprecated; TCPRoute and UDPRoute at `v1alpha2`, experimental channel only. HTTPRoute and Gateway are in the standard channel from Gateway API v1.0.0. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/sources/gateway-api.md
- **Hostnames:** they come from the HTTPRoute spec and its Gateway listeners. The `external-dns.kubernetes.io/hostname` annotation also works, but the docs strongly recommend the spec. V: same page
- **Targets:** from the Gateway's `status.addresses`. The `external-dns.kubernetes.io/target` annotation on the Gateway overrides them. Only `target` is read from a Gateway; other annotations are read from the route. V: same page, and V (code): https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/source/gateway.go#L523
- **Flags:** `--gateway-namespace`, `--gateway-name` and `--gateway-label-filter` narrow which Gateways are used. `--gateway-listener-sets` needs Gateway API v1.5 CRDs and is off by default; the repo's base turns it on with the chart's `enableGatewayListenerSets`. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/flags.md
- **RBAC the app needs:** get, watch and list on `gateways` and the route kinds in use, and on `namespaces`. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/sources/gateway-api.md
- **The chart grants it:** with `rbac.create: true` it creates a ClusterRole with `gateways` and `namespaces`, plus `httproutes` for `gateway-httproute` (and the matching kinds for the other sources). `listenersets` only with `enableGatewayListenerSets`. V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/templates/clusterrole.yaml
- **Namespaced mode:** `namespaced: true` with `gatewayNamespace` set avoids cluster-scoped RBAC for the Gateway sources. V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/values.yaml
- **Missing CRDs:** I couldn't confirm whether the app starts when a watched route CRD is absent. Enable only the sources whose CRDs exist.

## Filters, policy and ownership

- **`domainFilters`:** a list of domain suffixes, passed as repeated `--domain-filter`. It limits which zones are targets. V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/values.yaml and https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/flags.md
- **Which zone a record goes to is decided by name.** In the AWS provider, `suitableZones` "returns all suitable private zones and the most suitable public zone for a given hostname": a zone matches when the hostname is its name or ends in `.` plus its name, and of the public matches the longest name wins. So with `infra.example.com` and `ci.infra.example.com` both visible, a record under `ci.infra.example.com` goes to the sub-zone. Read on 2026-12-05 in `provider/aws/aws.go` on `master`, through a summary of the file's second half, not line by line; not tried against live zones. The Azure provider looks a record's zone up by name too (`zoneNameIDMapper.FindZone` in `provider/azure/azure.go`); its matching rule is in the `provider` package and was not read.
- **`--zone-id-filter` drops zones by ID while they are listed,** before any record is matched: `if !p.zoneIDFilter.Match(*zone.Id) { continue }`. V (code): `zones()` in https://github.com/kubernetes-sigs/external-dns/blob/master/provider/aws/aws.go, read 2026-12-05. Without it, the domain filters and the credentials decide what external-dns can change.
- **cert-manager's Route 53 solver needs no zone ID either:** `hostedZoneID` is optional, and "the `route53:ListHostedZonesByName` statement can be removed if you specify the (optional) `hostedZoneID`", so without it the solver looks the zone up by name and its IAM user needs that action. V: https://cert-manager.io/docs/configuration/acme/dns01/route53/, read 2026-12-05.
- **`policy`:** required, no default; the chart schema requires it. Values are `sync`, `upsert-only` and `create-only`. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/flags.md and V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/values.yaml
  - `sync` allows creates, updates and deletes.
  - `upsert-only` strips deletions, so a removed route leaves its record behind.
  - `create-only` strips updates and deletions as well.
  - V (code): https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/plan/policy.go
- **`registry`:** `txt` by default. It stores ownership as TXT records in the same zone. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/registry/registry.md
- **`txtOwnerId`:** default `default`. It must be unique per external-dns deployment sharing a zone and must not change over the deployment's life. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/flags.md and https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/registry/registry.md
- **Ownership:** an owned record has a TXT record with `heritage=external-dns,external-dns/owner=<id>,external-dns/resource=<kind/ns/name>`. With an owner ID set, the plan only updates and deletes records owned by it. V (code): https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/endpoint/labels.go and https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/plan/plan.go#L230-L234
- **TXT names:** the TXT name carries the record type, e.g. `a-www.example.com` for an A record. `txtPrefix` and `txtSuffix` are mutually exclusive, can use `%{record_type}`, and count toward the 63-byte label limit. For an apex record the prefix must end in a full stop. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/registry/txt.md
- **`managedRecordTypes`:** default A, AAAA and CNAME. V: https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/flags.md

## Chart values

- **Keys:** `sources`, `provider.name`, `policy`, `registry`, `txtOwnerId`, `txtPrefix`, `domainFilters`, `excludeDomains`, `interval` (`1m`), `env`, `extraArgs`, `extraVolumes`, `extraVolumeMounts`, `podLabels`, `serviceAccount`, `rbac`, `resources`. V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/values.yaml
- **`extraArgs`:** a map or a list. In a map, `key: value` becomes `--key=value`. V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/templates/deployment.yaml
- **Default `securityContext`:** `privileged: false`, `allowPrivilegeEscalation: false`, `readOnlyRootFilesystem: true`, `runAsNonRoot: true`, `runAsUser: 65532`, `runAsGroup: 65532`, capabilities drop `ALL`. V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/values.yaml
- **Default `podSecurityContext`:** `runAsNonRoot: true`, `fsGroup: 65534`, `seccompProfile: RuntimeDefault`. V (code): https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/values.yaml
- **Pod Security restricted:** those defaults cover the restricted profile's required fields. I: from https://kubernetes.io/docs/concepts/security/pod-security-standards/.

## What v0.1's external-dns writes

Checked on 2026-12-19 for the platform's v0.1 `controllers/external-dns`: chart 1.24.0 (app 0.24.0), `txtOwnerId: ${CLUSTER_NAME}`, no `txtPrefix` and no `--txt-wildcard-replacement` (`kubernetes/controllers/external-dns/instance/helmrelease.yaml`).

- **The TXT name is `<type>-<name>`.** The registry's name mapper (`ToTXTName`) prepends `<type>-` to a name's first label when the prefix and suffix hold no `%{record_type}`: `api.ci.example.com` gets `a-api.ci.example.com`, AAAA `aaaa-<name>`, CNAME `cname-<name>`, and the apex `ci.example.com` gets `a-ci.example.com`. It writes only that form; the bare `<name>` TXT is read only, for records made before v0.12.0. V (code): `registry/mapper/mapper.go` and `registry/txt/registry.go` at the tag of chart 1.24.0, https://github.com/kubernetes-sigs/external-dns/tree/external-dns-helm-chart-1.24.0
- **The value is** `heritage=external-dns,external-dns/owner=<txtOwnerId>,external-dns/resource=<source>`. V (code): same files
- **A wildcard keeps its star:** `*.apps.ci.example.com` gets `a-*.apps.ci.example.com`, since no replacement is set. BIND takes that name: a kind run against BIND saw this version write `a-*.apps.live.adi-main.test.` beside the wildcard's A record. ADI refuses a star that is not a name's first label, in every driver, so sync could not delete it. Whether Azure DNS and Route 53 take the name is not tried. V: observed in a kind run on 2026-12-19, not kept in the repo; sync's test fixture holds the name (`cli/internal/dns/ownership_test.go:29`)

## The RFC 2136 provider (v0.24.0, chart 1.24.0, checked 2026-12-10)

Tried in a `kind` cluster against BIND 9.20 taking TSIG updates, outside Flux.

- **It is `provider.name: rfc2136`,** with the server, port, zone, key name and algorithm as flags. The TSIG secret comes from a Secret through `EXTERNAL_DNS_RFC2136_TSIG_SECRET`. The port has no default. **L.**
- **`policy: sync` needs `--rfc2136-axfr`,** so the DNS server must allow zone transfers to the key, not only updates. Without `--rfc2136-min-ttl` records have TTL 0. **L.**
- **One Ingress got its record** and deleting it removed the record. **L.**
