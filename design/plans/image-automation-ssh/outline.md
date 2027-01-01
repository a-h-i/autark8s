# Outline

Status: approved 2027-01-01

- **Why:** automatic deploys need a GitHub App today, even for a project hosted elsewhere, and even to add `app:forgejo`, which needs `infra:image-automation`.
- **What changes:** anyone whose Git host accepts a write deploy key gets automatic deploys by registering one public key. Nobody needs a GitHub App.
- **The GitHub App method stays fully supported** (the owner's rule): existing automations must not break, and existing projects change no file.
- **How we'll know:** the demo passes live before the build merges. After the release, we look for a real project not on GitHub that uses it.
- **Demo moment:** on the dev platform, no GitHub involved, `autark8s cluster component add <cluster> infra:image-automation` prints a public key. It is registered with write access. A new image is pushed. Flux commits the tag and deploys it.
- **First version:** the command generates and encrypts the key. SSH is the main path in the docs, the App the documented alternative.
- **Not doing:** HTTPS tokens, registering the key at the Git host, moving existing projects off the App, changing what Forgejo requires.
- **Costly choices:**
  1. The cluster's own file list says how it pushes: `configs/image-automation` stays the App version and SSH gets a folder of its own, because `image-automation-vars` is read by every cluster and two clusters may differ.
  2. A separate write key per cluster, so the cluster's own source stays read-only.
- **For the plan to solve:** an unregistered key holds back `apps`, so the command must say to register it before pushing. The push Secret's host keys must not go stale. How a person chooses the App on a new cluster.
- **When:** the build waits until after v0.3.
