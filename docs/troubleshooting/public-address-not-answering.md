# A public address doesn't answer

A cluster's public address, one of the blocks on its vSwitch, times out or resets from outside. Every node has two NICs: the node NIC (`enp1s0`, alias `net0`) on the cluster's bridge, which carries the public addresses with a rule and a table, and the way-out NIC (`enp2s0`, alias `net1`), which carries the default route. The examples use `observability` and `app.observability.infra.example.com`. Run `eval "$(autark8s cluster kubeconfig observability)"` first.

## Healthy

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig observability)"
kubectl -n kube-system get lease | grep l2announce
kubectl -n envoy-gateway-system get pods -o wide
kubectl -n envoy-gateway-system get svc -o jsonpath='{range .items[*]}{.metadata.name} {.spec.externalTrafficPolicy} {.status.loadBalancer.ingress[*].ip}{"\n"}{end}'
talosctl -n <holder ip> get routingrules
talosctl -n <holder ip> get routes | grep -E ' (main|2([1-4][0-9]|5[0-2])) '
autark8s cluster prove public-reply observability app.observability.infra.example.com
```

- **The lease:** one lease per public address, held by a worker. With `externalTrafficPolicy: Local`, the holder is a node that has a ready Envoy pod.
- **The policy:** the Service's `externalTrafficPolicy` is the cluster overlay's choice, and the address is in its status.
- **The rule and table:** `get routingrules` lists priority `2100 + i` from the vSwitch's public subnet to table `210 + i`. `get routes` shows, in that table, a link-scope route to the subnet's gateway and a default via it, on `enp1s0`; in `main`, one default, via `10.33.<id>.1` on `enp2s0`.
- **The reply:** a request arrives on `enp1s0` and its reply leaves on `enp1s0`, to the MAC the request came from. Nothing for the address is seen on `enp2s0`. The capture below shows it.
- **The proof:** `autark8s cluster prove public-reply` prints `PASS`: the SYN reaches the lease holder, every reply on an `enp1s0` goes to the MAC the SYN came from, and no `enp2s0` sees the address. It captures the lease holder and every node that runs the Service's endpoints, because under direct server return the reply leaves Envoy's node. It needs `tcpdump` and your age key on the machine it runs from.

## Reading a capture

On the holder:

```sh
talosctl -n <holder ip> pcap --interface enp1s0 --duration 10s -o - | tcpdump -nn -e -r - host <public ip>
talosctl -n <holder ip> pcap --interface enp2s0 --duration 10s -o - | tcpdump -nn -e -r - host <public ip>
```

while another machine runs `curl https://<name>/`. Requests arrive on `enp1s0` from the gateway's MAC, and replies leave `enp1s0` to that MAC. Anything for the address on `enp2s0` is a reply on the wrong NIC. Under direct server return the reply leaves the node that runs Envoy, which may not be the holder: capture on every node that runs the Service's endpoints too.

## Likely causes

None of these has been seen on a running two-NIC cluster; move one up to "Causes seen" when it is.

- **No SYN on `enp1s0`:** the address isn't announced from this node. Check the lease holder, and that its node is the one the capture ran on; check the Service has the address and Cilium's policy selects the node.
- **SYN arrives, no reply anywhere:** with `Local`, the holder has no ready Envoy pod; with `Cluster`, check the forwarding to the Envoy pod's node (`kubectl -n kube-system exec ds/cilium -c cilium-agent -- cilium-dbg monitor --type drop` during the curl).
- **The reply leaves `enp2s0`:** the default route's NIC took it, and the host drops it. Check that the rule and table above exist on that node, and that `get links` shows both NICs by their aliases and MACs. Cilium restores the public source on the second pass only when its route lookup picks another device than the first, so the table must be on the NIC without the default route.
  - With the rule and table in place, gather before changing anything: `kubectl -n kube-system exec <cilium pod> -c cilium-agent -- cilium-dbg status --verbose` on the replying node (both NICs listed as devices), `kubectl -n kube-system exec <cilium pod> -c cilium-agent -- cilium-dbg monitor --type drop` during the curl, and `talosctl -n <replying node ip> read /proc/sys/net/ipv4/conf/enp2s0/forwarding`.
  - The ways out, cheapest first: Cilium's `network.cilium.io/fib-table-id` pod annotation (with the hidden agent flag `--fib-table-id-annotation`) and a full table for the address, then a patched Cilium (cilium/cilium#50064).
- **The reply goes to a MAC other than the one the SYN came from:** the gateway's MAC changed, or the table's default isn't the gateway. Compare `get routes` with the vSwitch's gateway in `topology/vswitches/`.
- **Works from outside, not from a host:** a host reaches the address through its uplink. Compare `ip route get <public ip>` there (it should go out the uplink) and the reply's MAC in a capture.
- **The client's address in the app is a node's:** the policy is `Cluster`. `Local` keeps the client's address.
