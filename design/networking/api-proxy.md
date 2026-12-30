# The API proxy

How a cluster's Kubernetes and Talos APIs are reached from outside it: through a proxy on every host that runs one of its control planes. No host and no VM is the only way in.

## 1. The rules

| Rule                                                                                                                                     | Enforced by                                                                                                                                                          |
| ---------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A cluster's API name has one A record per host that runs one of its control planes                                                       | `autark8s cluster sync`, from the project's `dns` ([DNS](../../docs/project/dns.md)); in a project without it, a person creates the `cluster` module's `dns_records` |
| Every host that runs a control plane runs the proxy, on its own address, ports 6443 and 50000                                            | The Ansible role `api_proxy`, from the inventory's `clusters`; a host with none has no proxy                                                                         |
| A connection goes only to a cluster whose API name it sent as TLS server name; any other closes                                          | The proxy's config, `ansible/ansible_collections/autark8s/host/roles/api_proxy/templates/haproxy.cfg.j2`                                                             |
| A connection that comes from another control-plane host of the cluster never leaves this host                                            | The same config: such connections use a backend with no backup                                                                                                       |
| A control plane admits port 50000 only from its host's way-out address and the node network, and port 6443 from those plus the pod range | Talos's firewall, `tofu/modules/talos-config/patches/controlplane.yaml.tftpl`                                                                                        |

The rendered config has script tests (`mise-tasks/tests/manage-hosts/api-proxy`), and the host VM test runs the proxy against stand-ins ([testing.md](../../docs/contributing/testing.md)).

## 2. How a connection goes

```mermaid
flowchart LR
  client["Client<br>kubectl :6443<br>talosctl :50000"]
  subgraph h1 ["Host A"]
    p1["HAProxy<br>reads TLS server name"]
    cp1["Control plane<br>way-out address"]
  end
  subgraph h2 ["Host B"]
    p2["HAProxy<br>no backups"]
    cp2["Control plane<br>way-out address"]
  end
  client --> p1
  p1 -->|"local healthy"| cp1
  p1 -.->|"local down,<br>backup"| p2
  p2 --> cp2
```

- **TLS and addressing:** clients resolve the API name (`k8s.ci.infra.example.com`) and connect on 6443 (`kubectl`) or 50000 (`talosctl`). HAProxy reads only the TLS server name, never ends TLS, and forwards to a local control plane at `10.33.<id>.<ip_last_octet>`.
- **Health checks:** HTTPS `/readyz` on 6443 (certificate unchecked) and TCP connect on 50000; every 2 seconds, two failures out, one success back.
- **Why backups:** clients try the next address only on refusal or timeout. A live host whose control plane is down accepts and closes the connection (`EOF`).
- **No loops:** connections from another control-plane host use a backend without backups, so a connection is forwarded once at most.
- **Shared ports:** several clusters share 6443 and 50000 on one host, picked by server name.
- **Certificates:** kubeconfig and talosconfig use the API name, carried in `machine.certSANs` and `certExtraSANs`.
- **The node a Talos request is for:** the control plane that takes the connection passes it on to the node the request names. `talosctl` refuses a `kubeconfig` request that names none.
  - **The CLI's kubeconfig request and its `talosctl upgrade-k8s` both name `127.0.0.1`,** which each control plane takes as itself, so no other one has to be up.
  - **The talosconfig of `cluster talosconfig` puts the address of the first control plane (sorted by name) in `nodes:`.** With `127.0.0.1`, a `talosctl reboot` without `-n` would reboot whichever one took the connection.
  - **Rejected:** asking each control plane in turn, which needs a time limit for each try since a dead address can hang; signing the kubeconfig on the workstation, which decrypts the Kubernetes CA's key, something the CLI never does.

## 3. Inside a cluster

- **The nodes resolve the API name themselves,** to every control plane at its node address: one `StaticHostConfig` per control plane, from `tofu/modules/talos-config`.
- **Components use KubePrism,** Talos's local load balancer on every node, which uses whichever control plane is up. Cilium uses it too (`localhost:7445`).

## 4. Choices

- **HAProxy, from AlmaLinux's own package.** The distribution updates it and ships its unit and its SELinux policy. A reload keeps open connections; a config change never restarts it.
- **The package is on every host,** with the rest of a host's packages ([hosts.md](../hosts.md#3-what-runs-on-a-host)). On a host that runs no control plane the role stops and disables the service and removes its config.
- **One proxy per host, not one per cluster.** The host has one public address, and the server name already says which cluster a connection is for.
- **No public address on a VM, and none per cluster.** The proxy runs on the host, so the API is reached before Cilium runs, and while it doesn't.
- **SELinux labels three ports `http_port_t`:** 6443, 50000 (which the policy labels `hplip_port_t`) and the metrics port, 8405. HAProxy's policy lets it bind and connect to `http_port_t`. The role removes the labels from a host that stops running control planes.
- **Its log goes to the journal,** one line per connection with the client's address and port, the backend and server, the times and bytes. Alloy sends it to Loki with the host's other logs.
- **Its metrics** are HAProxy's Prometheus endpoint on `127.0.0.1:8405`, which the host's Alloy scrapes as the job `api-proxy` ([observability.md](../observability/observability.md#7-what-runs-on-a-host)).

## 5. Costs

- **The API server sees the host's address, not the client's.** The audit log loses the client's address; the proxy's log has it, with the time, to correlate them.
- **Failover between hosts is the client's,** across the addresses of the name. A client that tries only the first address waits for that host.
- **A connection from a host whose control planes are all down goes nowhere,** since it can't be passed on again. It only matters for a client on a control-plane host.
- **The Talos port's backup check is a TCP connect to the other host's proxy.** It says that proxy listens, not that a control plane behind it is healthy. apid asks for a client certificate, so a TLS check can't pass without one.
- **A new service on every control-plane host,** with its own config, log and metrics.
