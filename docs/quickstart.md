# Quickstart

Turn one server into a small Kubernetes cluster that you run from a Git repository: change a file, push, and the cluster follows. You write a few short files, and `autark8s` does the rest.

By the end you have two virtual machines on your server, one control plane and one worker, joined in a cluster that follows your repository and is ready for your first app. It is a setup to try autark8s with, not one for production: everything runs on one server.

## What you need

- **A server you can erase,** that can run virtual machines: `x86_64` with 4 cores, 32 GiB of memory and a 120 GiB SSD, a public IPv4 address, any Linux on it, and SSH access as `root` with your key. A dedicated server can. A VPS works only with nested virtualization, and we haven't tried one.
- **A Linux or macOS machine to work from,** with git, bash 5 and [mise](https://mise.jdx.dev/installing-mise.html), activated in your shell. mise installs the other tools.
- **An empty Git repository,** on GitHub or any host that offers SSH.
- **An S3-compatible bucket** and its access key. It remembers what was built.
- **A domain** you can add one DNS record to.

No server to spare? [Try it on your own Linux machine](runbooks/try-on-your-own-machine.md), which stands in for the server, the repository, the bucket and the domain.

This guide calls the server `host-1`, the cluster `demo` and the domain `example.com`. Put your own domain in its place.

## 1. Start a project

Your project is a Git repository with everything your servers run. Install the CLI and make one:

```sh
mise use -g github:a-h-i/autark8s@@AUTARK8S_TAG@
autark8s init my-infra
cd my-infra
mise trust && mise install && mise lock && mise install
```

The second `mise install` is on purpose. You can leave alone the two OpenID Connect files that `autark8s init` asks you to change: this trial doesn't need an identity provider.

In `autark8s.yaml`, set `dns.infra.zone` to your domain and `certificates.issuers.letsencrypt-dns01.acme.email` to your email address. Then connect the repository:

```sh
git branch -M main
git remote add origin <your repository's SSH URL>
autark8s repo set
```

Secrets are stored in the repository too, encrypted, so that only you and the cluster that needs them can read them. Make your key, and add it with the SSH key you log in to the server with:

```sh
mkdir -p ~/.config/sops/age
age-keygen -o ~/.config/sops/age/keys.txt
autark8s admin add <your name> --ssh ~/.ssh/id_ed25519.pub \
  --age "$(age-keygen -y ~/.config/sops/age/keys.txt)"
```

Keep a backup of `keys.txt`: without it, nobody can read the project's secrets. On macOS, also add `export SOPS_AGE_KEY_FILE=~/.config/sops/age/keys.txt` to your shell's profile, and open a new terminal.

Check your machine. Every line should say `OK`; one that doesn't says how to fix it:

```sh
autark8s doctor admin
```

## 2. Describe the server

Let `autark8s` read the server's hardware. The region is any name for where the server is:

```sh
autark8s host add host-1 --address <server IPv4> --region home --read-hardware
```

It writes `topology/hosts/host-1.yaml`, which lists the server's drives under `hardware.drives`. Pick one, and add this at the end of the file, with the drive's `id` as `<drive-id>`:

```yaml
storage:
  system: { on: <drive-id>, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: <drive-id>, encrypted: true }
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

4. Set two passwords for monitoring. The server and the cluster can send their metrics to a monitoring cluster, which you may add later. Until then any random values do, and `openssl rand -hex 32` prints one. For the server:

   ```sh
   autark8s secret new ansible/inventory/group_vars/hosts.sops.yaml alloy_ingest_password
   sops edit ansible/inventory/group_vars/hosts.sops.yaml
   ```

   For the cluster, where `username` is `demo`:

   ```sh
   autark8s cluster component add demo infra:alloy:write-remote
   autark8s secret new --k8s-secret alloy/alloy-ingest \
     kubernetes/demo/controllers/alloy/alloy-ingest.sops.yaml username password
   sops edit kubernetes/demo/controllers/alloy/alloy-ingest.sops.yaml
   ```

5. At your DNS provider, add an `A` record for `k8s.demo.example.com` with the server's IPv4 address. Make it a plain record, not a proxied one.

6. Pin what OpenTofu uses to create the virtual machines, check everything, and push it. Every check should say `PASS`:

   ```sh
   tofu -chdir=tofu/clusters/demo init -backend=false
   mise run check
   git add -A && git commit -m "Describe the server and the cluster" && git push -u origin main
   ```

Nothing has touched the server yet.

## 4. Install the server

> **This erases every drive in the server.** `install`, `configure` and `reboot` each show what they would do, and ask first, so run the commands one at a time.

This takes about ten minutes:

```sh
mise run ansible-deps
autark8s host install host-1
```

The server's system is now encrypted, with a passphrase the install made. Save it with the rest of the project:

```sh
git add -A && git commit -m "Install host-1" && git push
```

The server waits for that passphrase whenever it starts. Unlock it:

```sh
autark8s host unlock host-1
```

Then set it up to run virtual machines. It works for a minute or two before it asks, and takes about five in all. If it can't connect, the server is still starting: try again in a minute.

```sh
autark8s host configure host-1
```

Last, restart it once, to see that it comes back. This unlocks it for you:

```sh
autark8s host reboot host-1
```

## 5. Build the cluster

Create the virtual machines. The command shows its plan, and asks before it changes anything:

```sh
autark8s cluster sync demo
```

Then start Flux, the part that keeps the cluster in line with your repository. This asks first too:

```sh
autark8s cluster bootstrap demo
```

See how far it is:

```sh
eval "$(autark8s cluster kubeconfig demo)"
kubectl get nodes
kubectl -n flux-system get kustomizations
```

Run the last command again until all five lines say `True` under `READY`, which takes about five minutes. Then your cluster is up. If `kubectl` doesn't know `kustomizations` at first, Flux is still starting.

## 6. Push a change

Give the cluster something new. Write `kubernetes/demo/apps/hello.yaml`:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: hello
```

In `kubernetes/demo/apps/kustomization.yaml`, change `resources: []` to `resources: [hello.yaml]`. Then push, and watch `hello` arrive within a minute or two. Press Ctrl-C to stop watching:

```sh
git add -A && git commit -m "Add hello" && git push
kubectl get namespaces --watch
```

That is how you run it from here: a push to `main` changes what the cluster runs. You have a server with encrypted drives and a firewall, a cluster whose pods reach only what you allow, and secrets that are safe to keep in Git.

## Next steps

- [Run your first app](runbooks/add-an-app.md).
- [Give your apps names and HTTPS certificates](capabilities/dns-and-certificates.md), with public addresses from your provider.
- [Use more than one server](runbooks/start-with-several-servers.md).
- [See what else you can switch on](capabilities/README.md), such as Postgres, dashboards and CI runners.

If something didn't work, [Troubleshooting](troubleshooting/README.md) starts from what you see.
