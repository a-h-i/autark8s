# What autark8s reaches outside

The outgoing connections your clusters, your hosts and your own machine make, for whoever runs a firewall or a proxy between them and the internet.

## What a cluster reaches outside

- **The rule:** a cluster's nodes need outgoing connections to public addresses. Each host passes any VM's traffic to any public IPv4 address, on any port, and blocks the private ranges. The host filters by address only, never by name.
- **Nodes pull images and install Talos themselves.** containerd and Talos make those connections, not a pod, so no pod policy applies to them.
- **A pod is held to its policies.** Every pod is in default deny ([network policies](../../design/networking/network-policies.md#4-what-pods-may-reach-outside)), except one on its node's own network, such as the node's Alloy, which reaches what the node does. A component that calls out has an allow beside it: by name on 443 where its hosts are fixed, to any public address on 80 and 443 for CI runners and image builds, and to any public address on every port for what talks to the DNS provider you choose.
- **Every cluster reaches these hosts,** whatever its components:
  - `factory.talos.dev`: nodes install Talos from its image factory.
  - `registry.k8s.io`: Talos pulls etcd, CoreDNS and the Kubernetes control plane images from it, as no registry mirror is configured.
  - `ghcr.io`, and `pkg-containers.githubusercontent.com`, which it sends downloads to: the kubelet image Talos pulls, the platform's Kubernetes artifact, Flux's controller images (`ghcr.io/fluxcd`), and the Flux Operator's chart and image (`ghcr.io/controlplaneio-fluxcd`).
  - `quay.io`: Cilium's agent, operator and Envoy images.
  - `helm.cilium.io`: Cilium's chart.
  - `tuf-repo-cdn.sigstore.dev`: Flux fetches the keys it checks the artifact's signature with.
  - `rekor.sigstore.dev`: Flux looks the signature up there when the artifact doesn't carry the proof itself.
  - `github.com`, or the Git host of your `repo.url`: Flux fetches your project's repository over SSH (port 22, or the URL's), with the cluster's deploy key. With an `https://` URL, for a public repository, it is port 443.
- **That list is the fixed part, not all of it.** The Talos and Kubernetes images come from the Talos and Kubernetes versions in your cluster's topology file, and the Cilium and Flux ones from the platform release's Cilium chart and Flux versions, so a version bump can change the hosts. `talosctl image default` prints Talos's list for its version.
- **The rest follows the components your project takes:** the hosts their charts are fetched from, the registries of the images those charts run, and providers such as an ACME server and your DNS provider's API.
- **To allow-list by name,** read a running cluster that has the components you want. A cluster's folder in your repository doesn't show it all, since the platform's part comes from its artifact. Add the hosts above, and check the list again after each release or chart bump you take.
  - The chart sources: `kubectl get helmrepositories,ocirepositories -A`.
  - The images: `kubectl get pods -A -o yaml | grep image:`.
  - The hosts that policies allow by name: `kubectl get ciliumnetworkpolicies,ciliumclusterwidenetworkpolicies -A -o yaml | grep -E 'matchName|matchPattern'`.
- **DNS:** the nodes ask the cluster's nameservers on port 53, Quad9 unless you set others ([topology.md](topology.md#the-node-network)).

## What your machine and your hosts reach outside

- **The machine you run `autark8s` on** reaches `ghcr.io` and `pkg-containers.githubusercontent.com`, and `api.github.com` and `tuf-repo-cdn.sigstore.dev` to check a release's signature and that its tag is on `main` or its release branch. When it bootstraps a cluster it fetches Cilium's chart from `helm.cilium.io`. It also downloads the project's tools, OpenTofu's providers and the Ansible collections, from `github.com` and the tools' own sites.
- **Hosts** reach their package sources: `rpm.autark8s.org`, `rpm.grafana.com`, and AlmaLinux's and EPEL's mirrors. dnf picks those mirrors from a list that changes, so they can't be allowed by name. They also send their metrics and logs to your project's [ingest](../concepts/the-observability-ingest.md), when it has one, over HTTPS (port 443).
