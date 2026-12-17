# ADI, the Autark8s DNS Interface

The interface between autark8s and a DNS provider. A driver is an executable, `autark8s-dns-<driver>`, that implements it for one kind of provider.

- **The schema,** [proto/autark8s/adi/v1/adi.proto](proto/autark8s/adi/v1/adi.proto), is the reference: the operations, the form of records, the errors, the time limits and both transports.
- **The SDK,** `sdk/`, carries a driver written in Go over both transports.
- **The drivers,** `drivers/<driver>/`, are a Go module each, so a driver outside this repo takes the SDK without any cloud's SDK.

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
- **A writer grant** is a DNS Zone Contributor role assignment on the zone, for a service principal's object id. The driver knows its own by a name it derives from the zone and the principal, and by the description `autark8s-dns-azure: writer grant`, and lists and revokes no other. Where someone else made the same assignment, the grant succeeds and that assignment stays theirs.
- **A writer can delete its zone,** by choice: DNS Zone Contributor allows it, and a built-in role needs no custom role definition in the subscription.
- **A batch is not atomic.** A conflict the driver can see beforehand changes nothing. A failure during the writes leaves the earlier ones in place.
- **Azure's limits are per zone:** [60 lists, 200 creates, 200 updates and 200 deletes a minute](https://learn.microsoft.com/en-us/azure/azure-resource-manager/management/azure-subscription-service-limits#azure-dns-limits). Over one, the driver waits as long as Azure asks when the operation's time limit allows it, and fails with unavailable otherwise.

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

## Change it

- **After a change to the schema,** run `mise run adi-proto` and commit what it generates. The `adi-proto` check fails on generated code that is out of date.
- **Tests:** `mise run test-go` and `mise run lint-go` cover every module. The Azure tests run on the Azure SDK's fake servers; none reaches Azure, except the live test. The RFC 2136 tests run on a fake server in the test's own process.
- **Azure's live test** runs the conformance test on a zone `adi-live-<time>-<random>.invalid` that it makes at Azure and deletes, after deleting any such zone older than an hour that a killed run left, logs what each operation takes, and fails where Azure answers an error other than its fake does. It can't show how long a new role assignment takes to work, only how long until Azure lists it. It runs only with `ADI_AZURE_LIVE=1`:

  ```sh
  cd adi/drivers/azure
  ADI_AZURE_LIVE=1 go test -count=1 -timeout 40m -run '^TestLive$' -v .
  ```

  Set `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_SUBSCRIPTION_ID`, `ADI_AZURE_RESOURCE_GROUP`, and either `AZURE_FEDERATED_TOKEN_FILE` or `AZURE_CLIENT_SECRET`. The [adi-live-azure](../.github/workflows/adi-live-azure.yaml) workflow runs it when the schema, the SDK or this driver changes, with GitHub's OIDC token, whose subject is `repo:a-h-i@26918344/autark8s@1476631536:environment:adi-live`: the owner and the repository with their ids, which `gh api repos/a-h-i/autark8s/actions/oidc/customization/sub` prints.

- **The RFC 2136 driver's live test** runs the conformance test on BIND, on a plain zone and a signed one, and fails where BIND refuses a request in another way than the fake does. `adi/drivers/rfc2136/live-bind` starts BIND in a container, makes the zones and the keys for the run, and removes all of it. The [adi-live-rfc2136](../.github/workflows/adi-live-rfc2136.yaml) workflow runs it when the schema, the SDK or this driver changes.

- **A new driver** is a folder in `drivers/` with its own `go.mod`, which takes the SDK by a `replace` line. Add it to the `lint-go` and `test-go` tasks in `mise.toml`.
