# A cluster's API doesn't answer

`kubectl` or `talosctl` at a cluster's API name times out, reports `EOF`, or is refused. The name points at every host that runs one of the cluster's control planes, and HAProxy on each passes the connection to a control plane by its TLS server name ([api-proxy.md](../../design/networking/api-proxy.md)). The examples use `ci` and `k8s.ci.infra.example.com`.

## Healthy

From your workstation:

```sh
dig +short k8s.ci.infra.example.com
curl -sk --resolve k8s.ci.infra.example.com:6443:<ip> https://k8s.ci.infra.example.com:6443/readyz
```

- **The name:** one address per host that runs a control plane of the cluster, as the `cluster` module's `dns_records` output lists them (`autark8s cluster tofu ci -- output dns_records`).
- **Each host:** `curl` prints `ok` through every address `dig` gave.

On each of those hosts, as root:

```sh
systemctl status haproxy
journalctl -u haproxy -n 50
curl -s http://127.0.0.1:8405/metrics | grep -E '^haproxy_server_status\{.*(kubernetes|talos)_ci"'
nft list chain inet autark8s input | grep 6443
```

- **The service:** `active (running)`.
- **The log:** one line per connection: the client's address and port, the frontend (`kubernetes` or `talos`), `<backend>/<server>`, the times and the bytes. `kubernetes_ci/ci-cp-1` is ci's control plane `ci-cp-1`. `<NOSRV>` means no backend matched the server name, or no server was up.
- **The servers:** each control plane on this host has `state="UP"` at `1`. A backup, named after another host, is `UP` on `kubernetes` while a control plane behind that host's proxy answers `/readyz`, and on `talos` while that host's proxy accepts TCP.
- **The firewall:** the input chain accepts 6443 and 50000 on the host's address from an interface group, which holds the uplink ([host-network.md](host-network.md#healthy)).

## When the control plane is gone

When the proxies are healthy and every server is down because the control plane's etcd doesn't run or its VM is gone, the cause is not the proxy: [a control plane has failed](control-plane-failed.md).

## Causes seen

- **A control plane's etcd is healthy, but its kubelet is `Failed`** with `failed to rename: ... file exists`, so no API server starts there. A node killed at the wrong moment can come back like this, and Talos doesn't try again by itself. It is rare: the kill has to hit while an image is unpacked. Look, with `<node ip>` the control plane's address:

  ```sh
  export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
  talosctl -n <node ip> service kubelet
  ```

  Start the kubelet only if `STATE` is `Failed` with that error. This is not read only:

  ```sh
  talosctl -n <node ip> service kubelet start
  ```

  Run `talosctl -n <node ip> service kubelet` again. Expected: `STATE` is `Running`.

## Likely causes

None of these has been seen on a running host; move one up to "Causes seen" when it is.

- **`dig` lacks a host:** the cluster's DNS wasn't synced after the topology changed. The dry run of `autark8s cluster sync ci` shows a `dns:` line writing the record. When the cluster's root still holds `dns.tf` and the project states no `dns.infra.provider`, `autark8s cluster tofu ci -- plan` shows the record set changing instead.
- **The log shows `<NOSRV>` for every connection:** the client sent another server name, or none. The kubeconfig's and talosconfig's server must be the API name, not an address.
- **The proxy doesn't know the cluster:** the host playbook didn't run since the cluster got a control plane there. `grep k8s.ci.infra.example.com /etc/haproxy/haproxy.cfg` finds nothing; run `autark8s host configure <host> --apply`.
- **Every server is down, and the control plane runs:** Talos's firewall refuses the host. Compare `ip -4 addr show br-out-<id>` on the host (`10.33.<id>.1`) with the control plane's rules: `talosctl --talosconfig "$(autark8s cluster talosconfig <cluster>)" -n <node ip> get machineconfig -o yaml | grep -A8 'name: kube-apiserver$'` lists that address (reaching `<node ip>` requires a working proxy or SSH tunnel to port 50000). Also `curl -sk https://10.33.<id>.<ip_last_octet>:6443/readyz` from the host should print `ok`.
- **The service doesn't start:** `journalctl -u haproxy -b` names the line of the config or the address it can't bind. The config binds the host's own address, so the address must be up when the service starts.
- **SELinux denies a bind or a connection:** `ausearch -m AVC -c haproxy` shows it. `semanage port -l | grep http_port_t` must list 6443, 50000 and 8405; the role labels them.
- **`kubectl` reports `EOF` on one address and the others work:** that host has no healthy control plane and no healthy backup. Check its servers above, and the other hosts' proxies.

## Reaching a control plane past the proxy

When no proxy passes connections on, a host still reaches the control planes it runs at their way-out addresses, and Talos admits the host there. From your workstation, with a kubeconfig you fetched earlier (an admin kubeconfig lasts 12 hours), or after running `eval "$(autark8s cluster kubeconfig <cluster> --oidc)"` where `talos/oidc.yaml` configures sign-in:

```sh
ssh -N -L 6443:10.33.<id>.<ip_last_octet>:6443 root@<host>
```

In a second terminal, with that same `KUBECONFIG`:

```sh
kubectl --server https://127.0.0.1:6443 --tls-server-name <api_hostname> get nodes
```

`<id>` is the cluster's `id`, `<api_hostname>` its `api_hostname`, and `<ip_last_octet>` the control plane's, all in `topology/clusters/<cluster>.yaml`; `<host>` is that control plane's `host`. `--tls-server-name` is needed because the certificate carries the API name, not `127.0.0.1`.
