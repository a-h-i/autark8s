# Dashboards

A project's `dashboards/` folder holds the platform dashboards for its pinned release and any dashboards the project owns. Grafana syncs this folder from the project repository, so it does not need access to the autark8s repository.

## Files and updates

`autark8s init` writes the dashboards embedded in its release under the platform paths, including `dashboards/ci/`, `dashboards/clusters/` and `dashboards/hosts/`. A development build uses the dashboard tree from the checkout it was built from. Both include the folder metadata that keeps Grafana's visible folder names aligned with the tree.

Keep project dashboards under `dashboards/project/`. `autark8s update` only adds or merges known platform dashboard paths. It leaves an existing dashboard in place when adding files, merges platform changes into edited dashboards where possible, and stops with conflict markers when it cannot combine the edits. Resolve the conflict and continue the update.

An init made with `--tools` must use the same release as the CLI. If the pins differ, run the CLI for the release you want to initialize.

## Connect Grafana

Choose the Git provider used by the project repository. The connection is stored in Grafana's database, so configure it again after losing that database.

<!-- tabs -->

**GitHub** (default)

Create or reuse a GitHub App for Grafana Git Sync. Give it Contents read/write, Pull requests read/write, Administration read and Metadata read permissions, and install it only on the project repository. Keep it off the `main` branch ruleset bypass list. Disable webhooks; Grafana polls the repository.

1. In Grafana, signed in as an admin, open **Administration → Provisioning → Git Sync**, connect the app with its ID, installation ID and private key, and stop at the repository step. The wizard enables webhooks, so finish the setup using the provisioning API.
2. Create a temporary Admin service account and a token that expires in a day. Get the Git Sync connection name:

   ```sh
   export GRAFANA_TOKEN=<the token>
   G=https://grafana.observability.<DNS_DOMAIN>
   curl -s -H "Authorization: Bearer $GRAFANA_TOKEN" "$G/apis/provisioning.grafana.app/v0alpha1/namespaces/default/connections" \
     | jq '.items[] | {name: .metadata.name, title: .spec.title, webhook: .spec.webhook}'
   ```

3. Save the repository resource below as `repository.yaml`, replacing the project URL, branch and connection name, then create it:

   ```yaml
   apiVersion: provisioning.grafana.app/v0alpha1
   kind: Repository
   metadata:
     name: project-dashboards
     namespace: default
   spec:
     title: Dashboards
     type: github
     github:
       url: <project repository URL>
       branch: main
       path: dashboards/
     connection:
       name: <connection name>
     sync:
       enabled: true
       intervalSeconds: 60
       target: folder
     workflows:
       - branch
     webhook:
       disabled: true
   ```

   ```sh
   yq -o json . repository.yaml | curl -s -X POST -H "Authorization: Bearer $GRAFANA_TOKEN" -H 'Content-Type: application/json' \
     --data-binary @- "$G/apis/provisioning.grafana.app/v0alpha1/namespaces/default/repositories"
   ```

4. Delete the temporary service account.

A dashboard saved in Grafana opens a pull request through the GitHub App. Review and merge it as usual.

**Pure Git**

Pure Git supports Git hosts that provide Git over HTTPS with Smart HTTP protocol v2. Create a repository access token with read and write access. In Grafana, choose **Pure Git**, provide the HTTPS clone URL, username and token, then select the project branch and `dashboards/` as the sync path. Configure a branch workflow so Grafana pushes UI edits to a branch.

The project must allow Grafana egress to the Git host on TCP port 443. Enable Pure Git in the project's Grafana HelmRelease patch and add a project-owned Cilium network policy for that host. The reference project enables `git|github` and permits `git.example.com` in `kubernetes/observability/apps/lgtm/`.

Pure Git pushes a branch but cannot open a pull request or merge request through the host's API. Open the PR or MR on the Git host and review it there. Confirm that the host supports Smart HTTP protocol v2 before using this setup. These Pure Git steps have not yet been run against the example host.

<!-- /tabs -->

Grafana creates a `Dashboards` folder with subfolders matching the dashboard tree. Keep `dashboards/project/` separate from the platform folders. For details on providers and their features, see [Grafana's compatible providers](https://grafana.com/docs/grafana/latest/as-code/git-sync/usage-limits/).
