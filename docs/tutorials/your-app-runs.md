# Your app runs

The quickstart left you with a cluster that follows your Git repository. Now you give it something worth running: Wiki.js, a wiki, with a Postgres database of its own. At the end you open it in your browser, write a page, and upgrade the wiki with a push.

You write two files. Run everything in your project's folder. In a new terminal, connect to the cluster first:

```sh
eval "$(autark8s cluster kubeconfig demo)"
```

## 1. Give the worker a disk

A database needs a disk that stays when its program restarts or is replaced. In `topology/clusters/demo.yaml`, add `data_disks` at the end of `demo-worker-1`:

```yaml
node_pools:
  workers:
    nodes:
      demo-worker-1:
        # leave the lines before this one as they are
        ip_last_octet: 11
        data_disks:
          data: { gib: 16 }
```

The cluster keeps 10 GiB of every such disk free, so 16 leaves enough for a database of 5.

The cluster also needs something that knows how to run Postgres. That is a program called CloudNativePG, one of the parts autark8s can add:

```sh
autark8s cluster component add demo infra:cloudnative-pg
```

Now change the machine. The command shows a long plan and asks first. The one thing it destroys is a small image with the worker's settings, which it makes again. The worker restarts to get its disk:

```sh
autark8s cluster sync demo
```

## 2. Run the database

Write `kubernetes/demo/apps/wiki-database.yaml`:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: wiki
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: wiki-internal
  namespace: wiki
spec:
  podSelector: {}
  policyTypes: [Ingress, Egress]
  ingress:
    - from:
        - podSelector: {}
  egress:
    - to:
        - podSelector: {}
---
apiVersion: postgresql.cnpg.io/v1
kind: Cluster
metadata:
  name: db-postgres
  namespace: wiki
spec:
  instances: 1
  storage:
    size: 5Gi
    storageClass: any-disk
```

It holds three things:

- **The Namespace** is a folder in the cluster for everything of the wiki.
- **The NetworkPolicy** lets the programs in that folder talk to each other. On your cluster, a program reaches only what you allow.
- **The Cluster** is the database: one Postgres, with 5 GiB of the new disk. Its `kind` says `Cluster` because it can have several copies; yours has one.

Add the file to the list in `kubernetes/demo/apps/kustomization.yaml`, which becomes `resources: [hello.yaml, wiki-database.yaml]`. Then push, and watch:

```sh
git add -A && git commit -m "Add the wiki's database" && git push
kubectl -n wiki get pods --watch
```

A pod is a running copy of a program. Nothing shows for the first minutes, while the cluster installs CloudNativePG. When `db-postgres-1` says `1/1` and `Running`, you have a Postgres. Press Ctrl-C to stop watching.

You never chose a password. CloudNativePG made one, and keeps it in the cluster in a Secret called `db-postgres-app`, with the address of the database.

## 3. Run the wiki

Write `kubernetes/demo/apps/wiki.yaml`:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: wiki
  namespace: wiki
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app: wiki
  template:
    metadata:
      labels:
        app: wiki
    spec:
      containers:
        - name: wiki
          image: ghcr.io/requarks/wiki:3.13.0
          env:
            - name: DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: db-postgres-app
                  key: uri
          readinessProbe:
            httpGet:
              path: /_ready
              port: 3000
          resources:
            requests:
              memory: 320Mi
```

A Deployment keeps a program running, and starts it again when it stops. From the top:

- **`strategy`** says how a new version replaces the old one: stop the old, then start the new. That leaves the wiki away for a moment, and the worker never needs room for two.
- **`image`** is the program and its version.
- **`env`** hands the wiki the address and password from the Secret, so neither is in your repository.
- **`readinessProbe`** is the page the cluster asks to learn whether the wiki is ready.
- **`resources`** keeps 320 MiB of the worker's memory for the wiki.

Add this file to the list as well, `resources: [hello.yaml, wiki-database.yaml, wiki.yaml]`, and push:

```sh
git add -A && git commit -m "Add the wiki" && git push
kubectl -n wiki get pods --watch
```

Within a few minutes a pod whose name starts with `wiki-` says `1/1`. Press Ctrl-C.

## 4. Open it

The wiki has no address yet, so nobody outside the cluster can reach it. This command makes a tunnel from your machine, for as long as it runs:

```sh
kubectl -n wiki port-forward deployment/wiki 3000:3000
```

Open <http://localhost:3000>. Log in as `admin@example.com` with the password `12345678`. The wiki asks for a new password at once.

Then choose **Create the homepage**, **Using the Visual Editor**, write something, and choose **Create Page**. Your page is in the database, on the disk from step 1.

## 5. Change it with a push

The wiki runs version 3.13.0, and 3.14.0 is out. The wiki itself doesn't know: the network policy keeps it from the internet, where it would look. In `kubernetes/demo/apps/wiki.yaml`, change the end of the `image` line to `3.14.0`. Then push from a second terminal, connected to the cluster like the first:

```sh
git add -A && git commit -m "Upgrade the wiki" && git push
kubectl -n wiki get pods --watch
```

Within a minute or two the old pod stops, which it may call `Error`, and a new one starts. When the new one says `1/1`, press Ctrl-C.

The tunnel led to the old pod. In the first terminal, end it with Ctrl-C if it still runs, and open a new one:

```sh
kubectl -n wiki port-forward deployment/wiki 3000:3000
```

Reload the browser. Your page is still there. The red tools at the top right open the administration area, and its dashboard says 3.14.0.

What the cluster runs is now in Git. What you write in the wiki is not: it is in the database, and nothing backs that up yet. Keep nothing there that you would miss.

## Where to go next

- [Run an app of your own](../runbooks/add-an-app.md).
- [Give a database backups and more copies](../capabilities/postgres.md).
- [Give your apps names and HTTPS certificates](../capabilities/dns-and-certificates.md).

If something didn't work, [Troubleshooting](../troubleshooting/README.md) starts from what you see.
