# ADI, the Autark8s DNS Interface

The interface between autark8s and a DNS provider. A driver is an executable, `autark8s-dns-<driver>`, that implements it for one kind of provider.

- **The schema,** [proto/autark8s/adi/v1/adi.proto](proto/autark8s/adi/v1/adi.proto), is the reference: the operations, the form of records, the errors, the time limits and both transports.
- **The SDK,** `sdk/`, carries a driver written in Go over both transports.
- **The drivers,** `drivers/<driver>/`, are a Go module each, so a driver outside this repo takes the SDK without any cloud's SDK.
- **The bridge,** `bridge/`, runs the drivers in a cluster, for external-dns and cert-manager.

## How it is shaped

- **A driver is a thin layer over a provider's API.** The CLI decides what is autark8s's, and sends credentials on stdin.
- **A required core, and optional capabilities,** as CSI has for snapshots and volume expansion. A driver needs only `version`, `capabilities`, `records-list` and `records-apply`; the CLI reads `capabilities` first and never calls an operation the driver did not declare. A delegation is NS records in the parent zone, written with `records-apply` through the parent's driver.
- **One schema, two transports.** The exec form, whose JSON is the schema's proto3 mapping, is required of every driver, so any language can write one. A driver in a cluster also serves gRPC on a Unix socket, which is the only way the bridge reaches it.
- **Each driver is released on its own tag,** as an image for the cluster and as an archive for each platform.

## Call a driver

```sh
cd adi/drivers/azure
go build -o /tmp/autark8s-dns-azure ./cmd/autark8s-dns-azure
/tmp/autark8s-dns-azure version </dev/null
echo '{"provider": {"settings": {}}}' | /tmp/autark8s-dns-azure capabilities
/tmp/autark8s-dns-azure serve --socket /tmp/azure.sock
```

With no argument it lists the operations. Credentials go in the request, on stdin, never in an argument.

## Write a driver in Go

1. Describe it as an `sdk.Driver`: its name, its capabilities for given settings, and `Open`, which makes an `sdk.Provider` from settings and credentials.
2. Implement `sdk.Provider`. Embed `sdk.Unimplemented` for the capabilities it lacks.
   - `Apply` gets each change checked and in the schema's form, deletes first. Read the set that exists and let `sdk.Decide` say what to write, on the condition that the set is still as it was read.
   - List each principal once if it holds a zone grant at least equal to the one `WriterGrant` makes, so `WriterGrant` would succeed without making another. Set `foreign` only if the driver made none of that principal’s grants. Revoke only grants the driver made.
   - Return an `*sdk.Error` with the code that fits.
3. Call `sdk.Main` from `main`.
4. Run the conformance test on it.

The SDK answers the `writers` operations with `unsupported`: no driver can implement them through it.

## Conformance

`sdk/conformance` tests any driver, in any language, through one connection:

- `client.Exec(path)` runs its executable;
- `client.Dial(socket)` reaches its `serve`;
- `client.InProcess(driver)` calls a Go driver in the test itself, where its provider is a fake.

It writes and deletes records in the zone it is given. Use a zone nothing else depends on. It sends a call that fails with a retryable unavailable again, for up to 3 minutes.

## The Azure DNS driver

| Key                    | In          | What                                                                                                    |
| ---------------------- | ----------- | ------------------------------------------------------------------------------------------------------- |
| `subscription_id`      | settings    | The subscription that holds the zones                                                                   |
| `resource_group`       | settings    | The resource group that holds the zones                                                                 |
| `tenant_id`            | credentials | The service principal's tenant                                                                          |
| `client_id`            | credentials | The service principal's application id                                                                  |
| `client_secret`        | credentials | A secret of the service principal                                                                       |
| `federated_token_file` | credentials | In place of `client_secret`: the path of an OIDC token the service principal trusts, read on each login |

- **It declares** `zones` and `writer-grants`.
- **Its service principal needs** the role DNS Zone Contributor on the resource group. For writer grants it also needs a role that can assign roles there, such as Role Based Access Control Administrator.
- **A writer grant** is a DNS Zone Contributor role assignment on the zone, for a service principal's object id. The driver knows its own by a name it derives from the zone and the principal, and by the description `autark8s-dns-azure: writer grant`, and revokes no other. Where someone else made the same assignment, the driver lists it and leaves it alone.
- **A writer can delete its zone,** by choice: DNS Zone Contributor allows it, and a built-in role needs no custom role definition in the subscription.
- **A batch is not atomic.** A conflict the driver can see beforehand changes nothing. A failure during the writes leaves the earlier ones in place.
- **Azure's limits are per zone:** [60 lists, 200 creates, 200 updates and 200 deletes a minute](https://learn.microsoft.com/en-us/azure/azure-resource-manager/management/azure-subscription-service-limits#azure-dns-limits). Over one, the driver waits as long as Azure asks when the operation's time limit allows it, and fails with unavailable otherwise.

