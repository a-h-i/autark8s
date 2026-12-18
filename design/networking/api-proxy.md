# The API proxy

How a cluster's Kubernetes and Talos APIs are reached from outside it: through a proxy on every host that runs one of its control planes. No host and no VM is the only way in.

## 1. The rules

| Rule                                                                                            | Enforced by                                                                                                                                                                     |
| ----------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A cluster's API name has one A record per host that runs one of its control planes              | `autark8s cluster sync`, from the project's `dns` ([DNS](../../docs/project/dns.md)); in a project without it, the root's `dns.tf` creates the `cluster` module's `dns_records` |
| Every host that runs a control plane runs the proxy, on its own address, ports 6443 and 50000   | The Ansible role `api_proxy`, from the inventory's `clusters`; a host with none has no proxy                                                                                    |
| A connection goes only to a cluster whose API name it sent as TLS server name; any other closes | The proxy's config, `ansible/ansible_collections/autark8s/host/roles/api_proxy/templates/haproxy.cfg.j2`                                                                        |
| A connection that comes from another control-plane host of the cluster never leaves this host   | The same config: such connections use a backend with no backup                                                                                                                  |
| A control plane admits the two ports only from its host's way-out address and the node network  | Talos's firewall, `tofu/modules/talos-config/patches/controlplane.yaml.tftpl`                                                                                                   |

The rendered config has script tests (`tests/scripts/api-proxy.bats`), and the host VM test runs the proxy against stand-ins ([testing.md](../../docs/contributing/testing.md)).

## 2. How a connection goes

1. The client resolves the API name, such as `k8s.ci.infra.example.com`, and gets every control-plane host's address. It connects to one of them on 6443 (`kubectl`) or 50000 (`talosctl`).
2. HAProxy on that host reads the TLS server name from the client's first message. It doesn't end TLS: the client and the control plane talk TLS end to end, with the cluster's own certificates.
3. It passes the connection to a healthy control plane of the cluster with that API name that runs on this host, at its way-out address, `10.33.<id>.<ip_last_octet>`.
4. While none of them is healthy, it passes the connection whole to another host of the cluster, at that host's address and the same port. That host's proxy routes it by the same server name.

- **Health checks:** an HTTPS request for `/readyz` on 6443, without checking the certificate; a TCP connect on 50000. Every 2 seconds; two failures take a server out, one success puts it back.
- **Why the backups:** clients only move to a name's next address when a host refuses or doesn't answer. A host that is up while its control plane is down accepts the connection and closes it, and `kubectl` reports `EOF` instead of trying the next address.
- **No loops:** a connection whose source is another control-plane host of the cluster goes to a backend without backups. A connection passed on once is never passed on again.
- **Several clusters on one host** share the two ports. The server name picks the cluster, so their control planes can share a host.
- **Names, ports and certificates are the cluster's own.** The kubeconfig and the talosconfig name the API name; the certificates carry it (`machine.certSANs`, `certExtraSANs`).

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
