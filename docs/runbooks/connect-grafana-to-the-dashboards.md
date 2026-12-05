# Connect Grafana to the dashboards

- **The goal:** Grafana shows every dashboard under `dashboards/` on `main`, and a dashboard saved in Grafana's UI comes back as a pull request.
- **Triggered by:** a new observability cluster, or a Grafana that lost its volume (the connection lives in Grafana's database).

Grafana reads the repository with a GitHub App: the wizard stores the App ID, the installation ID and the private key in Grafana's database, and Grafana polls the repository every 60 seconds, so it needs no webhook and no inbound route. A fork changes the organisation and repository in step 1 and in the `url` of step 2.4, and the Grafana address in step 2.3.

## 1. The GitHub App (person)

Once, not again after a lost volume: reuse the app, and make a new private key only if the old one is gone.

1. In your GitHub organisation's or account's settings, create a GitHub App named `grafana-git-sync`:
   - Homepage URL: Grafana's URL. Webhook: untick **Active**.
   - Repository permissions: **Contents** read and write, **Pull requests** read and write, **Administration** read, **Metadata** read. Nothing else, and no webhook permission: the connection polls.
   - Where it can be installed: **Only on this account**.
2. Install it on the repository `a-h-i/autark8s` only (your fork's, in a fork).
3. Keep it off the bypass list of the ruleset `main`: its changes reach `main` only as reviewed pull requests.
4. Note the **App ID**, and the **installation ID** (the number at the end of the installation's settings URL). Generate a **private key**: the `.pem` downloads once. Keep it in your password manager, never in the repo.

## 2. The connection (person)

Grafana's Git Sync wizard sends the repository with webhooks on before it shows the setting, and Grafana rejects that against a connection with webhooks off. So the connection is made in the wizard and the repository through Grafana's API.

1. In Grafana, signed in as a member of the group `admin`: **Administration**, **Provisioning**, **Git Sync**, connect with a GitHub App, **Connect to a new app**, with the App ID, the installation ID and the private key from step 1, and webhooks off. Stop at the repository step: the wizard can't finish.
2. A token for the API: **Administration**, **Users and access**, **Service accounts**, a service account `git-sync-setup` with role Admin, and a token that expires in a day.
3. The connection's name, which the wizard may show only by its title:

   ```
   export GRAFANA_TOKEN=<the token>
   G=https://grafana.observability.<DNS_DOMAIN>
   curl -s -H "Authorization: Bearer $GRAFANA_TOKEN" $G/apis/provisioning.grafana.app/v0alpha1/namespaces/default/connections \
     | jq '.items[] | {name: .metadata.name, title: .spec.title, webhook: .spec.webhook}'
   ```

4. The repository, with that name in place of `<connection>`:

   ```
   cat > repository.yaml <<'YAML'
   apiVersion: provisioning.grafana.app/v0alpha1
   kind: Repository
   metadata:
     name: autark8s-dashboards
     namespace: default
   spec:
     title: Dashboards
     type: github
     github:
       url: https://github.com/a-h-i/autark8s
       branch: main
       path: dashboards/
     connection:
       name: <connection>
     sync:
       enabled: true
       intervalSeconds: 60
       target: folder
     workflows:
       - branch
     webhook:
       disabled: true
   YAML
   yq -o json . repository.yaml | curl -s -X POST -H "Authorization: Bearer $GRAFANA_TOKEN" -H 'Content-Type: application/json' \
     --data-binary @- $G/apis/provisioning.grafana.app/v0alpha1/namespaces/default/repositories
   ```

5. Delete the service account `git-sync-setup`.

Expect: under **Provisioning**, the repository syncs, and the folder `Dashboards` holds a subfolder per folder under `dashboards/`, with every dashboard in it.

If the sync fails to reach GitHub, look for drops from the Grafana pod in Hubble: its egress allows `github.com` and `api.github.com` only.

## 3. Prove the round trip

1. Open any synced dashboard, change its title, and save it. Expect a pull request on `a-h-i/autark8s`, opened by the app, that changes only that file.
2. Close the pull request without merging and delete its branch. Expect the dashboard back as it is on `main` after the next sync.
