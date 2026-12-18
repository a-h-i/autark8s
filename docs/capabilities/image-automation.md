# Image automation

Have a cluster deploy new versions of an image as they are published, without a person changing a tag. Flux commits each new tag to your repository, so the repository stays the record of what runs: a deploy is a commit by Flux, and a rollback is a revert.

**Built from:** [Flux's image automation](https://fluxcd.io/flux/guides/image-update/), two Flux controllers that watch an image's tags in a registry, pick the newest by a rule you give, and commit it.

**Use it when** a new version should deploy without a person:

- **images you build yourself,** such as your own apps: each build deploys as it lands in the registry;
- **a third-party image whose patch releases you trust,** within a version range you chose. The reference project's `production` cluster follows Forgejo's patch releases this way.

**Skip it when:**

- **you don't trust the image's source:** every tag the policy picks goes live without a person seeing it first. The ImagePolicy decides which tags it takes, such as patch or minor releases only within a range, but not what is in them;
- **you want releasing and deploying to stay apart,** for your own apps too: a build that lands in the registry is released, and a person still decides when it goes live.

**You need:**

- the project's repository on GitHub, and a GitHub App that may push to it (step 2);
- a registry Flux can list the image's tags in, with a pull Secret if it is private (step 3);
- image tags a rule can order: semantic versions, or a build time in the tag (step 3).

## How it works

Four objects do the work:

- **ImageRepository:** lists an image's tags.
- **ImagePolicy:** picks one tag from that list.
- **ImageUpdateAutomation:** writes each policy's tag into the files that carry its marker, commits and pushes.
- **A second GitRepository,** through which Flux may push. The cluster's own source, `flux-system`, uses a read-only deploy key.

## 1. Add it to the cluster

```sh
autark8s cluster component add <cluster> infra:image-automation
```

It changes two files of the cluster:

- **`kubernetes/<cluster>/<cluster>.autark8s.yaml`** lists the Flux component `flux-system/image-automation`, which runs the two image controllers on this cluster only.
- **`kubernetes/<cluster>/configs/kustomization.yaml`** lists the platform's `configs/image-automation`, which holds the source Flux pushes through and the automation, and the Secret of step 2.

The automation commits to `REPO_URL`, the HTTPS form of `repo.url` in `autark8s.yaml`, on the branch `main`. It changes only files under `kubernetes/<cluster>/apps/`, so a cluster never changes another's. Each commit is by "Flux image automation", names every image with its old and new tag, and carries `[skip ci]`, which keeps it from starting a CI run where the CI honours it, as GitHub Actions does.

To differ from those defaults, set any of these in a ConfigMap `image-automation-vars`. Every cluster reads them:

| Key                             | Default                 |
| ------------------------------- | ----------------------- |
| `IMAGE_AUTOMATION_REPO_URL`     | `REPO_URL`              |
| `IMAGE_AUTOMATION_BRANCH`       | `main`                  |
| `IMAGE_AUTOMATION_AUTHOR_NAME`  | `Flux image automation` |
| `IMAGE_AUTOMATION_AUTHOR_EMAIL` | `flux@example.com`      |

Write it in `kubernetes/settings/image-automation-vars.yaml`, and add the file to `resources` in `kubernetes/settings/kustomization.yaml`:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: image-automation-vars
  namespace: flux-system
data:
  IMAGE_AUTOMATION_BRANCH: deploy
```

## 2. Give Flux a way to push

1. Create a GitHub App with the repository permission Contents read and write. Install it on the project's repository.
2. Note its App ID, its installation ID (the number at the end of the installation's URL) and a private key (a `.pem` file).
3. Write the Secret:

   ```sh
   autark8s-secret-skeleton --secret flux-system/flux-image-automation kubernetes/<cluster>/configs/flux-image-automation.sops.yaml githubAppID githubAppInstallationID githubAppPrivateKey
   ```

   Fill in the three values with the `sops edit` command it prints.

If the branch is protected, allow the App to push to it.

## 3. Follow an image

Per image, beside the app that runs it, under `kubernetes/<cluster>/apps/`: only a cluster that runs the image controllers knows these kinds. The reference project's [`forgejo/image-automation.yaml`](../../examples/reference/kubernetes/production/apps/forgejo/image-automation.yaml) follows a public image by version. This one follows a private image by build time:

```yaml
apiVersion: image.toolkit.fluxcd.io/v1
kind: ImageRepository
metadata:
  name: my-app
  namespace: my-app
spec:
  image: registry.example.com/my-app
  interval: 15m
  secretRef:
    name: registry-pull
  accessFrom:
    namespaceSelectors:
      - matchLabels:
          kubernetes.io/metadata.name: flux-system
---
apiVersion: image.toolkit.fluxcd.io/v1
kind: ImagePolicy
metadata:
  name: my-app
  namespace: flux-system
spec:
  imageRepositoryRef:
    name: my-app
    namespace: my-app
  filterTags:
    pattern: "^main-[a-f0-9]{7}-(?P<ts>[0-9]+)$"
    extract: "$ts"
  policy:
    numerical:
      order: asc
```

- `secretRef` is the pull Secret of a private registry; leave it out for a public image.
- The policy lives in `flux-system`, where the automation reads it, so the ImageRepository lets that namespace use it with `accessFrom`.
- This policy takes tags like `main-1a2b3c4-1790000000`, a branch, a commit and a build time, and picks the highest time. Build your tags so that a rule can order them: a commit hash alone can't be ordered. Or use semantic version tags (`1.4.2`) and a `semver` policy with a range, as the Forgejo example does.

Then mark the line the automation may change. For plain manifests, in the app's `kustomization.yaml`:

```yaml
images:
  - name: registry.example.com/my-app
    newTag: main-1a2b3c4-1790000000 # {"$imagepolicy": "flux-system:my-app:tag"}
```

For a chart, in a patch of its `HelmRelease` that sets the value holding the tag, as the reference project's [`forgejo/image-patch.yaml`](../../examples/reference/kubernetes/production/apps/forgejo/image-patch.yaml) does.

## 4. Push and check

Commit and push. Once the cluster's `infra-configs` layer is Ready:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl get imagerepository,imagepolicy -A
flux get sources git autark8s-img-update-automation
flux get image update autark8s-img-update-automation
```

Every object is Ready, and after a new build a commit by "Flux image automation" changes the marked line.

## What to know

- **Two clusters, one branch:** each cluster's automation pushes to the same branch. When two push at once, one is rejected and lands at its next run.
- **`infra-configs` waits for it:** the automation is in that layer, which the `apps` layer depends on. A wrong App key or a missing Secret holds `apps` back until it is fixed.
- **Pull the automation's commits before you push:** they land on the branch while you work.
- **Network policy:** nothing to add. Flux's own policies for `flux-system` let its controllers reach the registry and GitHub ([network-policies.md](../../design/networking/network-policies.md)).
- **When it doesn't deploy:** [Image automation doesn't deploy a new image](../troubleshooting/image-automation.md).
