# Security

What autark8s protects, layer by layer, and what it leaves to you. Each row says what you get, whether it is on from the start, and where its design is. To report a vulnerability, follow [SECURITY.md](../../SECURITY.md).

autark8s protects by default where it can. Where a protection needs something only you have, such as an identity provider or a key management service, it is off until you set it up, and this page says so.

| Page                               | What it covers                                                                                       |
| ---------------------------------- | ---------------------------------------------------------------------------------------------------- |
| [supply-chain.md](supply-chain.md) | How you know what you install is what was released: signatures, checks, keys, and what isn't checked |
| [host-selinux.md](host-selinux.md) | Why hosts enforce SELinux, the collectors' own domains, and how the policy is built and shipped      |

## 1. Hosts

A host runs only the VMs and what watches them: no container runtime, no Kubernetes component, no app ([hosts.md](../hosts.md)).

| You get                                                                                       | On                                                      | Design                                          |
| --------------------------------------------------------------------------------------------- | ------------------------------------------------------- | ----------------------------------------------- |
| A host answers only SSH and ICMP, and the API ports where it runs a control plane             | By default                                              | [firewalls.md](../networking/firewalls.md)      |
| Traffic between clusters never passes through a host                                          | By default                                              | [firewalls.md](../networking/firewalls.md)      |
| SSH takes only the admins' keys, never a password                                             | By default                                              | [hosts.md](../hosts.md)                         |
| SELinux enforces, and the collectors from outside AlmaLinux each run in a domain of their own | By default                                              | [host-selinux.md](host-selinux.md)              |
| A drive that leaves the datacentre is unreadable: its volume groups and system are encrypted  | When you set `encrypted`; required for `data: customer` | [requirements/data.md](../requirements/data.md) |
| Packages from autark8s's own repository are signed, and hosts check the signatures            | By default                                              | [hosts.md](../hosts.md)                         |

## 2. Nodes

Every node is a Talos Linux VM on a host.

| You get                                                                                                       | On         | Design                                     |
| ------------------------------------------------------------------------------------------------------------- | ---------- | ------------------------------------------ |
| A node's own ports answer only the node network, from its first boot                                          | By default | [firewalls.md](../networking/firewalls.md) |
| Kubernetes Secrets are encrypted in etcd                                                                      | By default | [secrets.md](../secrets.md)                |
| The API server's audit log reaches Loki                                                                       | By default | [api-proxy.md](../networking/api-proxy.md) |
| No VM has a public address; the cluster APIs are reached through the host's proxy, which never ends their TLS | By default | [api-proxy.md](../networking/api-proxy.md) |

## 3. The cluster network

| You get                                                                                                                                     | On                                    | Design                                                   |
| ------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------- | -------------------------------------------------------- |
| Pod and worker-node traffic between nodes is encrypted with WireGuard (strict mode on the pod range); control-plane traffic uses mutual TLS | By default                            | [cni.md](../networking/cni.md)                           |
| Every pod, the platform's included, reaches and is reached by only what a policy allows                                                     | By default                            | [network-policies.md](../networking/network-policies.md) |
| Traffic from outside reaches only pods labelled for it, and no allow policy can widen that                                                  | By default                            | [network-policies.md](../networking/network-policies.md) |
| Pods reach the API server only from namespaces labelled for it                                                                              | By default                            | [network-policies.md](../networking/network-policies.md) |
| The platform's components reach outside only the hosts and ports they need                                                                  | By default; your apps write their own | [network-policies.md](../networking/network-policies.md) |
| Apps are served over HTTPS only, with HSTS, by one Gateway; a Service takes a public address only when labelled for it                      | By default                            | [ingress.md](../ingress.md)                              |

## 4. Secrets and sign-in

