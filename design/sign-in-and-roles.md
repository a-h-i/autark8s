# Sign-in and roles

How people sign in to the clusters, to Grafana and to Radar, and what they may do there.

## 1. The rules

| Rule                                                                                                                                                             | Enforced by                                                                                                                                                                                                                                                  |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `talos/oidc.yaml` has only known keys, and values the API server accepts                                                                                         | The `oidc-schema` check                                                                                                                                                                                                                                      |
| Grafana, Radar and OpenBao use the same issuer, claims and prefix as the API servers                                                                             | The `operator-oidc-vars` check, which compares `kubernetes/settings/operator-oidc-vars.yaml` with `talos/oidc.yaml` (comparing `issuer_url` once `talos/oidc.yaml` names one, and `OIDC_HOST` and `OIDC_HOST_PORT` (443 when absent) with `OIDC_ISSUER_URL`) |
| A token with no group, no `username_claim`, a missing required claim, or a user name or group that starts with `system:` once the prefix is in front, is refused | Each API server, from the config the `talos-config` module renders                                                                                                                                                                                           |
| Someone whose group no binding names can do nothing                                                                                                              | Kubernetes RBAC: nothing is granted by default                                                                                                                                                                                                               |

## 2. The convention: one provider, one set of roles, a client per app

- **One identity provider for everyone who operates the platform,** your organisation's own: `kubectl`, Grafana, Radar and OpenBao. Apps you add for other people can use it too, or one of their own.
  - Joining and leaving happen in one place. Removing someone there removes them everywhere, when their token or session expires.
  - Nothing in the repo names a person, and no app keeps its own passwords.
  - Apps with their own user lists drift: someone who left keeps an account somewhere, and nobody can say who has access to what.
- **One set of role names,** such as `admin` and `developer`, sent in one claim. Each app maps the roles it knows to its own permissions, in git: the clusters in RBAC bindings, Grafana in its settings. A role an app doesn't map gives nothing there.
- **A client per app at the provider,** not one client shared by all.
  - A token is issued for one client. With separate clients, a token an app holds for someone is worth nothing anywhere else: Grafana's can't be used at an API server.
  - Roles are assigned per client, which is how one person gets Grafana but not `kubectl`: a role on Grafana's client, and none on the clusters'.
  - A shared client is simpler to set up, and costs that wall: whoever breaks into one app can act as its users in every other.
