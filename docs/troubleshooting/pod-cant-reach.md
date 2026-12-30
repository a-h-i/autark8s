# A pod can't reach something

A pod's connection to another pod, a Service, the API server or a host outside times out or is refused. Every pod is under default deny in both directions, and an allow names its peer by labels, so a path between two pods needs two policies: an egress on the caller and an ingress on the target. Hubble sees every verdict Cilium makes, on every cluster. The examples use a caller and a target in two namespaces.

## Seeing the verdicts

Hubble Relay runs in `kube-system`; reaching it is a port-forward, which needs cluster-admin: the admin kubeconfig of `autark8s cluster kubeconfig`, or the group your OIDC settings map to it. The commands below use the `hubble` CLI, which the repo doesn't pin: install it from Cilium's releases. In one terminal:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl -n kube-system port-forward svc/hubble-relay 4245:80
```

In another, with the same kubeconfig, check that Relay sees every node, then make the failing call and read the drops from the caller:

```sh
hubble status
hubble observe --from-pod <namespace>/<caller> --verdict DROPPED --since 5m
hubble observe --to-pod <namespace>/<target> --verdict DROPPED --since 5m
hubble observe --from-pod <namespace>/<caller> --protocol dns --since 5m
```

- **`--from-pod` and `--to-pod`** take `<namespace>/<pod name prefix>`, so a Deployment's name matches all its pods.
- **Each node keeps only its recent flows,** in a ring buffer. Look right after the failure, or run with `--follow` while you make the call.
- **`hubble status`** shows `Connected Nodes` equal to the number of nodes; fewer means some flows are missing from the answer.
- **The UI** shows the same flows as a map: `kubectl -n kube-system port-forward svc/hubble-ui 12000:80`, then `http://localhost:12000`.

## Reading a drop

A drop shows as two lines for the same packet:

```text
<namespace>/<caller>-…:43210 (ID:…) -> <namespace>/<target>-0:5672 (ID:…) policy-verdict:none EGRESS DENIED (TCP Flags: SYN)
<namespace>/<caller>-…:43210 (ID:…) <> <namespace>/<target>-0:5672 (ID:…) Policy denied DROPPED (TCP Flags: SYN)
```

- **`EGRESS DENIED`:** the caller's policies have no allow for this destination and port. The fix is on the caller: its egress policy, or its `toFQDNs` list.
- **`INGRESS DENIED`:** the caller may send, but the target admits nothing from it. The fix is on the target: its ingress policy.
- **`policy-verdict:none`** means no rule matched, so default deny dropped it. An allowed packet shows `L3-Only` or `L3-L4` with `ALLOWED`.
- **A destination of `world`** is an address outside the cluster. The DNS query before it (`--protocol dns`) names the host the pod asked for, which is the name to allow.

## Nothing dropped, still failing

- **A `FORWARDED` SYN and no reply:** something outside Cilium drops it. Talos's firewall guards a node's own ports (kubelet, Hubble, Geneve) and Hubble doesn't see it: check the base node ports in `tofu/modules/talos-config/patches/common.yaml.tftpl` and Geneve (UDP 6081) in `talos/<cluster>/patches/all/geneve-nodes.yaml` for the right source range.
- **A `FORWARDED` SYN answered by a RST:** the path is open, and nothing listens on that port. Check the container's port and that the pod is ready.
- **No flow at all:** the pod didn't send. Look at its own logs and its DNS queries.

## Causes seen

- **A host the client calls, not in `toFQDNs`.** A client that calls a second host for one request, such as a sign-in that also asks the identity provider's API for the user's groups, hangs on it when the policy names only the first host. Shown by: `EGRESS DENIED` to `world`, after a DNS query for the missing name.
- **A registry that redirects to another host.** A registry cache connects to the host its upstream redirects to, not the name it was given, so the policy has to cover that host (a wildcard such as `**.docker.io` for Docker Hub). Shown by: the DNS queries list a host the policy doesn't name.
- **The API server calling a webhook.** An operator that serves admission webhooks can't be reached by the API server under default deny, so the releases that go through the webhook fail on the call. Shown by: `INGRESS DENIED` from `kube-apiserver` to the webhook's pod.
- **A node port Talos's firewall closed.** Hubble Relay couldn't reach the agents on 4244 from the pod range, and Geneve's traffic was dropped. Shown by: a `FORWARDED` SYN with no reply.

## Likely causes

None of these has been seen; move one up to "Causes seen" when it is.

- **Flux's own pods are denied the API server, on a cluster `autark8s cluster bootstrap` did not bootstrap:** the namespace `flux-system` lacks the label `autark8s.org/api-server-access`. The bootstrap sets it, and nothing in `kubernetes/` does, so a cluster that already ran Flux needs it once (this changes the cluster): `kubectl label namespace flux-system autark8s.org/api-server-access=true`.
- **An egress rule on the Service's port.** Cilium checks egress after the Service is translated to a pod, so the rule needs the container's port, not the Service's. Shown by: `EGRESS DENIED` with the pod's port.
- **An egress port given by name.** Cilium resolves a name across every pod in the cluster, so a name two charts use for different ports matches the wrong one; give egress ports as numbers.
- **A route's backend without the backend label.** The proxies may only reach pods labelled `autark8s.org/gateway-backend: "true"`. Shown by: `EGRESS DENIED` from a proxy in `envoy-gateway-system` to the backend's pod.
- **A backend's policy on the Service's port.** Its NetworkPolicy must name the pod's port, the Service's `targetPort`. Shown by: `INGRESS DENIED` at the backend, from a proxy.
- **A Service that selects no pods.** The backend label is in the Service's selector and missing from the pods. Shown by: no drops, and Envoy answers 503 with an empty body.
- **A pod without the labels its peers select.** A renamed chart label, or a pod the policy's selector doesn't cover. Shown by: `DENIED` on one replica or one Deployment only. Compare `kubectl get pod --show-labels` with the policy's selector.
