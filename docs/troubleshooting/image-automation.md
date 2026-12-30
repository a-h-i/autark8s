# Image automation doesn't deploy a new image

A new image is in the registry, but its tag doesn't reach `main`, or the cluster's `apps` layer stops applying. This covers every cluster that runs Flux's image automation ([image-automation.md](../capabilities/image-automation.md)); `production` is the example. Run `eval "$(autark8s cluster kubeconfig <cluster>)"` first.

## Healthy

```sh
kubectl get imagerepository,imagepolicy -A
flux get sources git autark8s-img-update-automation
flux get image update autark8s-img-update-automation
flux get kustomizations
```

- Every ImageRepository and ImagePolicy is Ready, with a tag count and no 401 or 403.
- The source and the ImageUpdateAutomation, both named `autark8s-img-update-automation`, are Ready.
- `infra-configs` and `apps` are Ready.
- After a new image, a commit by `Flux image automation` on `main` (defaults; check `image-automation-vars` if `IMAGE_AUTOMATION_AUTHOR_NAME`, `IMAGE_AUTOMATION_BRANCH`, or `IMAGE_AUTOMATION_REPO_URL` is overridden), with `<cluster>: update images [skip ci]` in its subject, changes every line that carries the policy's marker. With the tags already current there is nothing to change, so no commit appears.

## Likely causes

None of these has been confirmed yet; move one up to "Causes seen" when it is.

- **`apps` says its dependency isn't ready:** `infra-configs` is not Ready, often because the image automation in it is not. A wrong GitHub App key, a missing `flux-image-automation` Secret or a GitHub outage stops every `apps` reconcile, other manifest changes included. `flux get sources git autark8s-img-update-automation` shows the error.
- **The ImageRepository can't list tags:** a 401, 403 or 429 in `kubectl describe imagerepository -n <namespace> <name>`. A private registry needs a pull Secret named in the ImageRepository, with read access to each repository it lists. A public one may be limiting requests: lengthen the `interval`.
- **The policy picks an old tag or none:** the tag it should pick is missing from the registry, or the policy's filter doesn't match it. `kubectl get imagepolicy -A -o wide` shows the tag it chose; compare it with the tags the registry lists.
- **The policy can't access an ImageRepository in another namespace:** when an ImageRepository lives outside `flux-system`, it needs an `accessFrom` selector allowing `kubernetes.io/metadata.name: flux-system` so the ImagePolicy in `flux-system` can read it.
- **The tag is chosen but no commit appears:** the line has no marker, the marker names another policy, or the file is outside the automation's path, `kubernetes/<cluster>/apps/`. The marker reads `# {"$imagepolicy": "<namespace>:<policy>:tag"}`, with the policy's own namespace.
- **A push from the automation is rejected:** another cluster's automation, or a person, pushed to `main` (or the `IMAGE_AUTOMATION_BRANCH` override) first. `ImageUpdateAutomation` runs every 15 minutes and the `GitRepository` source polls every hour, so it lands on a later run. A push that is always rejected points at the branch's protection rules, or at the GitHub App lacking write access to the repo's contents.
- **The commit lands but the pods don't change:** that is no longer image automation. `flux get kustomizations` and the app's own `HelmRelease` or Deployment show where it stopped.
