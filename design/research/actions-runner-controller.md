# Actions Runner Controller

Facts about ARC's runner scale set mode (`actions.github.com` resources, gha-runner-scale-set v0.15.1), gathered on 2026-11-09; the legacy `actions.summerwind.net` mode is not covered.

## Release and compatibility

- **Current stable:** `gha-runner-scale-set-0.15.1`, published 2026-10-23. It releases the controller image and both charts at 0.15.1. The previous release, 0.15.0, was published 2026-10-01. V: https://github.com/actions/actions-runner-controller/releases/tag/gha-runner-scale-set-0.15.1 and https://github.com/actions/actions-runner-controller/releases/tag/gha-runner-scale-set-0.15.0
- **Runner version:** 0.15.1 updates the runner to v2.338.1. V: same release page
- **Experimental charts:** the release also publishes `gha-runner-scale-set-controller-experimental` and `gha-runner-scale-set-experimental`. They "are not supported for production workloads and may be modified or republished without notice". V: same release page
- **Kubernetes versions:** **not found.** Neither the GitHub Docs pages nor the repo state a supported range.
  - The controller is built against `k8s.io/api` and `k8s.io/client-go` v0.37.1, and controller-runtime v0.25.2. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/go.mod#L37-L41
  - So it knows Kubernetes 1.37's types. I: from go.mod.
- **Controller and scale set versions must share major.minor:** the controller compares each AutoscalingRunnerSet's `app.kubernetes.io/version` label (the scale set chart's `appVersion`) with its own version. If major or minor differ, it deletes the AutoscalingRunnerSet. Patch versions may differ. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/autoscalingrunnerset_controller.go#L121-L137, https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/apis/actions.github.com/v1alpha1/version.go#L5-L19 and https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L37-L47
- **Runner software updates:** "If you do not perform a software update within 30 days, the GitHub Actions service will not queue jobs to your runner." A critical security update also blocks queuing until the runner is updated. V: https://docs.github.com/en/actions/tutorials/use-actions-runner-controller/troubleshoot

## Charts and CRDs

- **Chart locations:** both charts are OCI artifacts on ghcr.io, version `0.15.1`:
  - `oci://ghcr.io/actions/actions-runner-controller-charts/gha-runner-scale-set-controller`, manifest digest `sha256:c2497a6dedaaa723322abfe9ea2f5a81b9b8fbb90b38e45d7835b6c7629a3aae`;
  - `oci://ghcr.io/actions/actions-runner-controller-charts/gha-runner-scale-set`, manifest digest `sha256:2ae7e43db61047aa3c4182e73c8f58ace35e796fa07d41b64fb3c39e81e1f365`.
  - Both pull anonymously. V: read from ghcr.io's registry API on 2026-11-09, and https://docs.github.com/en/actions/tutorials/use-actions-runner-controller/get-started
- **No signatures:** neither chart repository has cosign `.sig` or `.att` tags. V: ghcr.io tag list, read on 2026-11-09
- **CRDs:** the controller chart carries four CRDs in its `crds/` folder: `autoscalingrunnersets`, `autoscalinglisteners`, `ephemeralrunnersets` and `ephemeralrunners`, all `actions.github.com/v1alpha1`. The scale set chart has none. V (code): https://github.com/actions/actions-runner-controller/tree/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/crds
- **CRD sizes:** the files are 0.6 to 1.3 MB each; `autoscalingrunnersets` is about 1.26 MB, because each embeds a full pod spec. V (code): same folder
- **Upgrades, in GitHub's docs, exactly:** "Because there is no support for upgrading or deleting CRDs with Helm, it is not possible to use Helm to upgrade ARC. ... To upgrade ARC to a newer version, you must complete the following steps.
  1. Uninstall all installations of `gha-runner-scale-set`.
  2. Wait for resources cleanup.
  3. Uninstall ARC.
  4. If there is a change in CRDs from the version you currently have installed, to the upgraded version, remove all CRDs associated with `actions.github.com` API group.
  5. Reinstall ARC again."
  - V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#upgrading-arc
