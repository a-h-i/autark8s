# OpenBao

An optional secret store, for secrets that should be generated in the cluster, entered by a person, or copied from an operator, and never be in git. A cluster gets it with `autark8s cluster component add <cluster> infra:openbao`. It needs `infra:external-secrets` and three nodes with `data_disks` in `topology/clusters/<cluster>.yaml`, one per replica; the command refuses a cluster that has none. Apps reach it through external-secrets, each namespace in its own path. The SOPS files of [secrets.md](secrets.md) still hold what must exist before OpenBao does.

## 1. The rules

| Rule                                                                                                       | Enforced by                                                                          |
| ---------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| A namespace reads and writes only `secret/<namespace>/…`                                                   | The policy `namespace-store`, templated on the signed-in service account's namespace |
| Only a service account named `openbao-store` signs in for a namespace                                      | The Kubernetes auth role `namespace-store`                                           |
| No root token and no recovery keys exist                                                                   | OpenBao's self-initialisation, which revokes its root token when it is done          |
| Only the operators' `admin` role changes OpenBao after its first start                                     | The OIDC role `admin`, bound to that role in the provider's groups claim             |
| Among pods, only external-secrets and those in `openbao` (the replicas and the snapshot job) reach OpenBao | The policies in `kubernetes/controllers/openbao/policies/`, under default deny       |
| The replicas sit on different nodes                                                                        | The chart's required pod anti-affinity                                               |

A node's own host reaches the replica on it whatever the policies say (Cilium's host firewall is off), which is how Alloy scrapes metrics on `:8200`.

## 2. Unseal

- **The `kmip` seal.** A KMS that speaks KMIP holds the key that wraps OpenBao's root key. Every replica unseals itself at start, with no person involved.
  - KMIP is a protocol, so the platform names no vendor. The cluster's own folder names the KMS.
  - The key is created and activated at the KMS first; OpenBao won't create it.
- **What a cluster supplies,** in `kubernetes/<cluster>/controllers/openbao/` (the starter writes `cluster.yaml`, `egress.yaml`, and `kustomization.yaml`; you create the three `.sops.yaml` files):

  | File                            | Holds                                                                                                                         |
  | ------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
  | `cluster.yaml`                  | The ConfigMap `openbao-cluster`: `KMIP_ENDPOINT` (host:port), `KMIP_KEY_ID`, and `SNAPSHOT_S3_ENDPOINT`, `_BUCKET`, `_REGION` |
  | `egress.yaml`                   | The egress to the KMS host on 5696, and from the snapshot job to the object store on 443                                      |
  | `openbao-kmip.sops.yaml`        | The client certificate and key OpenBao presents to the KMS (`client.crt`, `client.key`)                                       |
  | `openbao-oidc.sops.yaml`        | The client secret of OpenBao's client at the OpenID Connect provider (`client-secret`)                                        |
  | `openbao-snapshot-s3.sops.yaml` | The object store credential the snapshot job writes with (`access-key-id`, `secret-access-key`)                               |

- **A KMS with a private CA:** add `ca.crt` to `openbao-kmip`, and set `server.extraEnvironmentVars.BAO_KMIP_CA_CERT: /openbao/userconfig/openbao-kmip/ca.crt` in a patch of the HelmRelease. The seal reads no CA file by default, so a public CA needs nothing.
- **The cost:** OpenBao depends on the KMS at every start. While the KMS is unreachable, a restarted replica stays sealed; running ones keep serving.

## 3. The first start

OpenBao sets itself up from `kubernetes/controllers/openbao/initialize/initialize.hcl`, once, on the first replica of a new cluster. It needs the auto-unseal of §2.

- **What it makes:**
  - the KV v2 mount `secret`;
  - Kubernetes auth at `auth/kubernetes`, with the roles `namespace-store` (§5) and `snapshot` (§6);
  - the policies `namespace-store`, `snapshot` and `admin`;
  - OIDC auth at `auth/oidc`, from `operator-oidc-vars`, with the role `admin` (§4).
- **It then revokes its root token.** It makes no recovery keys.
- **The audit device is there before the first request.** The server's configuration (`helmrelease.yaml`) declares it. Each replica writes the audit lines of the requests it handles to its own stdout, standbys included, where the log collector takes them (§8).
- **Only `openbao-0` runs it, and only when each other replica is absent or answers that it is uninitialised.** `initialize/flags.sh` decides, in the chart's start script, and logs why. A replica given the file while it waits to join another builds a Raft cluster of its own instead of joining, so the file reaches one replica and never one that has peers.
  - The three replicas start together (`podManagementPolicy: Parallel`), so the others can answer. The headless Service `openbao-internal` lists pods that aren't ready once they have an address, so a name with no DNS record is a pod that doesn't exist or is still Pending.
  - A replica that resolves but doesn't answer within 60 seconds counts as initialised: `openbao-0` then starts without the file and waits to join. On a new cluster that leaves all three uninitialised; delete the pod `openbao-0` to ask again.
  - **If `openbao-0` is rebuilt after losing its volume, start it only while `openbao-1` and `openbao-2` are Running,** so it finds them initialised and joins them. A peer that is Pending has no record and counts as absent, so `openbao-0` would build a Raft cluster of its own.
