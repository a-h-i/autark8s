# Part 2: public addresses

**Outcome:** an extra IP that a provider sends to one machine reaches a Service of the cluster it belongs to, and a Service with IPs on several machines outlives the loss of one.

**Tracked in:** [#1932](https://github.com/a-h-i/autark8s/issues/1932).

**Its place in the design:** [promise 2](../design.md#4-promise-2-public-addresses). The other parts rely on one thing only: a public address arrives at a worker of its cluster, on the machine that receives it.

## What it touches

| Where                        | What changes                                                                                                                                                                                |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The topology                 | A cluster lists its extra IPs by machine. A check refuses one on a machine that has no worker of the cluster                                                                                |
| A host's network             | A route from each IP to the cluster's workers on that host. It has to skip a worker that is gone; the kernel alone does that only in part ([findings](../findings.md#kubernetes-and-linux)) |
| A host's firewall            | It lets those IPs in and their replies out, and nothing else of them                                                                                                                        |
| `kubernetes/configs/lb-ipam` | The ResourceSet also makes the admission policy; the announcement policy stays for clusters on a vSwitch                                                                                    |
| Cilium's values              | No direct server return for these IPs, as a reply must leave by the machine the request came in by. Services that share IPs use `externalTrafficPolicy: Cluster`                            |

## Iterations

1. **One IP (wave 1).** One extra IP on a hypervisor host, and one on a bare-metal machine, each reach the cluster's Gateway.
2. **Several, and one is lost (wave 2).** A labelled Service holds all IPs of its cluster. It keeps serving when a worker VM dies, when a machine dies, gets the IP of a machine that is added later, and loses the IP of one that left.
3. **Every provider's way (wave 3).** It works where the provider routes the IP to the machine and where it asks on the wire who has it. The docs say how to spread IPs and put them in DNS, and how a client's own address is kept.

## What it must not do

- **Ask users to write something new.** Today's Service with today's label works on every shape.
- **Need a name for a machine inside the cluster.** Which machine has which IP is known to the topology and the machines, not to Services.
