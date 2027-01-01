# Findings

## The answer

**Yes.** Flux's image automation pushes over SSH, with a write deploy key and verified host keys, to a Git host that is not GitHub, on an autark8s cluster as `main` ships it. No network policy was added.

## The run

- **When and where:** 2027-01-01, on the test rig, with the installed dev platform (`autark8s-dev` 0.3.2-1). No GitHub in the cluster's path: the repository was on the namespace's Git service.
- **Cluster:** `tests/e2e/run cluster --keep` at `7a98f3c4`, every step passed. Its stand-in: the platform's `kubernetes/` from the checkout, by digest, with no signature check.
- **Flux:** 2.10.2; source-controller v1.10.3, image-automation-controller v1.3.1.
- **Release:** `git diff v0.2.6 7a98f3c4` is empty for `kubernetes/configs/image-automation`, `kubernetes/cluster` and `cli/internal/component/image_automation.go`.

## The workaround works as it stands

For a project whose `repo.url` is `ssh://`:

1. `autark8s cluster component add <cluster> infra:image-automation`.
2. `autark8s secret new --k8s-secret flux-system/flux-image-automation kubernetes/<cluster>/configs/flux-image-automation.sops.yaml identity identity.pub known_hosts`, filled with a new key pair and the host's `known_hosts` lines.
3. In `kubernetes/<cluster>/configs/kustomization.yaml`:

   ```yaml
   patches:
     - target:
         kind: GitRepository
         name: autark8s-img-update-automation
       patch: |
         - op: remove
           path: /spec/provider
         - op: replace
           path: /spec/url
           value: ${REPO_SYNC_URL}
   ```

4. Register the public key with write access, then push.

- `autark8s check` passed with the patch.
- The live `GitRepository` had the SSH URL, no provider and the Secret `flux-image-automation`.
- What an adopter would trip on:
  - `component add` asks for the three GitHub App keys, and writes the comment "The GitHub App Flux pushes as." Both are to be ignored.
  - `autark8s repo host-keys` does not renew this Secret's `known_hosts`.
  - The patch replaces the URL, so `IMAGE_AUTOMATION_REPO_URL` has no effect on this cluster.

## What was shown

| What                           | Result                                                                                                                               |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------ |
| Read and write are separate    | `flux-system` read with a key registered `read`; the push source used a second key registered `write`                                |
| A new tag is committed         | `demo:1.0.1` pushed at 01:41:00; commit by `Flux image automation` at 01:41:36, `small: update images [skip ci]`, one line changed   |
| The cluster deploys it         | the Deployment had 1.0.1 153 s after the image push, with no manual reconcile                                                        |
| A wrong host key               | push source and automation both not Ready: `ssh: handshake failed: knownhosts: key mismatch`; the next tag, 1.0.2, was not committed |
| Flux's network policy and ours | `flux-system`'s `allow-egress` allows all egress; the push to port 2222 and the scan of the private registry needed nothing added    |

For the wrong host key, the push source was reconciled by hand after the Secret was applied.

## A write key that is not registered

- **Push source:** not Ready, `unable to clone … you are not authorized to do this`. The automation says the same. The wording is the dev platform's Git service's; another host's differs.
- **`infra-configs`:** `Unknown` for 10 minutes, then not Ready: `health check failed … [ImageUpdateAutomation/… 'InProgress', GitRepository/… 'InProgress']`. The message names the two objects, not the cause.
- **`apps`:** `dependency 'flux-system/infra-configs' is not ready`. A `ConfigMap` pushed in the same commit was not applied.
- **`flux-system`:** stayed Ready, so the fix can be pushed.
- **Recovery:** once the key was registered, everything was Ready and the held change applied 152 s later, untouched.

## A write key registered as read-only

- **Push source:** **Ready**, since it can read.
- **Automation:** not Ready, `failed to push to remote: … you are not authorized to do this`. Nothing is tried until there is a tag to commit or another commit to read.
- **`apps`:** held back, as above.
- **Recovery:** slow. The waiting tag was committed about 9½ minutes after write access was given, and deployed about 11 minutes after. The automation had backed off. A `flux reconcile` to shorten it was not tried.

The sentence "Nothing is tried until there is a tag to commit" is an inference from where the error appears; only the case with a waiting tag was run.

## For the plan

- **Say "with write access",** in the command's output and the troubleshooting page: a read-only key looks healthy at the source.
- **`IMAGE_AUTOMATION_REPO_URL` is read by every cluster.** An HTTPS value set for an App cluster must not reach an SSH cluster's source. Read from the manifest and the docs, not run.
- **`REPO_URL` drops the SSH port.** It was `https://<host>/small.git` for `ssh://git@<host>:2222/small.git`. The SSH folder takes `REPO_SYNC_URL`.
- **A project that reads over HTTPS** has no SSH URL in `REPO_SYNC_URL`. Not run.
- **The capability page's network bullet** names the registry and GitHub; the policy allows all egress.

## The push Secret's host keys

Today `repo.known_hosts` reaches the cluster's `flux-system` Secret through `autark8s cluster bootstrap <cluster> --only flux`. The push Secret is in git, encrypted, and nothing renews it. Read, not built.

| Option                                                                                              | For                                                                    | Against                                                                                               |
| --------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| **A. `repo host-keys` and `repo set` also rewrite `known_hosts` in each SSH cluster's push Secret** | Same steps as today: commit, push, bootstrap. The demo keeps its shape | The commands need a key that decrypts the Secret, and so does `--check`                               |
| B. The bootstrap writes the whole push Secret, as it writes `flux-system`                           | One way for host keys to reach a cluster; nothing to keep in step      | An extra `bootstrap --only flux` between `component add` and the first deploy, which changes the demo |
| C. A generated plain-text patch adds `known_hosts` to the encrypted Secret                          | No key needed to renew                                                 | Not tried whether Flux's SOPS integrity check accepts a patched Secret                                |
| D. By hand, with a line in the troubleshooting page                                                 | Nothing to build                                                       | Goes stale, which the outline rules out                                                               |

**Pick: A.** It keeps the demo moment and adds no step. B wins if `--check` must work without a decryption key, as in CI.

## Not checked

- A real Git host (GitLab, Gitea, Forgejo, a plain server): only the dev platform's Git service.
- Key types other than Ed25519, and a push Secret without `identity.pub`.
- A protected branch, and two clusters pushing to one branch.
- `autark8s update` on a project that holds the patch.
- The GitHub App path.