- **It never runs again.** A change to `initialize.hcl` does nothing on a running cluster; an admin makes the same change by hand (§4). The file describes a new cluster's starting state.
- **Check `openbao-0`'s log after the first start.** OpenBao logs `beginning post-unseal configuration` when it starts the requests, and prints no line when they finish; a failure logs `failed to initialize` with the request that failed, and the server exits.
- **A failure stops it half way.** OpenBao keeps a marker of the unfinished run, and from then on refuses to unseal (`self-initialization failed: refusing to unseal`), so the replicas stay sealed and `OpenBaoSealed` fires. There is no root token and no admin to repair it. The way back: delete the three volume claims and their pods, fix the cause, and let OpenBao start again. With data worth keeping, then restore a snapshot (§6).

## 4. Admins

- **An admin signs in through the operators' OpenID Connect provider,** with the `admin` role in the groups claim (`OIDC_GROUPS_CLAIM`). The role's policy `admin` may do everything.
- **No ingress.** An admin reaches OpenBao through a port-forward:

  ```sh
  kubectl -n openbao port-forward svc/openbao-active 8200
  BAO_ADDR=http://127.0.0.1:8200 bao login -method=oidc role=admin
  ```

  The provider's client for OpenBao allows the callbacks `http://localhost:8250/oidc/callback` (the CLI) and `http://localhost:8200/ui/vault/auth/oidc/oidc/callback` (the UI).

- **The cost:** unlike the clusters ([sign-in-and-roles.md](sign-in-and-roles.md#2-the-convention-one-provider-one-set-of-roles-a-client-per-app)), OpenBao has no admin path that skips the provider. While the provider is down, nobody can change OpenBao; apps keep reading and writing their own paths.

## 5. One path per namespace

- **A namespace's `SecretStore` signs in as its service account `openbao-store`,** through the role `namespace-store`, which admits that name in any namespace. [secretstores.yaml](../examples/reference/kubernetes/production/apps/forgejo/secretstores.yaml) in the reference project is the pattern.
  - The token must be issued for the audience `openbao`: the store requests it (external-secrets' `serviceAccountRef.audiences: [openbao]`). A token for another audience, such as the API server's, is refused.
- **The policy `namespace-store` grants `secret/data/<namespace>/*` and `secret/metadata/<namespace>/*`,** where `<namespace>` is the signed-in service account's own. It is one templated policy, so a new namespace needs no change in OpenBao.
- **Creating the service account is the namespace's choice.** Anyone who can create a service account named `openbao-store` in a namespace can read that namespace's secrets, which is the same as being able to read its Kubernetes Secrets.

## 6. Snapshots

- **A CronJob takes a Raft snapshot daily** and writes it to the cluster's object store, as `openbao/<time>.snap` in `SNAPSHOT_S3_BUCKET`. It signs in with its own service account through the role `snapshot`, whose policy reads `sys/storage/raft/snapshot` and nothing else.
- **Keep them as long as the bucket's lifecycle rules say.** The job deletes nothing.
- **Generated secrets exist only in OpenBao,** so a cluster rebuilt without a snapshot loses them. A snapshot restores them: `docs/procedures/restore-openbao.md`, whose steps have not been run against a cluster.
- **A snapshot is sealed with the KMS key.** Restoring it needs the same key, so the key outlives the cluster.

## 7. Alerts

In `kubernetes/configs/openbao/`, from every replica's metrics (one PodMonitor) and kube-state-metrics:

- `OpenBaoSealed`: a replica sealed for 10 minutes.
- `OpenBaoNoLeader` (`critical`): no active replica for 5 minutes.
- `OpenBaoSnapshotMissing`: no successful snapshot in 26 hours.
- A failed snapshot Job, and replicas not ready, raise the base's `JobFailed` and `WorkloadNotRolledOut`.

## 8. Choices

- **Plain HTTP between pods.** Cilium already encrypts traffic between nodes ([cni.md](networking/cni.md)), and only the policies of §1 admit other pods.
- **The audit device is declared in the server's configuration, not made through the API.** OpenBao recommends that, and refuses an API request for one unless `unsafe_allow_api_audit_creation` is on, because an audit device can write files in the pod or send to an address.
  - **Why not turn that option on for the first start alone,** in `initialize.hcl`: it comes back. When all three replicas stop together, `openbao-0` can find its peers absent and load the file again, on a cluster that was set up long ago. It would then allow new devices until its next restart.
  - **The cost:** the configuration owns the device. OpenBao deletes a declared device that leaves the configuration, and refuses to serve when a declared one differs from the one it stored. The replicas still report Ready then, so a rolling update doesn't stop, and ends with no leader. To change the device, declare the new one under another path, and remove the old one in a later update.
  - **An audit device made through the API at the same path stops a replica from serving:** disable it (`bao audit disable stdout`) before the replica gets this configuration. A snapshot that holds one can't be restored under this configuration: the restore ends with no leader and no way to sign in.
- **The chart's own monitor and snapshot agent are not used.** The monitor scrapes the active replica alone, so a sealed standby would go unseen. The agent takes neither a region nor this layout of the ConfigMap, and restarts a failed run in place.