- **0.15.0 to 0.15.1:** the changelog says the upgrade "does not require updating the installed CRDs". The CRD changes only bump a controller-gen annotation and tighten validation of embedded Pod `evictionResponders`. "No CRD replacement or ARC resource recreation is required." V: https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/docs/gha-runner-scale-set-controller/README.md#L52-L54
- **In-place upgrades:** 0.15.0 lists "Upgrade resources in-place, causing 1-1 mapping between autoscaling runner set and ephemeral runner set" (#4516). V: same file, 0.15.0 changelog
- **Flux and `crds/`:** a HelmRelease's `install.crds` and `upgrade.crds` take `Skip`, `Create` (the default) or `CreateReplace`. `CreateReplace` creates and replaces CRDs, but doesn't delete CRDs that left the chart. V: https://github.com/fluxcd/helm-controller/blob/v1.6.5/docs/spec/v2/helmreleases.md#controlling-the-lifecycle-of-custom-resource-definitions (helm-controller v1.6.5 ships with Flux v2.9.6)
- **Charts from `master`:** GitHub recommends release charts; "The `master` branch is highly unstable". V: https://docs.github.com/en/actions/tutorials/use-actions-runner-controller/troubleshoot

## Controller

- **Namespace:** the docs install the controller in `arc-systems` and runners in `arc-runners`. "As a security best practice, create your runner pods in a different namespace than the namespace containing your operator pods." V: https://docs.github.com/en/actions/tutorials/use-actions-runner-controller/get-started
- **One controller, many scale sets:** "A single installation of Actions Runner Controller allows you to configure one or more runner scale sets." By default the controller watches all namespaces; `flags.watchSingleNamespace` restricts it to one. V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#using-arc-across-organizations and V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/values.yaml#L115-L117
- **Listener pods run in the controller's namespace,** not the runners'. The controller creates each AutoscalingListener in its own namespace (`CONTROLLER_MANAGER_POD_NAMESPACE`). V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/autoscalingrunnerset_controller.go#L365-L370 and the docs' `kubectl logs -n <CONTROLLER_NAMESPACE>` for the listener, https://docs.github.com/en/actions/tutorials/use-actions-runner-controller/troubleshoot
- **Controller RBAC, cluster-wide mode:**
  - A ClusterRole with full access to the four `actions.github.com` resources, their `status` and `finalizers`.
  - `list` and `watch` on pods, service accounts, roles and role bindings.
  - V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/templates/manager_cluster_role.yaml
- **Listener RBAC:** a Role in the controller's namespace, always created: pods (`create`, `delete`, `get`, `patch`), `pods/status` (`get`), secrets and service accounts (`create`, `delete`, `get`, `patch`, `update`). V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/templates/manager_listener_role.yaml
- **Per scale set RBAC:** the scale set chart creates a Role and RoleBinding (`<name>-gha-rs-manager`) in the runner namespace for the controller's service account: pods, `pods/status`, secrets, service accounts, role bindings and more. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/manager_role.yaml
- **Runner pods get a service account with no permissions** (`<name>-gha-rs-no-permission`) unless `template.spec.serviceAccountName` is set, outside Kubernetes mode. V: https://docs.github.com/en/actions/concepts/runners/actions-runner-controller#resources-deployed-by-gha-runner-scale-set
- **Defaults worth knowing:**
  - `replicaCount: 1`; leader election turns on when it's above 1.
  - `flags.logLevel` defaults to `debug`, `logFormat` to `text`.
  - Reconcile concurrency: 2 for each controller, 4 for EphemeralRunners.
  - `resources: {}`.
  - V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/values.yaml#L6-L9 and https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/values.yaml#L107-L129
- **Finished runner pods:** `flags.terminatedRunnerPodGracePeriodSeconds` defaults to 0, which deletes a runner pod as soon as its containers have exited. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/values.yaml#L131-L138
- **GitHub API calls:** each service call has a 10-second deadline and is not retried inside the client. On a rate limit, the controller requeues after `Retry-After`, or 30 seconds. V: https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/docs/gha-runner-scale-set-controller/README.md#L44-L48
- **Logs:** GitHub recommends collecting and keeping logs of the controller, listeners and runners before production use. V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets

## Scale set values

- **`githubConfigUrl`:** the repository, organization or enterprise URL the runners belong to, such as `https://github.com/myorg`. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/values.yaml#L1-L3
- **`githubConfigSecret`:** either a map of credentials, from which the chart creates `<name>-gha-rs-github-secret`, or the name of an existing Secret.
  - An existing Secret must be in the namespace the scale set chart installs into.
  - For a GitHub App its keys are `github_app_id`, `github_app_installation_id` and `github_app_private_key`. The comment says IDs must be strings, and `github_app_id` "can be an app_id or the client_id".
  - For a token, the key is `github_token`.
  - V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/values.yaml#L7-L44, https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/apis/actions.github.com/v1alpha1/appconfig/appconfig.go#L13-L17, and V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/authenticate-to-the-api
- **GitHub recommends a Secret reference** over values in `values.yaml`, "Given the security risk associated with exposing your private key in plain text in a file on disk". V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#using-a-github-app-for-authentication
- **Deleting the Secret first:** 0.15.0 lets an AutoscalingRunnerSet's deletion finish when the GitHub config Secret is already gone (#4688). V: https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/docs/gha-runner-scale-set-controller/README.md, 0.15.0 changelog
- **`runnerScaleSetName`:** defaults to the Helm release name. It names the AutoscalingRunnerSet (underscores become dashes), up to 45 characters. If the spec field is empty, the controller uses the AutoscalingRunnerSet's name. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L13-L15, https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/autoscalingrunnerset.yaml#L8-L15 and https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/autoscalingrunnerset_controller.go#L1018
- **Names are unique per runner group:** "If you want to deploy multiple runner scale sets with the same name, they must belong to different runner groups." V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#configuring-the-runner-scale-set-name
- **`runnerGroup`:** the runner group to register in; it must already exist. V: same page, "Managing access with runner groups"
- **`minRunners` and `maxRunners`:**
  - `minRunners` is the number of idle runners. The target is `minRunners` plus the number of assigned jobs, capped at `maxRunners`.
  - With both unset, ARC scales to the number of assigned jobs and down to 0.
  - With both at 0, ARC creates no runner pods, which drains the queue.
  - `minRunners` can't exceed `maxRunners`; the chart fails to render if it does.
  - V: same page, "Setting the maximum and minimum number of runners", and V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/autoscalingrunnerset.yaml#L142-L160 and https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/cmd/ghalistener/scaler/scaler.go#L339
- **Unset `maxRunners`** becomes `math.MaxInt32` in the listener's config. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/resourcebuilder.go#L145-L147
- **No schedule:** "ARC does not support scheduled maximum and minimum configurations." V: same docs page
- **`controllerServiceAccount`:** without it, the chart finds the controller with a Helm `lookup` of every Deployment in the cluster labelled `app.kubernetes.io/part-of=gha-rs-controller`, and reads its service account from labels. It fails to render if it finds none, or more than one cluster-wide controller. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L718-L830
- **`lookup` and rendering without a cluster:** "When no object is found, an empty value is returned." Helm doesn't contact the API server during `helm template` or a client-side `--dry-run`. V: https://github.com/helm/helm-www/blob/main/versioned_docs/version-3/chart_template_guide/functions_and_pipelines.md (the `lookup` section)
- **So `helm template` of the scale set chart fails** unless `controllerServiceAccount.name` and `.namespace` are set. I: from the two facts above.
- **`scaleSetLabels`:** extra labels registered with the scale set, each under 256 characters. The scale set name is always a label too. GitHub Docs call this value `runnerScaleSetLabels`, but the chart's key is `scaleSetLabels`; it renders `spec.runnerScaleSetLabels`. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/autoscalingrunnerset.yaml#L80-L91 and https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/autoscalingrunnerset_controller.go#L1046-L1068, and V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/use-arc-in-a-workflow
- **Labels are set when the scale set is created:** the controller passes them to `CreateRunnerScaleSet` only when no scale set exists yet. Whether later label changes reach GitHub is **not found**. V (code): same controller lines

## GitHub App

- **Owner:** "Create a GitHub App that is owned by an organization." V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/authenticate-to-the-api
- **Permissions:**
  - Repository permissions: **Administration: Read and write**, "only required when configuring Actions Runner Controller to register at the repository scope. It is not required to register at the organization scope."
  - Repository permissions: **Metadata: Read-only**.
  - Organization permissions: **Self-hosted runners: Read and write**.
  - V: same page
- **Installation:** install the App on the organization, then note the installation ID from `https://github.com/organizations/ORGANIZATION/settings/installations/INSTALLATION_ID`. Also note the App ID and generate a private key (`.pem`). V: same page
- **Enterprise level:** "You cannot authenticate using a GitHub App for runners at the enterprise level." Enterprise scale sets need a personal access token (classic). V: same page
- **Clock drift:** a `401 Unauthorized` getting a GitHub App token can come from NTP drift; "if the environment is more than a few seconds ahead, 401 errors will occur". V: https://docs.github.com/en/actions/tutorials/use-actions-runner-controller/troubleshoot
- **Tokens stay out of runner pods:** the App installation token "is no longer passed to the runner pod for runner registration". Runners register with a just-in-time (JIT) configuration. V: https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/docs/gha-runner-scale-set-controller/README.md#L16-L30

## Runner groups and `runs-on`

- **Default group:** every organization has one default runner group. Runners registered without a group join it. Only the GitHub Team plan can create more organization runner groups. V: https://docs.github.com/en/actions/how-tos/manage-runners/self-hosted-runners/manage-access
- **Repository access:** a group is open to all repositories or a selected list. "By default, only private repositories can access runners in a runner group, but you can override this." V: same page
- **Public repositories:** GitHub recommends self-hosted runners only for private repositories, because forks can run code through pull requests. V: same page
- **`runs-on`:** a job targets a scale set by its name (`runs-on: <scale set name>`), or by its labels as an array. V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/use-arc-in-a-workflow

## Docker-in-Docker mode

- **When it's needed:** "If you are using container jobs and services or container actions, you must set the `containerMode` value to `dind` or `kubernetes`." V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#using-docker-in-docker-or-kubernetes-mode-for-containers
- **What `containerMode.type: dind` renders, on Kubernetes 1.29 and later:**
  - Init container `init-dind-externals`: the runner container's image, running `cp -r /home/runner/externals/. /home/runner/tmpDir/` into the `dind-externals` volume.
  - Init container `dind` with `restartPolicy: Always`, which makes it a native sidecar: image `docker:dind`, args `dockerd --host=unix:///var/run/docker.sock --group=$(DOCKER_GROUP_GID)`, `DOCKER_GROUP_GID=123`, `privileged: true`, and a startup probe running `docker info` every 5 seconds, 24 times.
  - The `dind` container mounts `work` at `/home/runner/_work`, `dind-sock` at `/var/run` and `dind-externals` at `/home/runner/externals`.
  - Container `runner`: gets `DOCKER_HOST=unix:///var/run/docker.sock` and `RUNNER_WAIT_FOR_DOCKER_IN_SECONDS=120` unless already set, and mounts `work` and `dind-sock`.
  - Volumes `work`, `dind-sock` and `dind-externals`, all `emptyDir: {}`. A user volume named `work` replaces the default one.
  - The pod gets `restartPolicy: Never` unless set.
  - Below Kubernetes 1.29, `dind` is a regular container instead.
  - V: same page, "Using Docker-in-Docker mode", and V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L250-L322, https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L365-L452 and https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/autoscalingrunnerset.yaml#L245-L312
- **The chart checks the cluster version** with `.Capabilities.KubeVersion.Minor` to choose between the two layouts. V (code): same template, L265 and L278
- **The `dind` image:** the chart hardcodes `docker:dind`, an unpinned tag. On 2026-11-09 Docker's official image library maps `dind` to 29.9.3 (Alpine 3.24). V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L263-L264, and V: https://github.com/docker-library/official-images/blob/master/library/docker
- **The runner image:** the default is `ghcr.io/actions/actions-runner:latest`, also unpinned. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/values.yaml#L452-L456
- **What the runner image holds:** Docker CLI 29.9.2 and buildx 0.38.1 (v2.338.1 image). Its Dockerfile installs no `docker compose` plugin. User `runner` is UID 1001 and in group `docker`, GID 123. V (code): https://github.com/actions/runner/blob/v2.338.1/images/Dockerfile#L8-L9 and https://github.com/actions/runner/blob/v2.338.1/images/Dockerfile#L57-L72
- **The rendered spec can't be changed in place:** "The values in `template.spec` are automatically injected and cannot be overridden. If you want to customize this setup, you must unset `containerMode.type`, then copy this configuration and apply it directly in your copy of the `values.yaml` file." V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#using-docker-in-docker-mode
- **What the chart does with a user's `dind` container in dind mode:** it drops a container named `dind` from `template.spec.containers`, and appends `template.spec.initContainers` after its own `dind`. So two init containers would share the name `dind`. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L357-L363 and https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/autoscalingrunnerset.yaml#L260-L282
- **The customised spec:** "To customize the spec, comment out or remove `containerMode`, and append the configuration you want in the `template` section." The docs' example is `dind-rootless`, which still runs `privileged`. V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#customizing-container-modes
- **Support scope:** GitHub warns that pod spec and container mode customisation "may be outside the scope of what GitHub Support can assist with". V: same page
- **How the `docker:dind` entrypoint treats ARC's args:** the args start with `dockerd`, so the entrypoint adds no default `--host=tcp://...` or TLS flags. It runs `dockerd` under `docker-init`, with the args as given. V (code): https://github.com/docker-library/docker/blob/3e782bbabff3af541d2699cf62bd25ec12d3feb6/29/dind/dockerd-entrypoint.sh#L102-L146
- **The image declares `VOLUME /var/lib/docker`** and exposes 2375 and 2376. V (code): https://github.com/docker-library/docker/blob/3e782bbabff3af541d2699cf62bd25ec12d3feb6/29/dind/Dockerfile#L100-L101

### dockerd flags and `daemon.json`

- **Two ways to configure dockerd:** flags, or `/etc/docker/daemon.json`, its default config file on Linux (`--config-file` changes it). The file uses the flag names as keys, plural for repeatable flags. V: https://github.com/docker/cli/blob/v29.9.3/docs/reference/dockerd.md (`--config-file`, "Daemon configuration file")
- **No duplicates:** "The Docker daemon fails to start if an option is duplicated between the file and the flags, regardless of their value." V: same page
- **`--registry-mirror` / `registry-mirrors`:** "Preferred registry mirror". Docker's mirror guide: "It's currently not possible to mirror another private registry. Only the central Hub can be mirrored." V: same page, and https://github.com/docker/docs/blob/main/content/manuals/docker-hub/image-library/mirror.md
- **`--insecure-registry` / `insecure-registries`:** takes `host:port` or a CIDR. An insecure registry is one on plain HTTP, or on TLS with a CA the daemon doesn't know. A CA can go in `/etc/docker/certs.d/<host:port>/ca.crt` instead. V: https://github.com/docker/cli/blob/v29.9.3/docs/reference/dockerd.md (insecure registries)
- **Mirrors for other registries, with the containerd image store:** dockerd reads containerd `hosts.toml` files from `/etc/docker/certs.d/<host>/`. `registry-mirrors` only applies to `docker.io`. If a `hosts.toml` already lists more than one host, dockerd doesn't add the legacy mirror or insecure settings. V (code): https://github.com/moby/moby/blob/docker-v29.9.3/daemon/hosts.go#L28-L82 and https://github.com/moby/moby/blob/docker-v29.9.3/daemon/pkg/registry/registry.go#L67-L83
- **The containerd image store** is the default for Docker Engine 29.0 and later on fresh installations. V: https://docs.docker.com/engine/storage/containerd/
- **The host directory for a `host:port`:** dockerd looks a registry up through containerd's `HostDirFromRoot`, which tries `/etc/docker/certs.d/<host>_<port>_`, then `<host>:<port>`, then `_default`. Docker 29.9.3 vendors containerd v2.4.2. V (code): https://github.com/moby/moby/blob/docker-v29.9.3/daemon/hosts.go#L28-L40, https://github.com/containerd/containerd/blob/v2.4.2/core/remotes/docker/config/config_unix.go#L25-L34 and https://github.com/containerd/containerd/blob/v2.4.2/core/remotes/docker/config/hosts.go#L307-L313
- **A `hosts.toml` whose `server` has an `http://` scheme** makes containerd use plain HTTP. Without `capabilities`, the host may pull, resolve and push. Without a `hosts.toml`, a host other than localhost gets HTTPS. V (code): https://github.com/containerd/containerd/blob/v2.4.2/core/remotes/docker/config/hosts.go#L95-L135 and https://github.com/containerd/containerd/blob/v2.4.2/core/remotes/docker/config/hosts.go#L424-L469
- **So a `dind` container, which starts with an empty `/var/lib/docker`,** uses the containerd image store, and the `hosts.toml` route applies to it. I: from the two facts above.
- **Passing flags in ARC:** only through a customised `template.spec` with `containerMode` unset, by adding them to the `dind` container's args, or by mounting a `daemon.json` at `/etc/docker/daemon.json` and `hosts.toml` files under `/etc/docker/certs.d/`. I: from the customisation rule above and the dockerd defaults.
- **MTU:** `--mtu` sets the MTU of the default `bridge` network only (default 1500). `default-network-opts` (or `--default-network-opt`) sets defaults for new networks, such as `"bridge": {"com.docker.network.driver.mtu": "1400"}`; existing networks keep theirs. V: https://github.com/docker/cli/blob/v29.9.3/docs/reference/dockerd.md (`--mtu`, "Default network options")
- **Container jobs use a new network:** the runner creates `github_network_<guid>` for a job's container and services. V (code): https://github.com/actions/runner/blob/v2.338.1/src/Runner.Worker/ContainerOperationProvider.cs#L96
- **So `--mtu` alone doesn't reach job containers or `docker compose` networks;** `default-network-opts` does. I: from the two facts above. An old open issue from the legacy mode reports container jobs without network when the MTU didn't apply: https://github.com/actions/actions-runner-controller/issues/1046

## Resources and storage

- **No requests or limits:** the rendered `runner`, `dind` and `init-dind-externals` containers set no `resources`. A `resources` block on the user's `runner` container is kept. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L250-L292 and L365-L373
- **Resources on `dind`** need the customised spec, since dind mode's `dind` can't be changed. I: from the rendering facts above.
- **Pod-level resources:** a pod's `spec.resources` sets CPU and memory requests and limits for the whole pod. Containers without their own share the pod's. The `PodLevelResources` feature gate is beta and on by default since Kubernetes 1.34. V: https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/#pod-level-resource-specification and https://github.com/kubernetes/website/blob/main/content/en/docs/reference/command-line-tools-reference/feature-gates/PodLevelResources.md
- **They reach the runner pod:**
  - The scale set chart copies every `template.spec` key except `containers`, `initContainers`, `volumes` and `serviceAccountName`. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/autoscalingrunnerset.yaml#L246-L249
  - The pod specs in the AutoscalingRunnerSet, EphemeralRunnerSet and EphemeralRunner CRDs have `resources`. V (code): https://github.com/actions/actions-runner-controller/tree/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/crds
  - The controller copies the EphemeralRunner's whole pod spec into the pod. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/resourcebuilder.go#L902
- **Native sidecars count like app containers:** a pod's effective request or limit is the sum of all app and sidecar containers, or the highest init container, whichever is larger. V: https://kubernetes.io/docs/concepts/workloads/pods/sidecar-containers/#resource-sharing-within-containers
- **`emptyDir` storage:** "default `emptyDir` volumes are stored on whatever medium that backs the node". `sizeLimit` caps one. Data in it is deleted when the pod leaves the node. V: https://kubernetes.io/docs/concepts/storage/volumes/#emptydir
- **The workspace** (`/home/runner/_work`) is an `emptyDir` on the node by default. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/templates/_helpers.tpl#L310-L322
- **`/var/lib/docker` isn't a pod volume in dind mode.** The image's `VOLUME` takes its place: containerd's CRI plugin creates a host directory for each image volume under the container's root directory (`<containerRootDir>/volumes/<id>`), unless `ignore_image_defined_volumes` is set. V (code): https://github.com/containerd/containerd/blob/v2.3.4/internal/cri/server/container_create.go#L306-L312 and https://github.com/containerd/containerd/blob/v2.3.4/internal/cri/server/container_create.go#L515-L560 (Talos v1.14.4 ships containerd 2.3.4)
- **So Docker's images, layers and build data live under containerd's state directory on the node,** and go when the container is removed. Whether the kubelet counts them against `ephemeral-storage` is **not found.** I: from the containerd code above.
- **A `work` or `/var/lib/docker` volume of another kind** (an ephemeral PVC, or an `emptyDir` with `sizeLimit`) needs the customised spec, apart from `work`, which dind mode lets the user replace. I: from the rendering facts above.

## Pod Security

- **Privileged:** "The Docker-in-Docker container requires privileged mode." V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#using-docker-in-docker-mode
- **Rootless:** `docker:dind-rootless` replaces `docker:dind` only "as long as you are aware of the known limitations and run the pods with `--privileged` mode". V: same page
- **Pod Security Standards:** `baseline` disallows `securityContext.privileged` in containers and init containers. So the runner namespace needs `privileged`. V: https://kubernetes.io/docs/concepts/security/pod-security-standards/, and I for the conclusion
- **Pod Security Admission in ARC's docs:** **not found.** No ARC doc or chart mentions Pod Security levels.
- **A rejection fails the runner:** a pod create that Pod Security rejects returns `Forbidden`. The controller retries only quota errors; any other `Forbidden` marks the EphemeralRunner `Failed` (reason `InvalidPod`). V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/ephemeralrunner_controller.go#L405-L440

## Scaling and runner lifecycle

- **The listener:** one pod per scale set. It holds an HTTPS long poll to the Actions service and waits for `Job Available` messages. V: https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/docs/gha-runner-scale-set-controller/README.md#L10-L20
- **Capacity:** the listener asks for messages with `maxRunners` as its capacity, and "acquires the available jobs within its advertised capacity". V (code): https://github.com/actions/scaleset/blob/v0.5.0/listener/listener.go#L155-L165 (ARC 0.15.1 uses `github.com/actions/scaleset` v0.5.0), and V: same README, step 5
- **Jobs above the maximum stay queued at GitHub.** "If GitHub doesn't find an online and idle runner that matches the job's `runs-on` labels and groups, then the job will remain queued until a runner comes online." "If the job remains queued for more than 24 hours, the job will fail." V: https://docs.github.com/en/actions/reference/runners/self-hosted-runners and https://docs.github.com/en/actions/reference/limits
- **GitHub cancels a job that waits 24 hours** for a self-hosted runner. V: https://docs.github.com/en/actions/reference/limits
- **A changed pod template** makes the controller delete idle and pending runners and leave running ones. A runner whose pod can't start stays pending with no time limit seen, and its job stays queued. V (code): `ephemeralrunnerset_controller.go` and `ephemeralrunner_controller.go` at 0.15.1; tried 2026-12-29
- **Acknowledgement:** a message is acknowledged only after it's handled. If handling fails, the listener exits without acknowledging, and the message is delivered again. V (code): https://github.com/actions/scaleset/blob/v0.5.0/listener/listener.go#L100-L123
- **Scale up:** the listener patches the EphemeralRunnerSet's replica count. The EphemeralRunner controller requests a JIT config and creates a pod; the runner registers with it and takes one job. V: same README, steps 6 to 9
- **Warm pool:** `minRunners` keeps that many idle runners on top of the assigned jobs. V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#setting-the-maximum-and-minimum-number-of-runners
- **Ephemeral:** "When the runner completes its job successfully, the EphemeralRunner Controller checks with the Actions Service to see if runner can be deleted. If it can, the Ephemeral RunnerSet deletes the runner." V: same README, step 11
- **Failed pods without a job:** the controller deletes the pod and retries, with backoffs of 0, 5, 10, 20, 40 and 80 seconds. After more than 5 failures it deletes the EphemeralRunner so it can be re-created. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/ephemeralrunner_controller.go#L91-L102 and L364-L376
- **Failed pods with a job:** if the runner container exits non-zero, a failed init container, or the pod fails while a job is assigned, the controller deletes the EphemeralRunner: "Ephemeral runner either has faulty entrypoint or something external killing the runner". V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/ephemeralrunner_controller.go#L450-L557
- **So an evicted or OOM-killed runner pod fails its job,** which isn't retried on another runner. I: from the code above.
- **Exit code 7** marks the runner `Outdated`. V (code): same file, L482-L487
- **A cancelled run:** runner pods terminate before the listener hears of the cancellation, so the listener may briefly create extra runners. V: https://docs.github.com/en/actions/tutorials/use-actions-runner-controller/troubleshoot

## Job containers in dind mode

- **The runner's mounts for a `container:` job:** the work directory (`/home/runner/_work`), externals (read-only), temp, actions and tools directories, plus `_github_home` at `/github/home` and `_github_workflow` at `/github/workflow`. It runs the container with `tail -f /dev/null` as entrypoint. V (code): https://github.com/actions/runner/blob/v2.338.1/src/Runner.Worker/ContainerOperationProvider.cs#L293-L327
- **Temp, actions and tools live under the work directory** (`_temp`, `_actions`, `_tool`). I: from the runner's well-known directories.
- **Why the paths resolve:** the `dind` container mounts the same `work` volume at `/home/runner/_work` and the copied externals at `/home/runner/externals`. Bind mounts the runner asks for exist at the same paths in the daemon's filesystem. I: from the rendered spec above.
- **Bind mounts from inside a job container:** the job container sees the workspace under its own paths (`/__w/...`). The daemon resolves a bind mount source on the `dind` container's filesystem, not the job container's. So `docker compose` run inside a job container needs host-side paths for its bind mounts. I: from the mounts above and how Docker resolves bind mount sources.
- **Paths outside `/home/runner/_work`** in the runner container (`/tmp`, for example) don't exist in the `dind` container. I: from the rendered spec.
- **Known caveats in ARC's docs for container jobs in dind mode:** **not found.**

## Metrics

- **Turned off by default.** The controller chart's `metrics` block turns them on:

  ```yaml
  metrics:
    controllerManagerAddr: ":8080"
    listenerAddr: ":8080"
    listenerEndpoint: "/metrics"
  ```

  Without it, the controller passes empty metrics flags to itself and the listeners. `controllerManagerAddr: "0"` turns off only the controller's metrics. V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#enabling-metrics and V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/values.yaml#L90-L101

- **What scrapes them:** the controller-manager and listener pods serve Prometheus metrics on the configured port and endpoint. The listener container gets a container port named `metrics`. The charts create no Service, ServiceMonitor or PodMonitor. V: same docs page, and V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/resourcebuilder.go#L231-L245 and https://github.com/actions/actions-runner-controller/tree/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set-controller/templates
- **Controller metrics:** `gha_controller_pending_ephemeral_runners`, `gha_controller_running_ephemeral_runners`, `gha_controller_failed_ephemeral_runners`, `gha_controller_running_listeners`. V: same docs page
- **Listener metrics:**
  - Gauges: `gha_assigned_jobs`, `gha_running_jobs`, `gha_registered_runners`, `gha_busy_runners`, `gha_min_runners`, `gha_max_runners`, `gha_desired_runners`, `gha_idle_runners`.
  - Counters: `gha_started_jobs_total`, `gha_completed_jobs_total` (with `job_result`). They reset when the listener pod restarts.
  - Histograms: `gha_job_startup_duration_seconds`, `gha_job_execution_duration_seconds`.
  - V: same docs page
- **Listener labels:** the scale set chart's `listenerMetrics` value picks labels and buckets per metric. `job_workflow_ref`, `job_workflow_name` and `job_workflow_target` are off by default; the first and last carry the git ref, so each branch and PR makes new series. V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/charts/gha-runner-scale-set/values.yaml#L155-L339
- **Dashboard:** the repo has a sample Grafana dashboard. V (code): https://github.com/actions/actions-runner-controller/tree/gha-runner-scale-set-0.15.1/docs/gha-runner-scale-set-controller/samples/grafana-dashboard

## Known stability issues

Open issues on the ARC repo, as reported. They aren't confirmed by the maintainers unless stated.

- **A Failed EphemeralRunner keeps its slot.** `scaleTotal()` counts failed runners as current capacity, so with N jobs the set runs N-1 runners until someone deletes the Failed one. A transient `Forbidden` (API server throttling) is enough to cause it. Open, reported against 0.13.1 with "same code in 0.15.0". V: https://github.com/actions/actions-runner-controller/issues/4718, and V (code): https://github.com/actions/actions-runner-controller/blob/gha-runner-scale-set-0.15.1/controllers/actions.github.com/ephemeralrunnerset_controller.go#L1372-L1374
- **OOM-killed runners stuck Running.** A runner pod OOM-killed early in a job can leave the EphemeralRunner and pod in `Running`, and queued jobs wait behind it. A maintainer said 0.13.1 should fix it; a reporter says it still happens on 0.13.1 and 0.14.0. Open. V: https://github.com/actions/actions-runner-controller/issues/4155
- **Controller upgrades cancel some jobs.** A minor-version controller upgrade deletes the old scale sets (see "Release and compatibility"). Jobs that started on a runner whose EphemeralRunner had no `status.jobId` yet are cancelled, with exit code 130. Reported for 0.14.2 to 0.15.1. Open. V: https://github.com/actions/actions-runner-controller/issues/4736
- **Listener restarts** reset its counter metrics, and an unacknowledged message is delivered again. V: https://docs.github.com/en/actions/how-tos/manage-runners/use-actions-runner-controller/deploy-runner-scale-sets#available-metrics-for-arc and the listener code above
- **Runner pod evictions:** no ARC doc or open issue for scale set mode found. The controller's handling is under "Scaling and runner lifecycle".
