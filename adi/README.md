# ADI, the Autark8s DNS Interface

The interface between autark8s and a DNS provider. A driver is an executable, `autark8s-dns-<driver>`, that implements it for one kind of provider.

- **The schema,** [proto/autark8s/adi/v1/adi.proto](proto/autark8s/adi/v1/adi.proto), is the reference: the operations, the form of records, the errors, the time limits and both transports.
- **The SDK,** `sdk/`, carries a driver written in Go over both transports.
- **The drivers,** `drivers/<driver>/`, are a Go module each, so a driver outside this repo takes the SDK without any cloud's SDK.
- **The bridge,** `bridge/`, runs the drivers in a cluster, for external-dns and cert-manager.

## How it is shaped

- **A driver is a thin layer over a provider's API.** The CLI decides what is autark8s's.
- **A small core is required:** `version`, `describe`, `capabilities`, `records-list` and `records-apply`. A delegation needs nothing more: it is NS records in the parent zone, written through the parent's driver.
- **A driver names its own keys.** `describe` lists the settings and the types of credential it takes, so a caller has no table of them. It is new in ADI 1.2: a caller reads `version` first, and an older driver goes on working for the rest.
- **The rest is optional capabilities,** as CSI has for snapshots and volume expansion. The CLI reads `capabilities` first and never calls an operation the driver did not declare.
- **One schema, two transports:**
  - **Exec** is how the CLI runs a driver. It is required of every driver, so any language can write one. Its JSON is the schema's proto3 mapping.
  - **gRPC on a Unix socket** is what a driver in a cluster also serves. The bridge reaches it no other way.
- **Each driver is released on its own tag,** as an image for the cluster and as an archive for each platform.

## Call a driver

```sh
cd adi/drivers/azure
go build -o /tmp/autark8s-dns-azure ./cmd/autark8s-dns-azure
/tmp/autark8s-dns-azure version </dev/null
/tmp/autark8s-dns-azure describe </dev/null
echo '{"provider": {"settings": {}}}' | /tmp/autark8s-dns-azure capabilities
/tmp/autark8s-dns-azure serve --socket /tmp/azure.sock
```

With no argument it lists the operations. Credentials go in the request, on stdin, never in an argument.

## Write a driver in Go

A driver outside this repository takes the schema, the SDK and the conformance test as one Go module, and its `go.mod` pins the version:

```sh
go get github.com/a-h-i/autark8s/adi@latest
```