| You get                                                                                             | On                           | Design                                          |
| --------------------------------------------------------------------------------------------------- | ---------------------------- | ----------------------------------------------- |
| Every secret in the repo is encrypted, and its path decides who can decrypt it                      | By default                   | [secrets.md](../secrets.md)                     |
| The checks refuse a secret that is unencrypted or in the wrong place, so it can't be pushed         | By default                   | [secrets.md](../secrets.md)                     |
| Decrypted values are written only to memory, never to disk                                          | By default                   | [secrets.md](../secrets.md)                     |
| OpenTofu's state is encrypted before it leaves your machine                                         | By default                   | [secrets.md](../secrets.md)                     |
| People sign in through one identity provider; access is by group, and nothing is granted by default | When you set up the provider | [sign-in-and-roles.md](../sign-in-and-roles.md) |
| An admin's own credentials for a cluster expire after 12 hours                                      | By default                   | [sign-in-and-roles.md](../sign-in-and-roles.md) |
| Apps can keep secrets out of git, generated in the cluster or entered by a person, in OpenBao       | When you add it              | [openbao.md](../openbao.md)                     |

## 5. What you install

Who signs each part, what checks it, who holds the keys, and what isn't checked: [supply-chain.md](supply-chain.md).

| You get                                                                                                                                      | On                                     | Design                                                    |
| -------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------- | --------------------------------------------------------- |
| Every release tag is signed by a maintainer's key, and is published only after its tests pass                                                | By default                             | [supply-chain.md](supply-chain.md)                        |
| A cluster runs the platform release it names, pinned by digest                                                                               | By default                             | [project/kubernetes.md](../../docs/project/kubernetes.md) |
| A cluster takes the platform release only with a valid signature from autark8s's release workflow, and the tools check it before they use it | By default, for a release on `ghcr.io` | [project/kubernetes.md](../../docs/project/kubernetes.md) |
| Every tool is pinned by checksum, and checked against its signature where it has one                                                         | By default                             | [mise.md](../mise.md)                                     |

## 6. What you can see

- **The API server's audit log,** in Loki, and the API proxy's log of every connection with the client's address ([api-proxy.md](../networking/api-proxy.md)).
- **Every flow and policy verdict** in Hubble ([cni.md](../networking/cni.md)).
- **OpenBao's audit log,** when OpenBao is added ([openbao.md](../openbao.md)).
- **No alert on failed SSH logins or dropped packets,** by choice: scanners try every public address all day, so those alerts would only be noise. The firewall and SSH keys are the protection.

## 7. What stays yours

- **The cluster APIs are open to the internet,** with no address allow-list. Certificates and sign-in protect them ([firewalls.md](../networking/firewalls.md)).
- **Sign-in is off until you set it up.** Until then, only admins reach a cluster, with their own keys ([sign-in-and-roles.md](../sign-in-and-roles.md)).
- **Every admin can decrypt every secret, and nothing rotates on its own.** Keep your admins few, and back up the repo and their keys: a lost key can't be recovered ([secrets.md](../secrets.md)).
- **Disk encryption is your choice** for any cluster that doesn't declare `data: customer`, and an encrypted host waits for you to unlock it after each boot ([requirements/data.md](../requirements/data.md)).
- **Hosts are updated when you run the update,** never on their own ([hosts.md](../hosts.md)).
- **A node's own host can reach every pod on that node,** whatever the policies say: Cilium's host firewall is off ([firewalls.md](../networking/firewalls.md)).
- **Clusters that share a vSwitch are kept apart only in part,** by their policies and encryption, not by the hosts. Give a cluster you don't trust a vSwitch of its own ([firewalls.md](../networking/firewalls.md)).
- **Hubble's and Radar's maps show every namespace's traffic** to everyone who can sign in ([sign-in-and-roles.md](../sign-in-and-roles.md)).
- **The checks are static.** They prove the rules are written as designed, not that a running host or cluster follows them.
- **Security fixes reach the newest minor line, and older lines under the window in [SECURITY.md](../../SECURITY.md#supported-versions).** Follow the advisories of the projects autark8s runs, such as Talos and Cilium, too.
- **Your own apps** need their own network policies, and their own care for what they run.