- **What a role may do is each cluster's choice.** A role can write in one cluster and only read in another.
- **Each cluster checks a person's token itself.** No proxy in front holds a credential for every cluster: that would be one target with access to everything, and the clusters would no longer see who the person is.
- **Admins don't depend on the provider.** An admin's own key reaches every cluster ([§4](#4-admins)), so the clusters can be run and repaired while the provider is down or not yet set.
  - OpenBao is the exception: its admins sign in only through the provider, since it keeps no root token and no recovery keys ([openbao.md](openbao.md#4-admins)).

## 3. Signing in to a cluster

- **Every API server trusts the provider in `talos/oidc.yaml`,** which the `talos-config` module renders into every control plane. No cluster opts in or out. Left empty, as shipped, no API server accepts a token.
  - A person's name and groups come from the token's claims, each with the `prefix` in front, such as `oidc:developer`. The prefix keeps them apart from the cluster's own names, and whatever the prefix, an API server refuses a name or a group that starts with `system:`.
  - `required_claims` narrows who is let in, such as to one directory.
- **RBAC binds groups, never people.**
  - The defaults for every cluster are in `kubernetes/configs/oidc-rbac/`: the group `admin` gets `cluster-admin`, and `developer` gets `view`, cluster-wide, each named with the prefix in front (`oidc:admin` as shipped; `OIDC_PREFIX` in the settings). `view` reads workloads but not Secrets, which makes it a safe floor.
  - A cluster's overlay patches or removes a default by its name (`oidc-admin`, `oidc-developer`), and binds further groups.
  - Kubernetes' `edit` and `admin` read Flux's objects and don't write them, on every cluster. Flux applies what its objects name as cluster-admin, so writing one in a single namespace would give the whole cluster. Upstream's roles add that right to both; the patches in `kubernetes/cluster/flux-system/` take it out and leave what `view` sees. Flux's multitenant mode leaves those roles as they are. It would hold Kustomizations and HelmReleases to an account of their own namespace, and is off because the platform's objects read sources across namespaces. ResourceSets would need `multitenancy` in the operator's chart as well. [Giving a team one namespace](../docs/project/kubernetes.md#giving-a-team-one-namespace) has how to bind a team, and ways that still lead out of its namespace.
- **`kubectl`:** `autark8s cluster kubeconfig <cluster> --oidc` writes a kubeconfig that holds no secret. `kubectl` then signs in through the browser with kubelogin, using PKCE and no client secret.
  - Each cluster's CA certificate is in the repo in plain text (`talos/<cluster>/kubernetes-ca.crt`), so someone with a role but no age key can still verify the API server. The certificate is public; only its key is secret.
  - Tokens are kept in the OS keyring. kubelogin's default is a plain file holding the token, which is a credential until it expires.
- **Nobody holds a long-lived credential.** Access ends when the token expires.
- **Internal services** such as a database are reached with `kubectl port-forward`: the same sign-in and audit log as `kubectl`, and nothing more to run or secure. RBAC grants `pods/portforward` per namespace; what someone may do inside is the service's own users and permissions.

## 4. Admins

- **An admin is someone whose age key is in `.sops.yaml`** ([secrets.md](secrets.md)). `autark8s cluster kubeconfig <cluster>`, without `--oidc`, mints a kubeconfig with the admin role from the cluster's secrets, valid 12 hours. Talos's default is a year, and a certificate can't be revoked, so a short life is the only way to end one. `autark8s cluster talosconfig <cluster>` does the same for the Talos API.
- Neither involves the provider, and neither leaves a credential behind: both are written to tmpfs (or a RAM disk on macOS) and expire.

## 5. Grafana

- **Sign-in is the provider's, through Grafana's own client.** There is no password login and no built-in admin: a login form on a public name is a second way in that nobody needs, and Grafana is set up from git, so its host admin is rarely wanted. A cluster opts in to a local admin with `grafana-local-admin.yaml`, for example before the provider works.
- **The role comes from the groups:** `admin` is Admin, `developer` is Viewer, and anyone else is refused. The mapping is one line in `kubernetes/apps/lgtm/grafana/settings.yaml`.

## 6. Radar

Radar shows a cluster's workloads, events and logs to everyone who holds a group on that cluster. There is one per cluster that lists it.

- **Radar has no roles of its own.** It impersonates the person as the API server names them, with the same claims and prefix, so the cluster's RBAC decides what they see and may do. Each request is the person's own in the audit log.
  - Radar can put a prefix on a role but can't rename or filter one, so every role on Radar's client reaches the cluster as it is. Its client therefore uses the same role names as the clusters', and whoever holds `admin` there is cluster-admin through Radar, whatever the clusters' own client says.
  - Radar still gets a client of its own, as its documentation advises: the clusters' client stays one with no secret, and no API server accepts a token issued for Radar.
- **Its service account is privileged:** it may impersonate anyone, and it caches every Secret. So it runs alone in the `radar` namespace, reachable only through the Gateway.
- **A session ends after an hour without use.** Radar keeps the groups it read at sign-in for as long as the session lives, so a group removed at the provider ends access only after an hour idle, or when the pod restarts, which signs everyone out.
- **The traffic map is on, and shows every namespace's flows to everyone who can sign in:** Hubble's flows aren't filtered by the person's RBAC. That is wanted: who talks to whom isn't treated as a secret between the people of one cluster.
- **Off:** Helm actions, since Flux owns every release; the MCP endpoint, and anything that reports outside.

## 7. Samples

All of these are placeholders until you set them. [Observability](../docs/capabilities/observability.md#3-sign-in) walks through `operator-oidc-vars.yaml`, Grafana and Radar, [Talos](../docs/project/talos.md#oidcyaml-sign-in-to-the-api-servers) covers `talos/oidc.yaml`, and [OpenBao](openbao.md#2-unseal) lists `openbao-oidc.sops.yaml` ([§4](openbao.md#4-admins) covers its role and callbacks).

- **The provider,** in two files the `operator-oidc-vars` check holds equal: `talos/oidc.yaml` for the API servers ([docs/project/talos.md](../docs/project/talos.md#oidcyaml-sign-in-to-the-api-servers) lists its keys), and `kubernetes/settings/operator-oidc-vars.yaml` for Grafana, Radar and OpenBao.
  - To give Grafana or Radar a provider of their own, change the second file and drop the comparison from the check. Radar's prefix must stay the API servers': it acts on the cluster under the names it builds with it.
- **Each app's client ID:** in `kubernetes/settings/operator-oidc-vars.yaml` (`GRAFANA_OIDC_CLIENT_ID`, `RADAR_OIDC_CLIENT_ID` and `OPENBAO_OIDC_CLIENT_ID`), which `kubernetes/apps/lgtm/grafana/settings.yaml` and `kubernetes/apps/radar/oidc-values.yaml` reference as variables.
- **The role names** `admin` and `developer`: in the bindings under `oidc-rbac/`, and in Grafana's mapping.
- **The client secrets** of Grafana, Radar and OpenBao: one encrypted Secret each, beside the app or controller in the cluster's folder.

### Example: Microsoft Entra ID

App roles on a registration are sent in the `roles` claim, which is the default `groups_claim`. `required_claims` lets in only your own directory's users:

```yaml
issuer_url: https://login.microsoftonline.com/00000000-0000-0000-0000-000000000000/v2.0
client_id: 11111111-1111-1111-1111-111111111111
required_claims:
  tid: 00000000-0000-0000-0000-000000000000
```

### A provider that names people by email

It needs the verified flag too, or the API server refuses the config:

```yaml
username_claim: email
required_claims:
  email_verified: true
```
