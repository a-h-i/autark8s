# Changing a StatefulSet's volume claims

Moves a chart's StatefulSet to new volumes when a change adds, removes, resizes or reshapes its `volumeClaimTemplates`, such as a claim turned into a generic ephemeral volume. Kubernetes can't change a StatefulSet's claim templates in place, so the StatefulSet is recreated and its pods replaced.

A change of size only is shorter: grow each claim in place first, `kubectl -n <namespace> patch pvc <claim> -p '{"spec":{"resources":{"requests":{"storage":"<size>"}}}}'`, when its StorageClass has `allowVolumeExpansion: true`. Then run steps 1 to 3; no pod needs replacing, and no claim is deleted.

- **Needs:** the change merged to `main`, and the cluster's kubeconfig (`eval "$(autark8s cluster kubeconfig <cluster>)"`).
- **Leaves:** the StatefulSets in their new shape, every pod on its new volume, and the old claims deleted.

1. **Wait until Helm has the new release.** Let Flux apply the change, or `flux reconcile source git flux-system`, then:

   ```sh
   helm -n <namespace> get manifest <release> | yq 'select(.kind=="StatefulSet" and .metadata.name=="<statefulset>") | .spec.volumeClaimTemplates'
   ```

   It shows the new claim templates (`null` when there are none). Until it does, don't delete anything: the HelmRelease's drift correction recreates a deleted StatefulSet from the last release Helm deployed, old claims and all. An upgrade that fails on a webhook that didn't answer (`failed calling webhook "<name>"`) is retried by Flux.

   Then read whether that release deployed:

   ```sh
   helm -n <namespace> history <release> --max 1
   ```

   `helm get manifest` shows the latest release even when it failed. A release that failed on `spec.volumeClaimTemplates: … field is immutable` is the API server refusing the new templates; Flux retries it about once a minute. Go on to step 3: the first retry after the delete creates the StatefulSets, and the release deploys. Any other failure: fix it first.

2. **Check that the live StatefulSet kept its old claims:**

   ```sh
   kubectl -n <namespace> get statefulset <statefulset> -o jsonpath='{.spec.volumeClaimTemplates[*].metadata.name}'
   ```

   The upgrade can succeed and still leave the old claim templates in place. Where they clash with a new volume of the same name, the claim wins and the pods keep mounting the old claims.

3. **Delete the StatefulSets and keep their pods,** then let Flux recreate them:

   ```sh
   kubectl -n <namespace> delete statefulset <statefulset>... --cascade=orphan
   flux reconcile helmrelease <release> -n <namespace>
   ```

   Step 2's command now prints the new claims, or nothing. The new StatefulSets adopt the running pods.

4. **Replace the pods one at a time,** one zone at a time for a zoned component:

   ```sh
   kubectl -n <namespace> delete pod <pod>
   kubectl -n <namespace> wait pod/<pod> --for=condition=Ready --timeout=300s
   ```

   A StatefulSet's revision doesn't cover its claim templates, so it never replaces these pods by itself. Each new pod mounts its new volume: `kubectl -n <namespace> get pod <pod> -o jsonpath='{.spec.volumes}'`. Wait for it to be ready before the next.

5. **Delete the old claims,** once no pod mounts them:

   ```sh
   kubectl -n <namespace> get pvc
   kubectl -n <namespace> delete pvc <old-claim>...
   ```

   A claim from a StatefulSet is named `<template>-<pod>`; an ephemeral volume's is `<pod>-<volume>`.

It worked when every pod is ready on its new volume and `kubectl -n <namespace> get pvc` lists none of the old claims.
