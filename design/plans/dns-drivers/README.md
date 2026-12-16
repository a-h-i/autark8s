# DNS drivers: plan

A plan, not a description of the repo: nothing here is built yet.

**Goal:** a cluster's DNS is stated, and `cluster sync` makes it. That covers its zone, the delegation to it, its API record, its app zones and the credential external-dns and cert-manager write with. An adopter's repo holds no DNS code.

**Tracked in:** [#564](https://github.com/a-h-i/autark8s/issues/564).

**Guided by:** [the project model](../../the-project-model.md): a cluster's names and its DNS provider are stated; the zones, records and credentials follow; `cluster sync` acts.

**State:** the interface and its contract are decided; the stated facts' names and the spikes below are open.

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

| Operation                                       | Required | Does                                                                                                       |
| ----------------------------------------------- | -------- | ---------------------------------------------------------------------------------------------------------- |
| `version`                                       | yes      | The protocol versions the driver speaks                                                                    |
| `capabilities`                                  | yes      | The optional operations it supports. Takes the provider's settings: a setting can add a capability         |
| `records-list <zone>`                           | yes      | A zone's records                                                                                           |
| `records-apply <zone>`                          | yes      | A batch of creates, updates and deletes in one zone                                                        |
| `zone-get`, `zone-ensure`, `zone-delete`        | no       | A zone by name; `zone-ensure` returns its name servers                                                     |
| `writer-list`, `writer-ensure`, `writer-delete` | no       | A credential that can write the named zones. `writer-ensure` returns the credential only when it makes one |
| `atomic-batch`                                  | no       | Not an operation: says a batch applies all or nothing                                                      |

A delegation is not an operation: it is NS records in the parent zone, written with `records-apply` through the parent's driver.

### Optional capabilities

As in CSI, where a driver without snapshots or volume expansion still serves volumes:

- **The CLI reads `capabilities` first** and never calls an operation the driver did not declare.
- **The platform runs on the required core alone:** records in a zone that already exists.
- **No zone capability:** the cluster gets no zone of its own. Its records go into the nearest parent zone that exists, with no delegation. The dry run says so, and that a writer then covers the whole parent zone.
- **No writer capability:** the operator states a credential in the cluster's secrets. Without one, external-dns and cert-manager's DNS-01 are not set up, and the cluster runs without them.
- **Refused early:** `check` and the `sync` dry run refuse a topology that needs a capability the chosen driver lacks and that has no fallback, before anything is applied.

### Shipped in tree

- The ADI spec, and a conformance test any driver can run against itself.
- Drivers for RFC 2136, Azure DNS, Route 53 and Google Cloud DNS. The cloud drivers are Go on each cloud's own SDK; RFC 2136 uses a Go DNS library. RFC 2136 can't create zones over the protocol, so that driver declares no zone capability unless its settings give it another way.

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

## Stated facts

Proposed, not decided: the names below are placeholders.

```yaml
# autark8s.yaml
dns:
  infra:
    zone: infra.example.com
    provider: main
  providers:
    main:
      driver: azure
      settings: { resource_group: infra-dns }
      credentials: dns/main.sops.yaml
    aws:
      driver: route53
      credentials: dns/aws.sops.yaml
```

```yaml
# topology/clusters/<cluster>.yaml
dns:
  app_zones:
    - zone: dev.example.com
      provider: main
      parent: { zone: example.com } # same provider unless named
    - zone: wiki.example.org
      provider: aws
```

- **Providers are named once,** in `autark8s.yaml`, each with its driver, its settings (passed to the driver as they are) and its credentials file.
- **The infra domain and its provider are stated once** for the project. Each cluster's infra zone follows from its name.
- **App zones are stated per cluster,** each with its provider and, when it is delegated, its parent. A parent may name another provider.
- **No infra provider:** `sync` prints the cluster's infra records for the operator to create.

## Spikes

1. **The writer credential's path:** a driver makes it, the CLI encrypts it into the cluster's secrets, and external-dns and cert-manager use it, without anyone handling it.
2. **Ordering:** the delegation and the API record must resolve before `cluster bootstrap` reaches the API by name.
3. **Taking over existing DNS:** an adopter's zones, records and credentials made by OpenTofu move to driver ownership without recreating a zone. Markers are added; nothing is deleted.
4. **The RFC 2136 driver on the dev platform:** records and delegations against its DNS server, end to end.

## Open questions

- The stated facts' names (above).
- An app zone's lifetime when its cluster is deleted.
- Whether a cluster's root becomes the platform's entirely once DNS leaves it.
- How the conformance test runs against a cloud driver: a real account, or a provider's emulator.