- **The module is at `v0.x`:** a new minor version can change the SDK in a way a driver must follow, and a patch version never does.
- **Its version is not the protocol's.** A driver says with `version` which versions of ADI it speaks, and the schema only adds to ADI 1.
- **To run your driver,** see [a driver of your own](../docs/project/dns.md#the-drivers-and-their-credentials).

1. Describe it as an `sdk.Driver`: its name, its capabilities for given settings, and `Open`, which makes an `sdk.Provider` from settings and credentials.
   - **`Description`** is what `describe` answers. `sdk.Describe` makes it from the two structs that `Open` decodes into, so each key has one home:

     ```go
     type settings struct {
         Server string `json:"server" help:"Host name or address of the server"`
         Port   uint16 `json:"port" adi:"optional" help:"Port of the server; 53 when absent"`
     }

     type credentials struct {
         User string `json:"user" help:"Name of the account"`
         password `type:"password"` // a credential type, the first one offered
         keyFile  `type:"key file"` // another
     }

     sdk.Describe(settings{}, credentials{})
     ```

   - **A key is required** unless its tag `adi` says `optional`.
   - **A setting has one of three data types,** `dataType` in the JSON and `data_type` in the schema: `string`, `number` or `multiline-text`. `sdk.Describe` takes it from the Go field: a number is `number`, and a string is `string`, or `multiline-text` when its tag `adi` says `multiline`. The conformance test refuses any other value.
   - **A credential's field is always a string,** so it has no data type. It is `multiline` when its value can have several lines, which the same word in the tag `adi` says.
   - **An embedded struct is a credential type,** in the order to offer them. The fields outside the embedded structs are in every type: `user` above is in both. With no embedded struct, the credentials are one type.
   - **Each type has a name,** a few words for a person to choose by. An embedded struct has it in its tag `type`. Credentials with no embedded struct have it as the last argument: `sdk.Describe(settings{}, credentials{}, "TSIG key")`. The driver panics when it starts if a name is missing.
   - **A credential is of the type whose required fields are all there.** So each type needs a required field, and no type's fields, required or optional, may contain all the required fields of another: a credential of the one would also fit the other. The conformance test checks both.
   - **In the JSON the types are `credentialTypes`,** each with its `name` and `fields`. The schema calls them `credential_types`.
   - **`sdk.Describe` takes flat structs only:** exported fields, each with its key alone in the tag `json` and a non-empty tag `help`. A setting is a string or a number. A credential is a string, and the credentials may embed structs of strings, each with the tag `type` alone. The driver panics when it starts on a field of another type, on a missing `json`, `help` or `type` tag, and on a tag with which `Decode` refuses the key as described, such as `json:"port,string"`.
   - **A driver whose structs don't fit** writes its `Description` out, with the same three data types for its settings.
   - **Without a `Description`** the driver speaks ADI 1.0 and 1.1 only, and does not pass the conformance test.
2. Implement `sdk.Provider`. Embed `sdk.Unimplemented` for the capabilities it lacks.
   - **`Apply`** gets each change checked and in the schema's form, deletes first. Read the set that exists and let `sdk.Decide` say what to write, on the condition that the set is still as it was read.
   - **`Grants`** lists each principal once, if it holds a zone grant at least equal to the one `Grant` makes, so `Grant` would succeed without making another. Set `Foreign` only if the driver made none of that principal's grants.
   - **`Revoke`** takes back only grants the driver made.
   - **An error** is an `*sdk.Error` with the code that fits.
3. Call `sdk.Main` from `main`.
4. Run the [conformance test](#conformance) on it.

The SDK answers the `writers` operations with `unsupported`: no driver can implement them through it.

## Conformance

`sdk/conformance` tests any driver, in any language, through one connection:

- `client.Exec(path)` runs its executable;
- `client.Dial(socket)` reaches its `serve`;
- `client.InProcess(driver)` calls a Go driver in the test itself, where its provider is a fake.

It also holds what `describe` says against the account it is given: each key the account has is described, none that is required is missing, and its credential is of one type. It sees one account, so a driver with several credential types calls `conformance.Describe` with an account for each of the others.

**`conformance.Omissions` is a test of its own,** which `Run` never calls. It leaves out each key in turn, and the driver must refuse the account exactly when the key is required. Without an optional key the driver sends its login wherever its default points, such as another port or host. So run it on a fake, or on an account whose credentials may go there. The built-in drivers run it on their fakes only.

It writes and deletes records in the zone it is given: use a zone nothing else depends on. A call that fails with a retryable unavailable is sent again, for up to 3 minutes; `Omissions` sends each of its `records-list` calls once.

## The built-in drivers

[The driver reference](../docs/project/dns.md#built-in-driver-reference) has each driver's settings, credentials, capabilities and the rights its account needs. The sections below are how each one behaves.

### Azure DNS

- **The file of `federated_token_file`** is read on each login.
- **A writer grant** is a DNS Zone Contributor role assignment on the zone, for a service principal's object id.
- **The driver revokes only its own grants.** It knows them by a name it derives from the zone and the principal, and by the description `autark8s-dns-azure: writer grant`. Where someone else made the same assignment, the driver lists it and leaves it alone.
- **A writer can delete its zone,** by choice: DNS Zone Contributor allows it, and a built-in role needs no custom role definition in the subscription.
- **A batch is not atomic.** A conflict the driver can see beforehand changes nothing. A failure during the writes leaves the earlier ones in place.
- **Azure's limits are per zone:** [60 lists, 200 creates, 200 updates and 200 deletes a minute](https://learn.microsoft.com/en-us/azure/azure-resource-manager/management/azure-subscription-service-limits#azure-dns-limits). Over one, the driver waits as long as Azure asks when the operation's time limit allows it, and fails with unavailable otherwise.

### Cloudflare

- **It finds a zone by its name,** which takes `Zone Read`, and refuses two with the same one, in two accounts.
- **Each operation finds the zone and reads the whole of it.** It fails when a page has fewer records than Cloudflare says.
- **A batch is one call,** made as a whole or not at all. Cloudflare's name servers get its records one by one.
- **Cloudflare has no conditional write.** The driver reads the zone and then writes, so a change by someone else between the two can be overwritten. When Cloudflare refuses the batch because of it, the driver fails with a conflict that may be tried again.
- **It changes a record rather than replacing it,** so the record keeps its proxy status, comment, tags and settings. Cloudflare treats the A and AAAA records of a name as proxied when one of them is, so a record that joins them is proxied too. Any other new record is not.
- **A change that takes the last proxied record of a name** and leaves DNS-only ones is refused with a conflict: they would become public. Proxy or delete those at Cloudflare first.
- **A proxied record is listed with its own values,** not Cloudflare's addresses, and a flattened CNAME as the CNAME it is.
- **The TTL Auto is listed as 300,** which is what it means. A proxied set takes no other.
- **A record that Cloudflare marks as locked,** such as Email Routing's, is listed with no values, and no change touches it. So is a TXT record whose content is not whole quoted strings. Without the mark, Cloudflare itself refuses the change.
- **It writes the types the schema names,** and lists the others.
- **A full zone fails with internal,** and the message gives the cause. Cloudflare's rate limit blocks a user for 5 minutes, so the driver doesn't wait: it fails with unavailable, and says when to try again if Cloudflare does.

### Hetzner

- The [Cloud API](https://docs.hetzner.cloud/reference/cloud#tag/zones) takes existing primary zones. It cannot host a subdomain as a zone. The driver declares no optional capabilities.
- The driver writes A, AAAA, CAA, CNAME, MX, NS, PTR, SRV and TXT. It lists other types too. Relative targets are listed as full names. Surviving records keep their spelling and comments.
- Each operation reads the zone and all its record sets, 50 to a page. The driver follows `next_page`, checks page sizes and the apex sets, and ignores the reported total. A set without a TTL inherits the zone's.
- The driver checks the whole batch against that read before sending changes. Hetzner has no conditional write. Another writer can change the same set between the read and the write.
- The driver submits up to 25 independent changes before polling their action IDs together. It waits for deletes before creates and for a TTL change before replacing values. **TTL comes first.** If the second action fails, the old values still match the request, so a replay can finish the update. A replay skips completed changes. If any change already matches while the zone is being published, the driver returns `unavailable`. A batch of entirely new changes can proceed during publication. A large batch can take several attempts within ADI's time limits.
- `set_records` carries over comments on surviving values and leaves set labels alone. Change protection blocks a write. Zone deletion protection only applies to deleting the zone.
- A rate limit returns `unavailable` immediately with the provider's retry delay or reset timestamp. Publication to authoritative servers can lag a successful action.

### Google Cloud DNS

- **`credentials_json` has the `type`** `service_account` or `external_account` (workload identity federation). An external account's configuration names the file of its own token: the driver takes no other `credential_source`.
- **A batch is one change of Cloud DNS,** made as a whole or not at all.
- **It finds a zone by its DNS name** among the project's public zones, and refuses two with the same one.
- **The zone it makes for a name always has the same resource name,** such as `autark8s-ci-infra-example-com-1a2b3c4d`, so two calls at once can't make two. When Google's answer to the making of a zone is lost, the driver finds the zone on its next try and says it did not make it.
- **A writer grant** is for a service account's email, and is two bindings in the zone's own IAM policy: `roles/dns.admin`, with a condition that leaves it only the records, and `roles/dns.reader`. The writer can neither delete the zone nor change its policy.
- **The driver revokes only its own bindings.** It knows them by their role, their condition and its title, `autark8s-dns-google: writer grant`. Where the account already holds `roles/dns.admin` on the zone with no condition, the driver lists the account and leaves that binding alone.
- **A writer finds only the zones the driver made,** by their resource name: the right to list zones exists only on the project. For another zone, give it `roles/dns.reader` on the project too, with which it reads every zone there.
- **It writes every record type of Cloud DNS** but DNSKEY, which is only for a zone that moves between providers, and SPF, which TXT replaces.
- **It lists a value in one spelling,** whichever one Cloud DNS holds: host names and digests in lower case, and a service's parameters in the order of their keys.
- **A set with a routing policy** is listed with no values, and no change touches it.
- **Cloud DNS takes [1,200 requests a minute](https://cloud.google.com/dns/docs/error-messages) from one account in a project,** and refuses bursts. The driver tries again, with growing waits, when the operation's time limit allows it, and fails with unavailable otherwise.
- **A batch takes a request for each of its sets** and two more.

### RFC 2136

It writes to any DNS server that takes dynamic updates signed with a TSIG key, such as BIND, Knot, PowerDNS or Technitium.

- **It declares no capability.** A server makes zones and keys in its own configuration, not over DNS, so the zones must exist.
- **The server must let the key transfer and update the zone,** both over TCP. On BIND:

  ```text
  key "autark8s" { algorithm hmac-sha512; secret "…"; };
  zone "example.com" {
    type primary;
    file "example.com.db";
    allow-transfer { key "autark8s"; };
    update-policy { grant autark8s zonesub ANY; };
  };
  ```

- **`server` is the primary itself,** not a secondary that forwards updates: the driver reads the zone there again right after it writes.
- **The two clocks** may be 5 minutes apart at most.
- **A writer** is a second key that the operator makes on the server, with the same two rights on the cluster's zone or on less of it. A key that may not transfer the zone can't write it through the driver.
- **Each batch reads the whole zone twice:** to check what the changes expect, and to see that the server holds what was written.
- **A server answers success for a record it ignores,** such as a CNAME beside another set. The driver fails with conflict then, and the rest of the batch stays written.
- **A batch that fits in one DNS message of 64 KB is one update,** on the condition that every set is still as it was read: a conflict changes nothing.
- **A longer batch takes several updates,** and an error then says how many the server had made.
- **An answer must be signed with the key,** each message of a transfer included.
- **A NOTAUTH with no signature is settled by one more query.** Knot and PowerDNS give it for a zone they don't serve and for a key they don't take, so the driver asks for the zone's SOA record with no key:
  - **not-found** only when the server answers, for a zone above, that the name has none;
  - **unauthenticated** otherwise. For a zone with no parent on that server, the message names both causes.
- **It neither lists nor writes the records a server makes itself** when it signs a zone, such as RRSIG and DNSKEY, or ZONEMD, its digest of the zone.

### Route 53

- **Route 53 is global:** `region` picks the AWS partition, such as China's, and where a role is taken.
- **The file of `web_identity_token_file`** is read on each login.
- **A zone is the public hosted zone of its name.** Route 53 lets an account have several: every operation on such a name fails with a conflict that names their ids. Private hosted zones are not seen.
- **Two calls that make one zone at once** leave one: each looks again after it has made its zone, and deletes its own when the other's is to stay. That check can take 5 seconds.
- **A batch is one Route 53 request,** made as a whole or not at all.
- **A request holds 1,000 records and 32,000 characters of values,** with the sets a batch replaces counted too. A larger batch fails with invalid-argument, and the caller sends fewer changes at a time.
- **A change is done when Route 53 has accepted it.** Its name servers have it within about a minute; the driver does not wait for that.
- **A writer is an IAM user,** and its principal the user's whole ARN. A role's is refused.
- **A writer grant** is an inline policy on the user, `autark8s-dns-route53-<zone id>`, which lets it list and change the records of that zone.
- **The driver revokes no other policy.** Where the user has the very same policy under another name, the driver lists the user and leaves that policy alone.
- **Listing grants** uses `iam:GetAccountAuthorizationDetails` filtered to users when allowed. If IAM denies it, the driver lists each user's inline policies separately and reads their documents.
- **A writer sees the names of every zone in the account:** AWS can't limit `ListHostedZonesByName`.
- **A writer has room for 7 zones,** less what its other inline policies take: IAM allows a user 2,048 characters of them.
- **Revoke a zone's grants before you delete the zone.** Without the zone the driver can't name its policies, and they go on taking room.
- **Route 53's limits are per account:** [10 requests and 100 changed records a second](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/throttling-api-requests.html), with room for bursts. Over one, the driver tries again while the operation's time limit allows it, and fails with unavailable otherwise.

## The bridge

`adi-bridge` lets external-dns and cert-manager write DNS through any ADI driver. Its image, `ghcr.io/a-h-i/autark8s/adi-bridge`, holds the bridge alone; each driver has its own, `ghcr.io/a-h-i/autark8s/adi-driver-<driver>`.

| Command                             | Serves                                                                                                   | Runs                                                                             |
| ----------------------------------- | -------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `adi-bridge webhook --provider <p>` | external-dns's webhook provider, for one provider, on `127.0.0.1:8888`: the protocol has no login        | as a sidecar of external-dns, `kubernetes/controllers/external-dns/provider/adi` |
| `adi-bridge rfc2136`                | RFC 2136 updates from cert-manager's own `rfc2136` solver, for every provider, on port 5353, UDP and TCP | as one Deployment, `kubernetes/controllers/adi-bridge`                           |

- **Choice: not an operator.** It has no custom resources and no control loop: external-dns and cert-manager stay the controllers, and each call to the bridge becomes one or two driver runs.
- **Choice: cert-manager reaches it through its own `rfc2136` solver, not a webhook solver.** A webhook solver needs an aggregated API, and while one is down every client that lists the API groups is affected: namespace deletion waits, and possibly Helm.
- **Choice: a sidecar for each provider, not each driver,** so two accounts at one cloud never share a process.

### Its drivers

Each provider's driver runs beside the bridge, in both of its pods, as a native sidecar: an init container with `restartPolicy: Always`, which the cluster adds for each provider.

```yaml
initContainers:
  - name: driver-main
    image: ghcr.io/a-h-i/autark8s/adi-driver-azure:0.2.0
    restartPolicy: Always
    command: [/usr/local/bin/autark8s-dns-azure] # a driver's image holds it there
    args: [serve, --socket, /run/adi/main/adi.sock]
    livenessProbe: # the image has no shell
      exec:
        command: [/usr/local/bin/autark8s-dns-azure, probe, --socket, /run/adi/main/adi.sock]
      timeoutSeconds: 5
    securityContext:
      allowPrivilegeEscalation: false
      readOnlyRootFilesystem: true
      capabilities: { drop: [ALL] }
    resources:
      requests: { cpu: 5m, memory: 64Mi }
    volumeMounts:
      - { name: adi-socket-main, mountPath: /run/adi/main } # a volume of its own: no other driver mounts it
      # beside external-dns only: an emptyDir of the pod, in place of its token
      - { name: adi-no-token, mountPath: /var/run/secrets/kubernetes.io/serviceaccount, readOnly: true }
```

**Credentials:**

- **They stay with the bridge,** which sends them with each call.
- **A credential that names a file,** such as `federated_token_file`, is read by the driver, so mount that file in the driver's container.
- **Never keep that file under `/var/run/secrets/kubernetes.io/serviceaccount`.** Beside external-dns the driver mounts an empty, read-only folder there, so the file is not found. Mount it at another path.
- **The empty folder keeps external-dns's ServiceAccount token from the driver,** which needs none: Kubernetes mounts the token in every container that mounts nothing there. The bridge's own Deployment has no token.

**Sockets:**

- **The bridge dials `<provider>/adi.sock`** in `/run/adi`, or the folder `--sockets` names.
- **Never mount one socket folder in two drivers.** Drivers share the pod's user, so one could stand in for the other and receive its credentials. Each provider has an `emptyDir` that only its driver's container and the bridge's mount.
- **Every container runs as user 65532,** which the driver's socket (mode 0600) and the bridge share.
- **The driver that answers is checked against `bridge.yaml`,** but a driver names itself: the separate folders, not that check, keep one driver from standing in for another.

**Start and restart:**

- **The bridge waits up to 20 seconds** for its drivers to answer, all at once.
- **It doesn't start with a wrong driver:** another one than `bridge.yaml` names, or one that speaks another protocol. A provider's first call makes the same check, so a wrong driver that comes up later is refused too.
- **A driver that doesn't answer is logged,** and only its provider's calls fail until it does.
- **When a driver restarts,** a call started after the bridge has seen it go waits for it, within the call's time limit. A call already sent fails with unavailable, and external-dns and cert-manager try it again as they do any failure.

**Probe:** `autark8s-dns-<driver> probe --socket <path>` exits 0 when the driver serving the socket answers, and 1 otherwise, within 3 seconds.

### Its files

They are in `/etc/adi-bridge`, or the folder `--config` names:

```yaml
# bridge.yaml
providers:
  main: # the provider's name, and its TSIG key's
    driver: azure # served by autark8s-dns-azure on /run/adi/main/adi.sock
    settings: # passed to the driver as they are
      subscription_id: 00000000-0000-0000-0000-000000000000
      resource_group: infra-dns
    zones: [ci.infra.example.com, dev.example.com] # it writes in no other
```

- `writers/<provider>/<key>`: a file for each credential of the driver, so a mounted Secret whose keys are the driver's. Read on each call.
- `tsig/<provider>`: the TSIG secret, in base64, that cert-manager signs that provider's updates with. Read on each update.

A change of them takes effect with no restart by hand:

- **`bridge.yaml` is read when the bridge starts,** so a change has to roll the pods.
- **The hash in the ConfigMap's name rolls them:** the cluster makes `adi-bridge` with a `configMapGenerator`, so a change rolls the RFC 2136 server's Deployment and upgrades external-dns's release. Kustomize writes the new name into the release through `kustomizeconfig.yaml` in `provider/adi`.
- **`bridge.yaml` holds no `${…}`.** Kustomize takes the hash before Flux substitutes, so a changed cluster setting would not roll the pods.
- **The bridge doesn't start with a `bridge.yaml` it refuses,** and the old pods are gone by then. No record is written until it is right; those that exist stay.
- **The writer Secrets and the TSIG Secret are mounted as folders,** so a new value needs no restart. Kubernetes takes a minute or two to bring it to the pods.
- **A new zone** also goes in external-dns's `domainFilters` and in the solver's `dnsZones`. When one provider holds a zone below a name another provider writes under, the upper provider's external-dns also lists the lower zone in `excludeDomains`.

### Its health and logs

Both commands answer on port 8080:

- `/healthz` succeeds from the bridge's start, while it waits for its drivers too: its liveness and readiness probes.
- `/drivers` has a line per provider: `ok`, or why its driver doesn't answer.
- `/drivers/<provider>` fails with 503 while that provider's driver doesn't answer.

- **The bridge logs every record it writes and every failure with its reason.** Neither external-dns nor cert-manager shows the reason. With `--debug` it also logs what each driver call took.
- **The bridge's Service publishes not-ready addresses,** because a driver sidecar that restarts makes the pod not ready, and cert-manager must still reach the other providers. So a new pod's address is published before the bridge listens, and cert-manager retries until it does.

### With external-dns

- **A record and its ownership record go together.**
- **A record the provider refuses stops no other:** a batch that fails for what may be one record's fault is sent again in halves.
- **The rest of a zone's changes wait for the next sync** when the provider can't be reached, refuses the login or lacks the zone.
- **Every failure is a 500,** which external-dns tries again at its next sync. It exits on any other failure.
- **A late answer makes external-dns exit too:** its webhook timeout is 90 seconds, and the bridge answers within 75.
- **A record with a set identifier is left out,** since ADI has no routing policies, with one error in the log for as long as it stays.
- **Provider-specific properties are ignored.**

### With cert-manager

- **It takes only single TXT records at an `_acme-challenge` name,** added or removed. In the provider's zones any other name gets REFUSED, a removal included, such as an SPF record's or one of `cluster sync`'s ownership markers.
- **An update is signed** with HMAC-SHA-256, 384 or 512, by the key named after the provider.
- **An addition in a zone that isn't that provider's gets REFUSED.** A removal there succeeds and does nothing, with a warning in the log, since a refusal would keep the challenge, and its namespace, from being deleted.
- **It answers within 1.5 seconds,** as cert-manager waits 2. A driver that takes longer goes on, the answer is SERVFAIL, and cert-manager's next try gets the result.
- **Updates that come during a run go together in the next one,** so a slow driver gets no queue.
- **It runs as one replica:** another would not know of the first one's runs.

## Change it

- **After a change to the schema,** run `mise run adi-proto` and commit what it generates. The `adi-proto` check fails on generated code that is out of date.
- **Tests:** the `unit:adi`, `unit:adi-bridge` and `unit:dns-<driver>` tasks and `mise run lint:go` cover every module. They run on fakes: Azure's on the Azure SDK's fake servers, Cloudflare's, Google's, Hetzner's and Route 53's on a fake of the provider's API, and RFC 2136's on a fake server in the test's own process.

**A new driver** is a folder in `drivers/` with its own `go.mod`, which takes the SDK by a `replace` line. It also needs:

- a line in [mise-tasks/lint/go](../mise-tasks/lint/go);
- a `unit:dns-<driver>` task in [mise-tasks/unit](../mise-tasks/unit/), with a line in [scripts/coverage-minimums](../scripts/coverage-minimums);
- an image, `images/adi-driver-<driver>`, like the others;
- a live test whose workflow is `adi-live-<driver>`: its release's gate.

### Live tests

Only the live tests reach a provider, or BIND. Each runs in a workflow when the schema, the SDK or its driver changes. The bridge's also runs when a manifest it uses changes, and Route 53's when the CLI's DNS code does, since it runs the CLI's live test too. The workflow's `paths` has the full list.

| Test       | Workflow                                                             | On                                                           |
| ---------- | -------------------------------------------------------------------- | ------------------------------------------------------------ |
| Azure      | [adi-live-azure](../.github/workflows/adi-live-azure.yaml)           | A zone at Azure                                              |
| Cloudflare | [adi-live-cloudflare](../.github/workflows/adi-live-cloudflare.yaml) | One test zone, which every run shares                        |
| Google     | [adi-live-google](../.github/workflows/adi-live-google.yaml)         | A zone at Cloud DNS                                          |
| Hetzner    | [adi-live-hetzner](../.github/workflows/adi-live-hetzner.yaml)       | A temporary primary zone at Hetzner                          |
| Route 53   | [adi-live-route53](../.github/workflows/adi-live-route53.yaml)       | Zones and IAM users, the users under the path `/adi-live/`   |
| RFC 2136   | [adi-live-rfc2136](../.github/workflows/adi-live-rfc2136.yaml)       | BIND in a container, with a plain zone and a signed one      |
| Bridge     | [adi-live-bridge](../.github/workflows/adi-live-bridge.yaml)         | A kind cluster, a BIND server and Pebble, a test ACME server |

**At a cloud,** the test runs only with its variable set to 1, `ADI_AZURE_LIVE`, `ADI_CLOUDFLARE_LIVE`, `ADI_GOOGLE_LIVE`, `ADI_HETZNER_LIVE` or `ADI_ROUTE53_LIVE`:

```sh
cd adi/drivers/azure
ADI_AZURE_LIVE=1 go test -count=1 -timeout 40m -run '^TestLive$' -v .
```

For the others, run the same command in `adi/drivers/cloudflare` with `ADI_CLOUDFLARE_LIVE=1`, in `adi/drivers/google` with `ADI_GOOGLE_LIVE=1`, in `adi/drivers/hetzner` with `ADI_HETZNER_LIVE=1`, or in `adi/drivers/route53` with `ADI_ROUTE53_LIVE=1`.

- **What it makes,** except at Cloudflare and Hetzner, is named `adi-live-<time>-<random>` (a zone ends in `.invalid`), and it deletes it. It first deletes any older than an hour that a killed run left.
- **It runs the conformance test,** logs what each operation takes, and fails where the provider answers an error other than its fake does.
- **In the workflow it logs in with GitHub's OIDC token,** except at Cloudflare and Hetzner. The token's subject has the owner and the repository with their ids, such as `repo:a-h-i@26918344/autark8s@1476631536:environment:adi-live`. `gh api repos/a-h-i/autark8s/actions/oidc/customization/sub` prints them.

**Azure:**

- Set `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_SUBSCRIPTION_ID`, `ADI_AZURE_RESOURCE_GROUP`, and either `AZURE_FEDERATED_TOKEN_FILE` or `AZURE_CLIENT_SECRET`.
- The subject's environment is `adi-live`.
- It can't show how long a new role assignment takes to work, only how long until Azure lists it.

**Hetzner:**

- In the environment `adi-live-hetzner`, set the secret `HCLOUD_TOKEN` to a Read & Write token for an empty project and the variable `ADI_HETZNER_ZONE` to a registered domain you own. The token can create billable resources. The test only makes a zone and records.
- Leave the domain delegated elsewhere. The test uses only the API. It creates a primary zone with the label `autark8s.org/adi-live=hetzner` and deletes it afterwards. It first removes a zone of that name with the same label left by an interrupted run. Run only one at a time.
- It compares refusals and metadata with the fake, checks relative targets and TXT encoding, and exercises ownership names and ADI conformance.

**Cloudflare:**

- Set `ADI_CLOUDFLARE_ZONE`, a Free zone that nothing else uses, and `CLOUDFLARE_API_TOKEN`, an API token with `Zone Read` and `DNS Edit` on that zone alone.
- The workflow takes both from the environment `adi-live-cloudflare`: the zone as a variable, the token as a secret. Cloudflare has no login with an OIDC token.
- The zone may have no TXT record at its apex. The test fills the zone past Cloudflare's limit of 200 records, and deletes the records it makes, which have a label that starts with `adi-` or an ownership record's name at the apex. It first deletes those of an earlier run, so run one at a time.
- It can't show what Cloudflare answers for a record it locks.

**Google:**

- Set `GCP_PROJECT_ID`, `GCP_WORKLOAD_IDENTITY_PROVIDER` (`projects/<number>/locations/global/workloadIdentityPools/<pool>/providers/<provider>`), `ADI_GOOGLE_TOKEN_FILE` (an OIDC token that provider trusts) and `ADI_GOOGLE_WRITER` (a service account's email).
- The subject's environment is `adi-live-gcp`. The sandbox's provider takes only tokens of this repository.
- It also acts as a service account that has only a writer grant, where the account may create its tokens, and otherwise skips that part with a warning on the workflow's run.

**Route 53:**

- Set `AWS_REGION`, and either `AWS_ROLE_ARN` and `AWS_WEB_IDENTITY_TOKEN_FILE` or `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`.
- The subject's environment is `adi-live-aws`, which the role trusts, and the token's audience is `sts.amazonaws.com`.
- Besides the driver's rights it needs, on `user/adi-live/*`, `iam:CreateUser`, `iam:DeleteUser`, `iam:CreateAccessKey`, `iam:ListAccessKeys` and `iam:DeleteAccessKey`.
- It also writes records with a writer's own access key, whose only right is the grant, and makes and deletes a set of each type the conformance test leaves out, sending each batch twice.

**RFC 2136:** `adi/drivers/rfc2136/live-bind` starts BIND, makes the zones and the keys for the run, and removes all of it. The test runs the conformance test, and fails where BIND refuses a request in another way than the fake does.

**The bridge:** `adi/bridge/live/run` makes the cluster from the platform's manifests, with Cilium in default deny, and has external-dns and cert-manager write two zones through the bridge and the RFC 2136 driver.

- It covers a refused record, a refused zone, a DNS server that stops answering, a driver that can't reach it and a zone added to `bridge.yaml`.
- It prints what the driver's calls took.
- `--keep` leaves the cluster.

## Release it

Each driver and the bridge has its own versions, apart from autark8s's: a signed tag `adi/drivers/<driver>/vX.Y.Z` or `adi/bridge/vX.Y.Z` on main publishes it. [The release flow](../docs/contributing/release-flow.md#9-adis-releases) says how. A signed tag `adi/vX.Y.Z` is a version of the Go module with the schema and the SDK, and publishes nothing else.

A project installs a driver for the CLI through mise, from its release's archives, on a minor line whose newest patch it takes: [the drivers and their credentials](../docs/project/dns.md#the-drivers-and-their-credentials).