## The Google Cloud DNS driver

| Key                | In          | What                                                                                                                                                                                                                                        |
| ------------------ | ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `project_id`       | settings    | The project that holds the zones                                                                                                                                                                                                            |
| `credentials_json` | credentials | A service account's key, or an external account's configuration (workload identity federation), which names the file of its own token: the driver takes no other `credential_source`. Its `type` is `service_account` or `external_account` |

- **It declares** `zones`, `writer-grants` and `atomic-batch`: a batch is one change of Cloud DNS.
- **Its account needs** `roles/dns.admin` on the project.
- **It finds a zone by its DNS name** among the project's public zones, and refuses two with the same one. The zone it makes for a name always has the same resource name, such as `autark8s-ci-infra-example-com-1a2b3c4d`, so two calls at once can't make two. When Google's answer to the making of a zone is lost, the driver finds the zone on its next try and says it did not make it.
- **A writer grant** is for a service account's email, and is two bindings in the zone's own IAM policy: `roles/dns.admin`, with a condition that leaves it only the records, and `roles/dns.reader`. The writer can neither delete the zone nor change its policy. The driver knows its own bindings by their role, their condition and its title, `autark8s-dns-google: writer grant`, and revokes no other. Where the account already holds `roles/dns.admin` on the zone with no condition, the driver lists the account and leaves that binding alone.
- **A writer finds only the zones the driver made,** by their resource name: the right to list zones exists only on the project. For another zone, give it `roles/dns.reader` on the project too, with which it reads every zone there.
- **It writes every record type of Cloud DNS** but DNSKEY, which is only for a zone that moves between providers, and SPF, which TXT replaces. It lists a value in one spelling, whichever one Cloud DNS holds: host names and digests in lower case, and a service's parameters in the order of their keys.
- **A set with a routing policy** is listed with no values, and no change touches it.
- **Cloud DNS takes [1,200 requests a minute](https://cloud.google.com/dns/docs/error-messages) from one account in a project,** and refuses bursts. The driver tries again, with growing waits, when the operation's time limit allows it, and fails with unavailable otherwise. A batch takes a request for each of its sets and two more.

## The RFC 2136 driver

It writes to any DNS server that takes dynamic updates signed with a TSIG key, such as BIND, Knot, PowerDNS or Technitium.

| Key              | In          | What                                                                     |
| ---------------- | ----------- | ------------------------------------------------------------------------ |
| `server`         | settings    | The zones' primary server: a host name or an address                     |
| `port`           | settings    | Its port, a number; 53 when absent                                       |
| `tsig_key_name`  | credentials | The TSIG key's name on the server                                        |
| `tsig_secret`    | credentials | The key's secret, in base64                                              |
| `tsig_algorithm` | credentials | `hmac-sha256`, `hmac-sha384` or `hmac-sha512`; `hmac-sha512` when absent |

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

- **`server` is the primary itself,** not a secondary that forwards updates: the driver reads the zone there again right after it writes. The two clocks may be 5 minutes apart at most.
- **A writer** is a second key that the operator makes on the server, with the same two rights on the cluster's zone or on less of it. A key that may not transfer the zone can't write it through the driver.
- **Each batch reads the whole zone twice:** to check what the changes expect, and to see that the server holds what was written. A server answers success for a record it ignores, such as a CNAME beside another set; the driver fails with conflict then, and the rest of the batch stays written.
- **A batch that fits in one DNS message of 64 KB is one update,** on the condition that every set is still as it was read: a conflict changes nothing. A longer batch takes several updates, and an error then says how many the server had made.
- **An answer must be signed with the key,** each message of a transfer included.
- **A NOTAUTH with no signature is settled by one more query.** Knot and PowerDNS give it for a zone they don't serve and for a key they don't take. The driver asks for the zone's SOA record with no key. It fails with not-found only when the server answers, for a zone above, that the name has none, and with unauthenticated otherwise. For a zone with no parent on that server, the message names both causes.
- **It neither lists nor writes the records a server makes itself** when it signs a zone, such as RRSIG and DNSKEY, or ZONEMD, its digest of the zone.

## The Route 53 driver

| Key                       | In          | What                                                                                                                                       |
| ------------------------- | ----------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `region`                  | settings    | Optional, `us-east-1` unless it is set. Route 53 is global: the region picks the AWS partition, such as China's, and where a role is taken |
| `access_key_id`           | credentials | An IAM user's access key                                                                                                                   |
| `secret_access_key`       | credentials | Its secret                                                                                                                                 |
| `role_arn`                | credentials | In place of the access key: the role to take                                                                                               |
| `web_identity_token_file` | credentials | With `role_arn`: the path of an OIDC token the role trusts, read on each login                                                             |

- **It declares** `zones`, `writer-grants` and `atomic-batch`.
- **Its credentials need,** on every hosted zone: `route53:ListHostedZonesByName`, `route53:GetHostedZone`, `route53:CreateHostedZone`, `route53:DeleteHostedZone`, `route53:ListResourceRecordSets` and `route53:ChangeResourceRecordSets`. For writer grants also, on every user: `iam:ListUsers`, `iam:GetUser`, `iam:ListUserPolicies`, `iam:GetUserPolicy`, `iam:PutUserPolicy` and `iam:DeleteUserPolicy`.
- **A zone is the public hosted zone of its name.** Route 53 lets an account have several: every operation on such a name fails with a conflict that names their ids. Private hosted zones are not seen.
- **Two calls that make one zone at once** leave one: each looks again after it has made its zone, and deletes its own when the other's is to stay. That check can take 5 seconds.
- **A batch is one Route 53 request,** made as a whole or not at all. Route 53 takes 1,000 records and 32,000 characters of values at once, with the sets a batch replaces counted too: a larger batch fails with invalid-argument, and the caller sends fewer changes at a time.
- **A change is done when Route 53 has accepted it.** Its name servers have it within about a minute; the driver does not wait for that.
- **A writer is an IAM user,** and its principal the user's whole ARN. A role's is refused.
- **A writer grant** is an inline policy on the user, `autark8s-dns-route53-<zone id>`, which lets it list and change the records of that zone. The driver revokes no other policy. Where the user has the very same policy under another name, the driver lists the user and leaves that policy alone.
- **Listing grants** uses `iam:GetAccountAuthorizationDetails` filtered to users when allowed. If IAM denies it, the driver lists each user’s inline policies separately and reads their documents.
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

Both answer on port 8080. With `--debug` they log what each driver call took.

- `/healthz` succeeds from the bridge's start, while it waits for its drivers too: its liveness and readiness probes.
- `/drivers` has a line per provider: `ok`, or why its driver doesn't answer.
- `/drivers/<provider>` fails with 503 while that provider's driver doesn't answer.

A driver sidecar that restarts makes the pod not ready, so the bridge's Service publishes not-ready addresses: cert-manager still reaches the other providers. Readiness then no longer gates the Service: a new pod's address is published before the bridge listens, and cert-manager retries until it does.

- **Choice: not an operator.** It has no custom resources and no control loop: external-dns and cert-manager stay the controllers, and each call to the bridge becomes one or two driver runs.
- **Choice: cert-manager reaches it through its own `rfc2136` solver, not a webhook solver.** A webhook solver needs an aggregated API, and while one is down every client that lists the API groups is affected: namespace deletion waits, and possibly Helm.
- **Choice: a sidecar for each provider, not each driver,** so two accounts at one cloud never share a process.

**Each provider's driver runs beside the bridge,** in both of its pods, as a native sidecar: an init container with `restartPolicy: Always`, which the cluster adds for each provider.

```yaml
initContainers:
  - name: driver-main
    image: ghcr.io/a-h-i/autark8s/adi-driver-azure:0.1.0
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
```

- **Beside external-dns, the driver also mounts an empty folder** at `/var/run/secrets/kubernetes.io/serviceaccount`, with a volume of the pod for it. That pod has a ServiceAccount token, which Kubernetes mounts in every container that mounts nothing there, and a driver needs none. The bridge's own Deployment has no token.
- **The bridge dials `<provider>/adi.sock`** in `/run/adi`, or the folder `--sockets` names. Each provider has a folder of its own, an `emptyDir` that only its driver's container and the bridge's mount. Drivers share the pod's user, so a socket folder two drivers could write would let one stand in for the other and receive its credentials: never mount one folder in two drivers. A driver in a cluster serves gRPC; exec is for the CLI.
- **When it starts, it waits up to 20 seconds** for its drivers to answer, all at once, and doesn't start with one that is another driver than `bridge.yaml` names, or that speaks another protocol. One that doesn't answer is logged, and only its provider's calls fail until it does; the others are served. A provider's first call checks its driver the same way, so one that comes up later as another driver is refused too. A driver that restarts later is waited for within each call's time limit by a call started after the bridge has seen it go; a call already sent when it dies fails with unavailable, and external-dns and cert-manager try it again as they do any failure.
- **`autark8s-dns-<driver> probe --socket <path>`** exits 0 when the driver serving the socket answers, and 1 otherwise, within 3 seconds: the sidecar's liveness probe, since a driver's image has no shell.
- **The pod runs every container as user 65532,** which the driver's socket (mode 0600) and the bridge share. The driver a socket answers as is checked against `bridge.yaml`, but a driver names itself: the separate socket folders, not that check, keep one driver from standing in for another.
- **The credentials stay with the bridge,** which sends them with each call. A credential that names a file, such as `federated_token_file`, is read by the driver, so that file is mounted in the driver's container.

**Its files** are in `/etc/adi-bridge`, or the folder `--config` names:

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

**A change of them** takes effect with no restart by hand:

- **`bridge.yaml` is read when the bridge starts,** so a change has to roll the pods. The cluster makes the ConfigMap `adi-bridge` with a `configMapGenerator` and leaves the hash in its name: a change gives a new name, which rolls the RFC 2136 server's Deployment and upgrades external-dns's release. Kustomize writes the new name into the release through `kustomizeconfig.yaml` in `provider/adi`.
- **`bridge.yaml` holds no `${…}`.** Kustomize takes the hash before Flux substitutes, so a changed cluster setting would not roll the pods.
- **The bridge doesn't start with a `bridge.yaml` it refuses,** and the old pods are gone by then. No record is written until it is right; those that exist stay.
- **The writer Secrets and the TSIG Secret are mounted as folders** and read on each use, so a new value needs no restart. Kubernetes takes a minute or two to bring it to the pods.
- **A new zone** also goes in external-dns's `domainFilters` and in the solver's `dnsZones`.

**The drivers:**

- **The bridge logs every record it writes and every failure with its reason.** Neither external-dns nor cert-manager shows the reason.

**For external-dns:**

- **A record and its ownership record go together.** A batch that fails for what may be one record's fault is sent again in halves, so a record the provider refuses stops no other. A provider that can't be reached is not asked again until the next sync.
- **Every failure is a 500,** which external-dns tries again at its next sync. It exits on any other failure, a late answer included: its webhook timeout is 90 seconds, and the bridge answers within 75.
- **ADI has no routing policies and no provider-specific properties:** a record with a set identifier is left out, with one error in the log for as long as it stays, and the properties are ignored.

**For cert-manager:**

- **It takes only single TXT records at an `_acme-challenge` name,** added or removed, signed with HMAC-SHA-256, 384 or 512 by the key named after the provider. An update for a zone that isn't that provider's gets REFUSED. So does a TXT record at any other name, such as an SPF record or one of `cluster sync`'s ownership markers. A removal there succeeds and does nothing, with a warning in the log, since a refusal would keep the challenge, and its namespace, from being deleted.
- **It answers within 1.5 seconds,** as cert-manager waits 2. A driver that takes longer goes on, the answer is SERVFAIL, and cert-manager's next try gets the result.
- **Updates that come during a run go together in the next one,** so a slow driver gets no queue.
- **It runs as one replica:** another would not know of the first one's runs.

## Change it

- **After a change to the schema,** run `mise run adi-proto` and commit what it generates. The `adi-proto` check fails on generated code that is out of date.
- **Tests:** the `unit:adi`, `unit:adi-bridge` and `unit:dns-<driver>` tasks and `mise run lint:go` cover every module. The Azure tests run on the Azure SDK's fake servers, the Google ones on a fake of its API, the RFC 2136 ones on a fake server in the test's own process, and the Route 53 ones on a fake of AWS's HTTP APIs; only the live tests reach a provider, or BIND.
- **Azure's live test** runs the conformance test on a zone `adi-live-<time>-<random>.invalid` that it makes at Azure and deletes, after deleting any such zone older than an hour that a killed run left, logs what each operation takes, and fails where Azure answers an error other than its fake does. It can't show how long a new role assignment takes to work, only how long until Azure lists it. It runs only with `ADI_AZURE_LIVE=1`:

  ```sh
  cd adi/drivers/azure
  ADI_AZURE_LIVE=1 go test -count=1 -timeout 40m -run '^TestLive$' -v .
  ```

  Set `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_SUBSCRIPTION_ID`, `ADI_AZURE_RESOURCE_GROUP`, and either `AZURE_FEDERATED_TOKEN_FILE` or `AZURE_CLIENT_SECRET`. The [adi-live-azure](../.github/workflows/adi-live-azure.yaml) workflow runs it when the schema, the SDK or this driver changes, with GitHub's OIDC token, whose subject is `repo:a-h-i@26918344/autark8s@1476631536:environment:adi-live`: the owner and the repository with their ids, which `gh api repos/a-h-i/autark8s/actions/oidc/customization/sub` prints.

- **Google's live test** does the same on a zone at Cloud DNS. It also acts as a service account that has only a writer grant, where the account may create its tokens, and otherwise skips that part with a warning on the workflow's run. It runs only with `ADI_GOOGLE_LIVE=1`:

  ```sh
  cd adi/drivers/google
  ADI_GOOGLE_LIVE=1 go test -count=1 -timeout 40m -run '^TestLive$' -v .
  ```

  Set `GCP_PROJECT_ID`, `GCP_WORKLOAD_IDENTITY_PROVIDER` (`projects/<number>/locations/global/workloadIdentityPools/<pool>/providers/<provider>`), `ADI_GOOGLE_TOKEN_FILE` (an OIDC token that provider trusts) and `ADI_GOOGLE_WRITER` (a service account's email). The [adi-live-google](../.github/workflows/adi-live-google.yaml) workflow runs it when the schema, the SDK or this driver changes, with GitHub's OIDC token, whose subject ends in `environment:adi-live-gcp`. The sandbox's provider takes only tokens of this repository.

- **Route 53's live test** does the same on zones and IAM users named `adi-live-<time>-<random>`, the users under the path `/adi-live/`, writes records with a writer's own access key, whose only right is the grant, and makes and deletes a set of each type the conformance test leaves out, sending each batch twice. It runs only with `ADI_ROUTE53_LIVE=1`:

  ```sh
  cd adi/drivers/route53
  ADI_ROUTE53_LIVE=1 go test -count=1 -timeout 40m -run '^TestLive$' -v .
  ```

  Set `AWS_REGION`, and either `AWS_ROLE_ARN` and `AWS_WEB_IDENTITY_TOKEN_FILE` or `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`. Besides the driver's rights it needs, on `user/adi-live/*`, `iam:CreateUser`, `iam:DeleteUser`, `iam:CreateAccessKey`, `iam:ListAccessKeys` and `iam:DeleteAccessKey`. The [adi-live-route53](../.github/workflows/adi-live-route53.yaml) workflow runs it, with GitHub's OIDC token, whose audience is `sts.amazonaws.com` and whose subject, which the role trusts, is `repo:a-h-i@26918344/autark8s@1476631536:environment:adi-live-aws`.

- **The RFC 2136 driver's live test** runs the conformance test on BIND, on a plain zone and a signed one, and fails where BIND refuses a request in another way than the fake does. `adi/drivers/rfc2136/live-bind` starts BIND in a container, makes the zones and the keys for the run, and removes all of it. The [adi-live-rfc2136](../.github/workflows/adi-live-rfc2136.yaml) workflow runs it when the schema, the SDK or this driver changes.

- **The bridge's live test,** `adi/bridge/live/run`, makes a kind cluster from the platform's manifests, with Cilium in default deny, and has external-dns and cert-manager write two zones of a BIND server through the bridge and the RFC 2136 driver, with certificates from Pebble, a test ACME server. It covers a refused record, a refused zone, a DNS server that stops answering, a driver that can't reach it and a zone added to `bridge.yaml`, and prints what the driver's calls took. `--keep` leaves the cluster. The [adi-live-bridge](../.github/workflows/adi-live-bridge.yaml) workflow runs it.

- **A new driver** is a folder in `drivers/` with its own `go.mod`, which takes the SDK by a `replace` line. Add it to [mise-tasks/lint/go](../mise-tasks/lint/go) give it a `unit:dns-<driver>` task in [mise-tasks/unit](../mise-tasks/unit/) with a line in [scripts/coverage-minimums](../scripts/coverage-minimums), give it an image, `images/adi-driver-<driver>`, like the others, and a live test whose workflow is `adi-live-<driver>`: its release's gate.

## Release it

Each driver and the bridge has its own versions, apart from autark8s's: a signed tag `adi/drivers/<driver>/vX.Y.Z` or `adi/bridge/vX.Y.Z` on main publishes it. [The release flow](../docs/contributing/release-flow.md#9-adis-releases) says how.

A project installs a driver for the CLI through mise, from its release's archives, on a minor line whose newest patch it takes:

```toml
[tool_alias]
autark8s-dns-azure = "github:a-h-i/autark8s"

[tools.autark8s-dns-azure]
version = "0.1"
version_prefix = "adi/drivers/azure/v"
matching_regex = "^autark8s-dns-azure-"
```
