# Quickstart

Turn one server into a small Kubernetes cluster that you run from a Git repository: change a file, push, and the cluster follows. You write a few short files, and `autark8s` does the rest.

By the end you have two virtual machines on your server, one control plane and one worker, with networking, certificates and metrics in place, ready for your first app.

## What you need

- **A server you can erase:** `x86_64` with 4 cores, 32 GiB of memory and a 120 GiB SSD, a public IPv4 address, any Linux on it, and SSH access as `root`.
- **A Linux or macOS machine to work from,** with git, bash 5 and [mise](https://mise.jdx.dev/installing-mise.html), which installs every other tool.
- **An empty Git repository,** on GitHub or any host that offers SSH.
- **An S3-compatible bucket** and its access key. It remembers what was built.
- **A domain** you can add one DNS record to.

This guide calls the server `host-1`, the cluster `demo` and the domain `example.com`. Put your own domain in its place.

## 1. Start a project

Your project is a Git repository with everything your servers run. Install the CLI and make one:

```sh
mise use -g github:a-h-i/autark8s@@AUTARK8S_TAG@
autark8s init my-infra
cd my-infra
mise trust && mise install && mise lock && mise install
```

The second `mise install` is on purpose: it installs two tools again, now at their locked versions.

In `autark8s.yaml`, set `dns.infra.zone` to your domain and `dns.acme_email` to your email address. Then connect the repository:

```sh
git branch -M main
git remote add origin <your repository's SSH URL>
autark8s repo set
```

Secrets are stored in the repository too, encrypted so that only you can read them. Make your key, and add it with your SSH key:

```sh
mkdir -p ~/.config/sops/age
age-keygen -o ~/.config/sops/age/keys.txt
autark8s admin add <your name> --age <the age1... key it printed> --ssh ~/.ssh/id_ed25519.pub
```

Keep a backup of `keys.txt`: without it, nobody can read the project's secrets.

Check your machine. Anything missing is named, with how to fix it:

```sh
autark8s doctor admin
```

## 2. Describe the server

Let `autark8s` read the server's hardware. The region is any name for where the server is:

```sh
autark8s host add host-1 --address <server IPv4> --region home --read-hardware
```

It writes `topology/hosts/host-1.yaml`. At the end of that file, say how to use the drive. `<drive-id>` is the `id` listed under `hardware.drives`:

```yaml
storage:
  system: { on: <drive-id>, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: <drive-id>, encrypted: true }
```

Servers can send their metrics to a monitoring cluster, which you may add later. They need a password for it now, and any random one will do. `openssl rand -hex 32` prints one to paste in:

```sh
autark8s secret new ansible/inventory/group_vars/hosts.sops.yaml alloy_ingest_password
sops edit ansible/inventory/group_vars/hosts.sops.yaml
```

## 3. Describe the cluster

1. Create the cluster's files, keys and secrets:

   ```sh
   autark8s cluster add demo --host host-1 --api-hostname k8s.demo.example.com \
     --state-s3-bucket <bucket> --state-s3-endpoint <https URL> --state-s3-region <region>
   ```

   It prints a public key, the deploy key. Add it to your Git repository as read-only (on GitHub: Settings, Deploy keys).

2. Give it the bucket's access key:

   ```sh
   sops edit tofu/clusters/demo/backend.sops.yaml
   ```

3. Add a worker, the machine your apps run on. In `topology/clusters/demo.yaml`, add `workers` under `node_pools`, after `controlplane`:

   ```yaml
   node_pools:
     # controlplane: leave it as it is
     workers:
       role: worker
       nodes:
         demo-worker-1:
           host: host-1
           vcpu: 4
           cpu_pool: shared
           cpu_shares: 1024
           memory_mib: 8192
           storage_pool: vms
           system_disk_gib: 20
           ip_last_octet: 11
   ```

4. Give the cluster its own login for the monitoring cluster, with `demo` as `username` and another random `password`:

   ```sh
   autark8s cluster component add demo infra:alloy:write-remote
   autark8s secret new --k8s-secret alloy/alloy-ingest \
     kubernetes/demo/controllers/alloy/alloy-ingest.sops.yaml username password
   sops edit kubernetes/demo/controllers/alloy/alloy-ingest.sops.yaml
   ```

5. At your DNS provider, add an `A` record for `k8s.demo.example.com` with the server's IPv4 address.

6. Check everything, and push it:

   ```sh
   autark8s cluster sync demo --files-only
   tofu -chdir=tofu/clusters/demo init -backend=false
   mise run check
   git add -A && git commit -m "Describe the server and the cluster" && git push -u origin main
   ```

Nothing has touched the server yet.

## 4. Install the server

> **This erases every drive in the server.** `host install` lists them and asks first.

```sh
mise run ansible-deps
autark8s host install host-1
autark8s host unlock host-1
autark8s host pull host-1
autark8s host configure host-1
autark8s host reboot host-1
```

The server's drives are encrypted, so it waits to be unlocked when it starts. `host unlock` does that, and `host reboot` includes it.

The install made a new passphrase for the drives. Save it, encrypted, with the rest:

```sh
git add -A && git commit -m "Install host-1" && git push
```

## 5. Build the cluster

Create the virtual machines. The command shows its plan, and asks before it changes anything:

```sh
autark8s cluster sync demo
```

Then start Flux, the part that keeps the cluster in line with your repository:

```sh
autark8s cluster bootstrap demo
```

Watch it work:

```sh
eval "$(autark8s cluster kubeconfig demo)"
kubectl get nodes
kubectl -n flux-system get kustomizations --watch
```

If `kubectl` doesn't know `kustomizations` yet, try again in a minute. When every line says `True` under `READY`, your cluster is up.

From here, a push to `main` is a deploy.

## Next steps

- [Run your first app](runbooks/add-an-app.md).
- [Give your apps names and HTTPS certificates](capabilities/dns-and-certificates.md).
- [Use more than one server](runbooks/start-with-several-servers.md).
- [See what else you can switch on](capabilities/README.md), such as Postgres, dashboards and CI runners.

If something didn't work, [Troubleshooting](troubleshooting/README.md) starts from what you see.
