# DNS and certificates

Serve a cluster's apps over HTTPS at names in your own DNS zone, with no record or certificate to manage by hand: each route gets its DNS record and its certificate on its own.

**Built from:**

- [Envoy Gateway](https://gateway.envoyproxy.io), an implementation of Kubernetes' Gateway API. It is the cluster's shared Gateway, which the apps autark8s ships attach to.
- [external-dns](https://kubernetes-sigs.github.io/external-dns/). It writes a DNS record for each route, through the ADI bridge and your provider's driver.
- [cert-manager](https://cert-manager.io). It gets and renews a certificate from each declared ACME server ([Let's Encrypt](https://letsencrypt.org) by default) for each name.

**Use it when** a cluster serves anything that people or other systems reach by name. Most clusters do, and [Observability](observability.md) needs it on the cluster that holds the stack.

**Skip it when** a cluster serves nothing outside itself. Such a cluster takes the self-signed issuer and has no writer file (step 1, then step 4).

**You need:**

- a DNS zone at a provider that has a driver: Route 53, Azure DNS, Google Cloud DNS, Cloudflare, Hetzner or an RFC 2136 server ([DNS](../project/dns.md#the-drivers-and-their-credentials));
- credentials that may change records in that zone, one writer for each cluster and provider (step 3);
- optionally, an email address for your ACME account (step 2).

## How it works

- **One Gateway by default:** autark8s gives a cluster one shared Gateway, so its apps are reached, named and given certificates the same way. It is Envoy Gateway's, on addresses from the cluster's load-balancer pool, which come from its vSwitch file ([Topology](../project/topology.md#vswitchesnameyaml-one-per-vswitch)).
- **external-dns** writes the records of the cluster's HTTPRoutes into your DNS zone, through the provider's driver.
- **cert-manager's** `ClusterIssuer`s (the issuers each cluster selects under [`certificates.issuers`](../project/topology.md#certificatesissuers-which-issuers-a-cluster-runs) in `topology/clusters/<cluster>.yaml`) prove each name to the ACME server with a TXT record in the same zone, through the same driver, so no name has to be reachable first. `autark8s cluster add` seeds that list from `autark8s.yaml` (which starts with `letsencrypt-dns01`); a cluster whose file has no `certificates` runs no `ClusterIssuer`.
- **An app** brings its own `ListenerSet` and certificate, in a namespace with the label `autark8s.org/gateway-attach: "true"` ([Adding an app](../runbooks/add-an-app.md)).
- **Your own gateways:** the shared Gateway is a default, not the only way in. A cluster can run gateways, ingress controllers and traffic policies of your own beside it, or leave `infra:envoy-gateway` out. The apps autark8s ships attach to the shared Gateway, so a cluster without it reaches them another way.

## 1. State the DNS and add the Gateway

Give the project its DNS provider and domain, and the cluster its app zones, with the commands in [DNS](../project/dns.md#give-a-cluster-dns). Then add the Gateway:

```sh
autark8s cluster component add <cluster> infra:envoy-gateway
```

`autark8s cluster sync` writes the cluster's `external-dns`, and for the issuers selected under `certificates.issuers` in `topology/clusters/<cluster>.yaml`, writes `ClusterIssuer`s in `configs/generated/clusterissuers.yaml` (plus the standalone ADI bridge when an opted-in ACME issuer has a DNS writer file) ([DNS](../project/dns.md#the-clusters-records-and-certificates)); there is no component to add for them. A cluster that serves nothing to the outside needs no writer file: give it `selfsigned` alone, with [`autark8s cluster issuer add` and `remove`](../project/topology.md#certificatesissuers-which-issuers-a-cluster-runs).

## 2. Check the domain and set the ACME issuers

In `autark8s.yaml`, once for every cluster. `autark8s dns provider add` and `autark8s dns infra set` write the domain; edit the issuers by hand:

| Setting                            | Set it to                                                                                                                                                                                | Used by                                                                            |
| ---------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `dns.infra.zone`                   | The name of your zone (`infra.example.com`). The platform's own names are under `<cluster>.<dns.infra.zone>`; an app's name is free ([the convention](../../design/ingress.md#5-names)). | The names of the platform's apps, the ingest's name (`<cluster>.<dns.infra.zone>`) |
| `certificates.issuers.<name>.acme` | One or more named ACME DNS-01 issuers (`server`, optional `email` and `ca_roots`, `challenge: dns01`); `autark8s init` writes `letsencrypt-dns01`                                        | `configs/generated/clusterissuers.yaml` (`ClusterIssuer/<name>`)                   |

`autark8s cluster sync` writes to each cluster's `cluster-vars.yaml`: `DNS_DOMAIN` from `dns.infra.zone`; `ACME_EMAIL` when `certificates.issuers.letsencrypt-dns01.acme.email` is set; and `CLUSTER_ISSUER` from `certificates.default_issuer`, or the sole `certificates.issuers` entry, in `topology/clusters/<cluster>.yaml`. Flux substitutes them wherever a manifest says `${DNS_DOMAIN}`, `${ACME_EMAIL}` or `${CLUSTER_ISSUER}`, your own apps' included. Never set any of them by hand: `check` and `cluster sync` refuse a `kubernetes/settings/dns-vars.yaml` that sets one, and `check` refuses `CLUSTER_ISSUER` in any `kubernetes/settings/*-vars.yaml`. A project with a cluster must state `dns.infra.zone`; a project with no ACME issuer omits `certificates`; a cluster without a writer file gets no external-dns and no ACME issuer. A cluster's `api_hostname` is below `<cluster>.<dns.infra.zone>`.

- Adding a new ACME issuer to `autark8s.yaml` later does not add it to existing clusters automatically: opt each cluster into it with `autark8s cluster issuer add <cluster> <issuer>`.

- external-dns touches only the zones the cluster writes (excluding any zone below it held at another provider), or `<cluster>.<dns.infra.zone>` in an infra zone it shares, and marks each record with a TXT record that holds `<cluster>-<provider>`. [Adding an app](../runbooks/add-an-app.md) says how a cluster takes a name outside that domain.
- The ingest's name gets a record and a certificate only when it is in a zone the observability cluster writes. `<cluster>.<dns.infra.zone>`, which it has without a `url`, is one while `dns.infra.provider` is stated. A `url` in [`observability.ingest`](../project/settings.md#observabilityingest) has to be a name under it, or in one of the cluster's `dns.app_zones`.
- An `https://` ACME directory URL is accepted (see [Settings](../project/settings.md#certificatesissuers) for URL rules), including Let's Encrypt staging or a private ACME server.
- For a private ACME server, list its PEM CA root files in `ca_roots` on that issuer (or alias `trust.roots`, as [Settings](../project/settings.md#certificatesissuers) shows). `ca_roots` works on any ACME issuer key, including `letsencrypt-dns01`. Issuers omitting `ca_roots` keep `cert-manager`'s public system roots.
- Forgejo, LGTM and Radar use the sole issuer listed for their cluster. With several issuers or a custom manifest, choose the [default](../project/topology.md#certificatesissuers-which-issuers-a-cluster-runs) with `autark8s cluster issuer default <cluster> <issuer>`. A patch to one app’s `issuerRef` still takes precedence.

## 3. Write the credentials

Bare metal has no cloud identity for a pod to assume, so each cluster signs in to a provider with a writer credential of its own, in a Secret encrypted to the admins and the cluster's key: `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`. Sync writes a cluster's external-dns for a provider, and when the cluster also opts into an ACME issuer in `topology/clusters/<cluster>.yaml`, its standalone ADI bridge and ACME `ClusterIssuer`s, once that file exists.

`autark8s cluster dns add` in step 1 already writes this file for that zone's provider when the cluster has none. Run `writer add` only for a provider with no app zone (such as `dns.infra.provider` alone, or a cluster with no app zones), or when rotating or changing its writer ([DNS](../project/dns.md#the-clusters-writer)). It asks for the writer identity (when the driver can grant zones) and the credentials the driver takes, and writes the file:

```sh
autark8s cluster dns writer add <cluster> <provider>
```

The credentials are not shown as you type them, and are not in your shell history. autark8s writes them only encrypted. A credential that is a file, such as Google's `credentials_json`, is asked for by its path: that file is yours, and stays readable until you delete it. The writer's identity is no secret, and shows as you type it.

## 4. Sync, push and check

```sh
autark8s cluster sync <cluster>
```

Commit and push what sync wrote. Once the cluster's `infra-configs` layer is Ready:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl get clusterissuer
kubectl -n gateway get gateway
```

The issuer is Ready, and the Gateway has an address from the cluster's pool.

## Where to go next

- [A public address doesn't answer](../troubleshooting/public-address-not-answering.md): what can go wrong on the way in.
