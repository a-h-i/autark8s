# `data`: whose data the cluster holds

The `data` dimension of a cluster's [requirements](requirements.md). It decides whether the cluster's hosts must be encrypted.

The risk it answers: a drive leaves your control with data on it. A provider replaces a failed drive and takes the old one away, and a rented server goes back to the provider when you give it up. Whether those drives are wiped is the provider's word. An encrypted drive is unreadable either way.

A cluster declares the most protected class of data it holds.

## 1. `customer`

The cluster holds your customers' data, or personal data about their people. Logs of a production system count, so a cluster that stores them is `customer` too.

| Layer                               | It must                                                          | Enforced by                  |
| ----------------------------------- | ---------------------------------------------------------------- | ---------------------------- |
| Every host in the cluster's `hosts` | Declare its disk layout (`storage`)                              | The `requirement-data` check |
| Every host in the cluster's `hosts` | Encrypt its system and every volume group: no `encrypted: false` | The `requirement-data` check |

- **The whole host is judged, not each volume.** Customer data lands where nobody picks a volume: pod logs and etcd on the nodes' system disks, and the VMs' Talos configs on the host's root.
- **Every host the cluster lists counts,** whether or not a VM runs there today.
- **The cost:** an encrypted host needs unlocking after every boot ([hosts.md](../hosts.md#6-disk-and-network)), and a `customer` cluster can't use a host that isn't encrypted throughout.

## 2. `internal`

Everything else: the cluster holds none of your customers' data. A CI cluster and a development cluster are `internal`.

| Layer                 | It must                                                     | Enforced by |
| --------------------- | ----------------------------------------------------------- | ----------- |
| The people who run it | Never copy production data into it, such as a database dump | A reviewer  |

- **Its hosts may be unencrypted.**
- **The class is a promise about what goes in,** which no check can see. Copying production data into an `internal` cluster breaks it silently.

## 3. For every host, whatever runs on it

| Layer                                  | It must                                         | Enforced by                  |
| -------------------------------------- | ----------------------------------------------- | ---------------------------- |
| A host with any encrypted volume group | Encrypt its system (`storage.system.encrypted`) | The `requirement-data` check |

The system holds the keyfiles that unlock the other volume groups, so an encrypted volume group on an unencrypted system protects nothing.

## 4. What it doesn't cover

- **Secrets and credentials** have no class. They are covered by how the repo stores them ([secrets.md](../secrets.md#2-who-can-decrypt-what)).
- **Data that can be rebuilt,** such as caches, has no class either.
- **Encryption on the wire** is not part of this dimension ([cni.md](../networking/cni.md#3-encryption-between-nodes)).

## 5. Samples

The three example clusters are `internal`, and their hosts are encrypted all the same: the host files declare an encrypted system and encrypted volume groups. A cluster of yours that stores production logs or customer data states `customer`, and the check then holds its hosts to it.
