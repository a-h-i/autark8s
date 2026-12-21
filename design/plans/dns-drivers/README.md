# DNS drivers: plan

A plan, not a description of the repo. Built so far: the schema, the Go SDK, the drivers for Azure DNS, Google Cloud DNS, RFC 2136 and Route 53, each with its image, and the bridge that runs them in a cluster as its sidecars, in [adi/](../../../adi/README.md), released on their own tags ([the release flow](../../../docs/contributing/release-flow.md#9-adis-releases)).

**Goal:** a cluster's DNS is stated, and `cluster sync` makes it. That covers its zone, the delegation to it, its API record, its app zones and the credential external-dns and cert-manager write with. An adopter's repo holds no DNS code.

**Tracked in:** [#564](https://github.com/a-h-i/autark8s/issues/564).

**Guided by:** [the project model](../../the-project-model.md): a cluster's names and its DNS provider are stated; the zones, records and credentials follow; `cluster sync` acts.

**State:** the interface, its contract, and the outcome and names of `cluster sync` making DNS are decided ([outline.md](outline.md)). The iterations below build it.

## How DNS works today

- **The platform derives the records, not the zones.** The cluster module's `dns_records` output lists an A record on the API's name for each control plane. It is built from the topology alone.
- **The adopter writes the rest.** Each cluster root carries its own `dns.tf`: the provider, the cluster's zone, the delegation from a parent, the API record, app zones, and a credential for external-dns and cert-manager. In one real project, five clusters carry the same file with three values changed.
- **Everything else in a cluster's root follows from the topology.** DNS is the only reason an adopter edits it.

## ADI: the Autark8s DNS Interface

DNS is made by drivers, the way Kubernetes uses CNI and CSI plugins: the platform defines the interface, and a driver implements it for one kind of provider.

- **A driver is an executable,** named `autark8s-dns-<driver>` and installed through mise like the project's other tools. It can be written in any language.
- **It speaks a versioned protocol.** The operation is its first argument; the input is JSON on stdin, including the provider's settings and credentials; the result is JSON on stdout. A failure exits non-zero with a JSON error: a code, a message, and whether a retry could help.
- **Operations are granular and idempotent,** each by name. Running one twice leaves the same result.
- **The CLI reconciles, once for every driver:**
  - it works out the wanted state from the topology;
  - it lists what exists through the driver and diffs the two;
  - the dry run shows the changes; `--apply` calls the operations;
  - it decides what is autark8s's: a TXT marker for each record, a marker at a zone's apex, a fixed name for each writer (`autark8s-<cluster>-<writer>`);
  - it passes credentials on stdin, never in arguments, and encrypts a credential a driver returns into the cluster's secrets at once.

  A driver knows nothing of autark8s's rules: it is a thin layer over a provider's API.

### Operations

| Operation                                            | Required | Does                                                                                               |
| ---------------------------------------------------- | -------- | -------------------------------------------------------------------------------------------------- |
| `version`                                            | yes      | The protocol versions the driver speaks                                                            |
| `capabilities`                                       | yes      | The optional operations it supports. Takes the provider's settings: a setting can add a capability |
| `records-list <zone>`                                | yes      | A zone's records                                                                                   |
| `records-apply <zone>`                               | yes      | A batch of creates, updates and deletes in one zone                                                |
| `zone-get`, `zone-ensure`, `zone-delete`             | no       | A zone by name; `zone-ensure` returns its name servers                                             |
| `writer-list`, `writer-ensure`, `writer-delete`      | no       | An identity at the provider. `writer-ensure` returns its credential only when it makes one         |
| `writer-grant-list`, `writer-grant`, `writer-revoke` | no       | An identity's right to write one zone                                                              |
| `atomic-batch`                                       | no       | Not an operation: says a batch applies all or nothing                                              |

A delegation is not an operation: it is NS records in the parent zone, written with `records-apply` through the parent's driver.

### Optional capabilities

As in CSI, where a driver without snapshots or volume expansion still serves volumes:

- **The CLI reads `capabilities` first** and never calls an operation the driver did not declare.
- **The platform runs on the required core alone:** records in a zone that already exists.
- **No zone capability:** the cluster never gets a zone of its own. Its records, the bridge's external-dns and DNS-01 use `dns.infra.zone`, with external-dns's domain filter limited to names under `<cluster>.<infra>`. The dry run says that the cluster's writer covers the whole parent zone. The driver's capabilities decide it, so `--check` and `--files-only` render the bridge without listing zones.
- **No writer capability:** the operator states a credential in the cluster's secrets. Without one, external-dns and cert-manager's DNS-01 are not set up, and the cluster runs without them.
- **Refused early:** `check` and the `sync` dry run refuse a topology that needs a capability the chosen driver lacks and that has no fallback, before anything is applied.

### Shipped in tree

- The ADI spec, and a conformance test any driver can run against itself.
- Drivers for RFC 2136, Azure DNS, Route 53 and Google Cloud DNS. The cloud drivers are Go on each cloud's own SDK; RFC 2136 uses a Go DNS library.
- **One schema, two transports.** ADI's operations and messages are a `.proto` schema; the exec form's JSON is its proto3 JSON mapping. Exec and JSON is required of every driver, so any language can write one, and is enough for the CLI. A driver that runs in a cluster also serves gRPC, long-running over a Unix socket, declared in `version`: the bridge reaches it only that way, reusing the driver's cloud login across calls.
- **A driver is released on its own tag,** `adi/drivers/<driver>/vX.Y.Z`, apart from the platform's releases: as an image for the cluster, where it runs as a sidecar of the bridge serving gRPC on a Unix socket, and as an archive for each platform, which a project's `mise.toml` installs so the CLI can run it. A project takes only the drivers it names.
- **A Go SDK carries both.** A driver implements one Go interface and gets `autark8s-dns-<driver> <operation>` and `autark8s-dns-<driver> serve`. The SDK's own tests cover both transports once; a driver's conformance test covers its operations once.

## A cluster's names

A cluster has two kinds of names, and they behave differently:

|                       | Infra names                                          | App names                                                                        |
| --------------------- | ---------------------------------------------------- | -------------------------------------------------------------------------------- |
| Example               | `grafana.ci.infra.example.com`, the API              | `dev.example.com`, `wiki.example.org`                                            |
| The zone              | Derived: `<cluster>.<infra domain>`                  | Stated per cluster                                                               |
| Its parent            | The project's infra zone, the same for every cluster | Any domain the adopter owns                                                      |
| Its provider          | The project's infra provider                         | Each app zone names its own; one cluster can use several                         |
| When the cluster goes | The zone goes with it                                | Open: the zone is kept and only the cluster's rights are revoked, or it goes too |

- **external-dns runs once per provider** the cluster writes to, each instance limited to that provider's zones. The cluster's providers decide which instances it gets.
- **A writer per cluster and provider:** each instance writes with its own credential, with rights on only that cluster's zones at that provider.

## How it works

The names below are decided ([outline.md](outline.md)). The example is a cluster `ci` using two providers.

### The files

```text
my-project/
├── autark8s.yaml                     stated: the providers, the infra domain
├── mise.toml                         installs the drivers: autark8s-dns-azure, autark8s-dns-route53
├── dns/
│   ├── main.sops.yaml                a provider's credential, the admin's: one per named provider
│   └── aws.sops.yaml
├── topology/clusters/ci.yaml         stated: the cluster's app zones
└── kubernetes/ci/controllers/
    ├── dns-main.sops.yaml            a writer per cluster and provider, in the driver's own shape
    ├── dns-aws.sops.yaml
    └── generated/                    derived by sync: one external-dns per provider
```

### `autark8s.yaml`

```yaml
dns:
  infra:
    zone: infra.example.com # each cluster's infra zone is <cluster>.infra.example.com
    provider: main
  providers:
    main:
      driver: azure # runs autark8s-dns-azure
      settings: # passed to the driver as they are
        subscription_id: 00000000-0000-0000-0000-000000000000
        resource_group: infra-dns
      credentials: dns/main.sops.yaml
    aws:
      driver: route53
      credentials: dns/aws.sops.yaml
  zones:
    example.com: { provider: main } # exists; only delegations are written into it
    dev.example.com: { provider: main, parent: example.com }
    stage.example.com: { provider: main, parent: example.com }
    wiki.example.org: { provider: aws } # exists; clusters write records into it
```

- **Providers are named once,** each with its driver, its settings and its credentials file. A named provider is one account: two accounts at one cloud are two providers.
- **The infra domain and its provider are stated once.** Each cluster's infra zone follows from its name.
- **App zones are stated once, for the project,** each with its provider and, when sync makes it, its parent. Clusters refer to them by name, so two clusters can share a zone or a parent.
  - A zone with a `parent` is made by the first sync that needs it, delegated from its parent, and kept when a cluster that uses it goes.
  - A zone with no `parent` exists already and may be served by a cluster autark8s doesn't run. Sync writes only its own records there, each with a marker, and never its apex.

### `topology/clusters/ci.yaml`

```yaml
dns:
  app_zones: [dev.example.com, wiki.example.org] # names from autark8s.yaml's dns.zones
```

### What `cluster sync ci` does

```text
read          autark8s.yaml and the topology  →  wanted:
                infra zone  ci.infra.example.com   @main   parent infra.example.com
                api record  api.ci.infra.example.com  A 10.0.0.10
                app zone    dev.example.com        @main   parent example.com
                app zone    wiki.example.org       @aws    (exists)
                writers     ci@main → ci.infra.example.com, dev.example.com
                            ci@aws  → wiki.example.org

per provider  autark8s-dns-<driver> capabilities         settings and credentials on stdin
              zone-get, records-list, writer-list
diff          against what exists and carries autark8s's markers
dry run       the plan, by provider; the fallbacks it takes

--apply, in order:
  1. zone-ensure    ci.infra.example.com @main          → its name servers
  2. records-apply  infra.example.com: NS ci            through the parent's provider
  3. records-apply  ci.infra.example.com: A api, and the markers
  4. zone-ensure    dev.example.com, then its NS into example.com
  5. writers        ci@main, ci@aws: ensured, granted, or left to the operator
                    a returned secret goes straight into dns-<provider>.sops.yaml
  6. writes         kubernetes/ci/controllers/generated/: the bridge, external-dns and cert-manager's solvers
```

Steps 1 to 3 finish before `cluster bootstrap`, which reaches the API by its name.

### In the cluster: the ADI bridge

external-dns and cert-manager reach DNS through the same drivers `sync` uses, in the bridge's image. The bridge and its manifests are built ([adi/README.md](../../../adi/README.md#the-bridge)); publishing the image, and `sync` writing each cluster's part, are not:

- **For external-dns,** the bridge is its webhook provider, as a sidecar on `localhost` in each external-dns pod: external-dns's records turn into `records-list` and `records-apply` calls. The webhook protocol has no authentication, so it is never exposed beyond the pod.
  - **The names of its ownership records are fixed from the first install:** the prefix `_%{record_type}-owner.` and the wildcard word `_wildcard`. ADI refuses a star that is not a name's first label, and so does Azure DNS. An underscore is in no app's host name, so neither can take an app's name. A change of either leaves every record without an owner.
- **For cert-manager,** the bridge is a small RFC 2136 server, one Deployment for the cluster. cert-manager's own `rfc2136` solver sends it the challenge's TXT record with a TSIG key named after the provider; the bridge writes it through that provider's driver, for any driver, and refuses a zone that isn't the provider's. The TSIG secret is generated per cluster and provider; cert-manager never sees a cloud credential.
- **Each runs the provider's driver** with its settings and the cluster's writer secret for that provider. Neither tool, nor the CLI, reads the secret's shape: only the driver does.
- **Its settings are in `bridge.yaml`,** which a `configMapGenerator` in `generated/` makes into the ConfigMap `adi-bridge`, with its hash in the name. A change rolls both the RFC 2136 server's pod and external-dns's; the bridge does not reload. `sync` writes the values out, with no `${…}`, since the hash is taken before Flux substitutes. The secrets are mounted as folders and read on each call, so a rotation rolls nothing.
- **Not an operator:** no custom resources and no control loop of its own. external-dns and cert-manager stay the controllers; each call to the bridge becomes one or two driver runs.
- **No aggregated API:** cert-manager's webhook solver would need one, and while it is down every client listing the API groups is affected (namespace deletion waits, and possibly Helm). The webhook solver is the fallback if the RFC 2136 route fails.

So the generated config is the same for every driver:

```yaml
# what kubernetes/ci/controllers/generated/ sets, per provider the cluster writes to
external-dns:
  provider: webhook # the ADI bridge, as a sidecar
  bridge: { provider: main, secret: dns-main } # its driver and settings are in bridge.yaml
  domainFilters: [ci.infra.example.com, dev.example.com]
  txtOwnerId: ci-main # instances and clusters never claim each other's records
cert-manager:
  solver: { rfc2136: adi-bridge, tsigKeyName: main, zones: [ci.infra.example.com, dev.example.com] }
```

- **external-dns runs once per provider** the cluster writes to; the cluster gets a second instance only when it adds a zone at a second provider. The platform's base holds one instance today, and `sync` needs it split first.
- **One ClusterIssuer** holds a solver per provider, each limited to its zones.
- **A new driver works in the cluster** with no change to the CLI, the bridge or the tools' config.
- **The user doesn't choose or patch** external-dns or cert-manager: stating a zone brings them in.

### When a driver lacks a capability

| Missing                       | What happens                                                                                                                                                          |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `zones`                       | No infra zone of its own, for good: the records go into `infra.example.com`, under `<cluster>.infra.example.com`, with no delegation. An app zone must exist already. |
| `writers` and `writer-grants` | The operator fills `dns-<provider>.sops.yaml` and grants its rights by hand.                                                                                          |
| No infra provider stated      | `sync` prints the infra records for the operator to create.                                                                                                           |

The dry run shows each fallback; `check` refuses only what has none.

## Spikes

0. **The bridge:** an exec driver behind external-dns's webhook provider, and behind cert-manager's `rfc2136` solver through the bridge's RFC 2136 server, against a DNS server and a test ACME server. What a driver call costs, what happens when the driver fails, and what an unavailable aggregated API does to the rest of the cluster, for the fallback.
1. **The writer credential's path:** a driver makes it, the CLI encrypts it into the cluster's secrets, and external-dns and cert-manager use it, without anyone handling it.
2. **Ordering:** the delegation and the API record must resolve before `cluster bootstrap` reaches the API by name.
3. **Taking over existing DNS:** an adopter's zones, records and credentials made by OpenTofu move to driver ownership without recreating a zone. Markers are added; nothing is deleted. external-dns's records are handed to the bridge's external-dns by hand.
4. **The RFC 2136 driver on the dev platform:** records and delegations against its DNS server, end to end.

## Iterations

| #   | Iteration                                                                                                                                                                                                                                                                                                                  | Tracker                                              | Pull request                                                                                           | State       |
| --- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------ | ----------- |
| 1   | Driver images and archives, the bridge running them as sidecars, and ADI's first release: signed, amd64 and arm64                                                                                                                                                                                                          | [#564](https://github.com/a-h-i/autark8s/issues/564) | [#759](https://github.com/a-h-i/autark8s/pull/759), [#762](https://github.com/a-h-i/autark8s/pull/762) | merged      |
| 2   | `cluster sync` makes a cluster's DNS: infra and app zones, delegations, writers, the rendered bridge; `check` refuses a missing capability                                                                                                                                                                                 | [#564](https://github.com/a-h-i/autark8s/issues/564) | [#760](https://github.com/a-h-i/autark8s/pull/760), [#768](https://github.com/a-h-i/autark8s/pull/768) | merged      |
| 3   | `cluster sync` takes a cluster off `dns.tf`: it adopts the zones and records, removes the resources from the OpenTofu state and deletes `dns.tf`; deletes nothing at a provider and writes no external-dns ownership record, which the runbook hands over by hand ([plan](iterations/3-update-off-dns-tf.md), in progress) | [#564](https://github.com/a-h-i/autark8s/issues/564) | [#809](https://github.com/a-h-i/autark8s/pull/809)                                                     | in progress |
| 4   | The v0.1 DNS components leave the catalogue: a new cluster gets DNS by stating it; clusters from v0.1 keep working until v0.3.0 ([plan](iterations/4-dns-components-leave-the-catalogue.md), built, in review)                                                                                                             | [#836](https://github.com/a-h-i/autark8s/issues/836) |                                                                                                        |
| 5   | A cluster's domain comes from `dns.infra.zone`: sync writes `DNS_DOMAIN`, and nobody sets it by hand ([plan](iterations/5-the-domain-comes-from-the-infra-zone.md), draft)                                                                                                                                                 | none yet                                             |                                                                                                        |

## Open questions

- The writer levels: the driver makes the writer (`writers`), grants rights to one the operator made (`writer-grants`), or neither.
- Whether a cluster's root becomes the platform's entirely once DNS leaves it.
- How the conformance test runs against a cloud driver: a real account, or a provider's emulator.
