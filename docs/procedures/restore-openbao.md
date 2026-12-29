# Restoring OpenBao from a snapshot

**Unverified:** no step here has been run against a cluster. The website leaves this page out until they have been.

After a restore of an earlier cluster's snapshot, a replica that restarts can fail to rejoin (`tls: unrecognized name`) while its pod stays Ready. Restarting all three replicas together fixed it the one time it was seen.

Replaces everything a cluster's OpenBao holds with a snapshot from the object store: after a rebuild, or after a lost Raft cluster. Every secret written since the snapshot is lost.

After a first start that failed half way, OpenBao stays sealed and has no admin, so it can't restore yet: delete its three volume claims and pods, fix the cause, let it start again, then follow these steps ([openbao.md](../../design/openbao.md#3-the-first-start)).

- **Needs:**
  - the cluster's OpenBao running and unsealed, through the same KMS key the snapshot was sealed with ([openbao.md](../../design/openbao.md#2-unseal));
  - the `admin` role at the operators' OpenID Connect provider;
  - read access to the snapshot bucket, and the `aws` and `bao` CLIs;
  - the cluster's kubeconfig (`eval "$(autark8s cluster kubeconfig <cluster>)"`);
  - if you ever made the audit device `stdout` through the API, a snapshot taken after you ran `bao audit disable stdout`: restoring an earlier one ends with no leader and no way to sign in ([OpenBao](../../design/openbao.md#8-choices)).
- **Leaves:** OpenBao holding the snapshot's data, on all three replicas, and every `ExternalSecret` synced from it.

1. **After a rebuild, keep the apps stopped**. A project whose apps generate secrets suspends `apps` through its cluster's `kustomization.yaml` before the rebuild, so no app starts with values the new OpenBao generated; see the reference project's README ([Rebuilding the cluster](../../examples/reference/README.md#rebuilding-the-cluster)). Revert that change after step 6.

2. **Pick the snapshot**. The endpoint and bucket are in `kubernetes/<cluster>/controllers/openbao/cluster.yaml`:

   ```sh
   aws s3 ls s3://<bucket>/openbao/ --endpoint-url <endpoint>
   aws s3 cp s3://<bucket>/openbao/<time>.snap openbao.snap --endpoint-url <endpoint>
   ```

   The newest is last; the name is the time it was taken, in UTC.

3. **Reach the active replica and sign in:**

   ```sh
   kubectl -n openbao port-forward svc/openbao-active 8200
   export BAO_ADDR=http://127.0.0.1:8200
   bao login -method=oidc role=admin
   ```

   A browser opens at the provider. `bao status` then shows `Sealed false` and `HA Mode active`.

4. **Restore:**

   ```sh
   bao operator raft snapshot restore -force openbao.snap
   ```

   `-force` is needed when the snapshot comes from an earlier cluster, as after a rebuild; leave it out to restore this cluster's own snapshot. A `permission denied` means the sign-in is not `admin`. The token from step 3 belongs to the replaced data and stops working.

5. **Check every replica holds it:**

   ```sh
   for i in 0 1 2; do kubectl -n openbao exec openbao-$i -- bao status -format=json | jq '{sealed, initialized}'; done
   bao login -method=oidc role=admin
   bao operator raft list-peers
   ```

   Each replica is `initialized` and not `sealed`, and `list-peers` shows three voters, one the leader. A sealed replica: `kubectl -n openbao logs openbao-<n>` names the KMS error.

6. **Let external-secrets read again:**

   ```sh
   kubectl get externalsecrets -A
   ```

   Each is `SecretSynced` within its refresh interval. To sync one now: `kubectl -n <namespace> annotate externalsecret <name> force-sync=$(date +%s) --overwrite`.

It worked when every replica is unsealed, `list-peers` shows three voters, and every `ExternalSecret` is synced.
