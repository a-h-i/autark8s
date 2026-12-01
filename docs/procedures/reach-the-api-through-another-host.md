# Reaching a cluster's API through another host

Reaches the Kubernetes API of a cluster while the host that forwards its API name is down, through the host of another control plane.

**This procedure is untested.** It follows from how the hosts forward the API ([cni.md](../../design/networking/cni.md#4-public-addresses)); nobody has run it. The steps say where it is most likely to need adjusting.

- **Needs:**
  - a cluster with control planes on more than one host, and enough of them running for etcd to keep its majority: two of three. With fewer the API answers reads at best;
  - SSH to the host of a running control plane;
  - a kubeconfig for the cluster ([step 1](#1-have-a-kubeconfig)).
- **Leaves:** `kubectl` working against that control plane. Nothing is changed on the cluster or in the repo.

## Why it should work

A host forwards the API ports to its control plane's way-out address, `10.33.<id>.<ip_last_octet>`. Every host has an address on the way-out networks of its own VMs, so each host can reach the control planes it runs at that address, whether or not it is the one the API name points at. Talos admits the API ports on a control plane from anywhere ([firewalls.md](../../design/networking/firewalls.md#4-talos)).

The address is the cluster's `id` and the control plane's `ip_last_octet`, both in `topology/clusters/<cluster>.yaml`. The host must be the one that control plane's `host` names.

## 1. Have a kubeconfig

`scripts/kubeconfig <cluster>` fetches an admin kubeconfig through the Talos API at the API name, so it fails while that host is down. Use one of:

- **The sign-in kubeconfig,** `scripts/kubeconfig <cluster> --oidc`, which is written from files in the repo and holds no secret. It needs a browser, so it fits [version A](#2-version-a-forward-a-port-from-your-workstation) only.
- **An admin kubeconfig fetched earlier.** It is valid for 12 hours from when it was fetched.

## 2. Version A: forward a port from your workstation

Nothing is copied to the host, and no credential leaves your workstation. Prefer it.

```
ssh -N -L 6443:10.33.<id>.<ip_last_octet>:6443 root@<host>
```

In another terminal:

```
kubectl --server https://127.0.0.1:6443 --tls-server-name <api_hostname> get nodes
```

- `--tls-server-name` is the cluster's `api_hostname`. The API server's certificate carries that name, and may not carry `127.0.0.1`.
- **Expect:** the nodes, with those on the lost host `NotReady`.

## 3. Version B: run kubectl on the host

Use it when the workstation's own tools are the problem. It puts a credential on the host, so only an admin kubeconfig works, and it must be removed afterwards.

```
scp <kubeconfig> <path to kubectl> root@<host>:/root/
ssh root@<host>
./kubectl --kubeconfig /root/<kubeconfig> \
  --server https://10.33.<id>.<ip_last_octet>:6443 --tls-server-name <api_hostname> get nodes
```

- No role installs `kubectl` on a host. Copying it, as above, needs a Linux binary for the host's architecture, which a Linux workstation has at hand.
- **From another operating system, install it on the host instead** and copy only the kubeconfig. AlmaLinux's own repositories don't carry `kubectl`: add Kubernetes' package repository and run `dnf install kubectl`, or download the binary, both as [Kubernetes' documentation](https://kubernetes.io/docs/tasks/tools/install-kubectl-linux/) describes. Then run `kubectl` in place of `./kubectl`.
- **Expect:** the same as version A.
- **Afterwards:** `rm /root/<kubeconfig> /root/kubectl` on the host, or `dnf remove kubectl` and its repository file if it was installed. A host keeps nothing it doesn't need ([hosts.md](../../design/hosts.md#1-the-idea-a-host-stays-light)).

## What is most likely to need adjusting

- **The certificate.** If `kubectl` refuses the server's certificate even with `--tls-server-name`, the name passed isn't one the certificate carries. `openssl s_client -connect <address>:6443 </dev/null | openssl x509 -noout -ext subjectAltName` lists the names it does carry.
- **The Talos API** (port 50000) can be forwarded the same way, but `talosctl` has no counterpart to `--tls-server-name`. Whether it accepts the certificate at `127.0.0.1` or at the way-out address is not known.
