# What autark8s reaches outside

The outgoing connections your clusters, your hosts and your own machine make, for whoever runs a firewall or a proxy between them and the internet.

## What a cluster reaches outside

- **The rule:** a cluster's nodes need outgoing connections to public addresses. Each host passes any VM's traffic to any public IPv4 address, on any port, and blocks the private ranges. The host filters by address only, never by name.
- **Nodes pull images and install Talos themselves.** containerd and Talos make those connections, not a pod, so no pod policy applies to them.
- **A pod is held to its policies.** Every pod is in default deny ([network policies](../../design/networking/network-policies.md#4-what-pods-may-reach-outside)). A component that calls out has an allow beside it: by name on 443 where its hosts are fixed, and to any public address on 80 and 443 where they are open-ended, such as CI runners and the DNS provider you choose.
- **Every cluster reaches these hosts,** whatever its components:
  - `factory.talos.dev`: nodes install Talos from its image factory.
  - `registry.k8s.io`: Talos pulls etcd, CoreDNS and the Kubernetes control plane images from it, as no registry mirror is configured.
  - `ghcr.io`: the kubelet image Talos pulls, the platform's Kubernetes artifact, Flux's controller images (`ghcr.io/fluxcd`), and the Flux Operator's chart and image (`ghcr.io/controlplaneio-fluxcd`).
  - `quay.io`: Cilium's agent, operator and Envoy images.
  - `helm.cilium.io`: Cilium's chart.
  - `rekor.sigstore.dev`: Flux checks the artifact's signature there.
  - `github.com`, or the Git host of your `repo.url`: Flux fetches your project's repository over SSH (port 22, or the URL's), with the cluster's deploy key.
- **That list is the fixed part, not all of it.** The Talos and Kubernetes images come from the Talos and Kubernetes versions in your cluster's topology file, and the Cilium and Flux ones from the chart and Flux versions in `kubernetes/`, so a version bump can change the hosts. `talosctl image default` prints Talos's list for its version.
- **The rest follows the components your project takes:** the hosts their charts are fetched from, the registries of the images those charts run, and providers such as an ACME server and your DNS provider's API.
- **To allow-list by name,** build the list from your project's manifests: `kustomize build` a cluster's layer for the chart sources and the policy hosts, and `helm template` each chart for the images it runs. Check the list again after each release or chart bump you take.

## What your machine and your hosts reach outside

- **The machine you run `autark8s` on** reaches `ghcr.io`, and `api.github.com` and `tuf-repo-cdn.sigstore.dev` to check a release's signature and that its tag is on `main` or its release branch. It also downloads the project's tools, OpenTofu's providers and the Ansible collections, from `github.com` and the tools' own sites.
- **Hosts** reach their package sources: `rpm.autark8s.org`, `rpm.grafana.com`, and AlmaLinux's and EPEL's mirrors. dnf picks those mirrors from a list that changes, so they can't be allowed by name.
