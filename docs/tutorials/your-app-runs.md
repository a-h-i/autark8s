# Your app runs

The quickstart left you with a cluster that follows your Git repository. Now you give it something worth running: Wiki.js, a wiki, with a Postgres database of its own. At the end you open it in your browser, write a page, and upgrade the wiki with a push.

You write two files. Run everything in your project's folder. In a new terminal, connect to the cluster first:

```sh
eval "$(autark8s cluster kubeconfig demo)"
```

## 1. Give the worker a disk

A database needs a disk that stays when its container restarts or is replaced. In `topology/clusters/demo.yaml`, add `data_disks` at the end of `demo-worker-1`:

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

The cluster also needs something that knows how to run Postgres: CloudNativePG, one of the parts autark8s can add. This command asks, then only writes files; your next push installs it:

```sh
autark8s cluster component add demo infra:cloudnative-pg
```

Now change the machine. The command lists what it will do and asks first. Under `Machines` it makes the new disk and restarts the worker, `RESTART`, to give it the disk. Nothing there says `DELETE`: the worker keeps the disk it has:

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

- **The Namespace** keeps what belongs to the wiki together, apart from other apps.
- **The NetworkPolicy** lets the wiki's containers talk to each other: `podSelector: {}` means every pod in the namespace. What no policy allows is blocked, the internet included.
- **The Cluster** is the database: one Postgres, with 5 GiB of the new disk. `any-disk` is the storage class autark8s made for your data disks. The `kind` says `Cluster` because a database can have several copies; yours has one.

Add the file to the list in `kubernetes/demo/apps/kustomization.yaml`, which becomes `resources: [hello.yaml, wiki-database.yaml]`. Then push, and watch:

```sh
git add -A && git commit -m "Add the wiki's database" && git push
kubectl -n wiki get pods --watch
```

A pod is a running container, or a few that belong together. The list stays empty for a few minutes, while the cluster installs CloudNativePG. When `db-postgres-1` says `1/1` and `Running`, you have a Postgres. Press Ctrl-C to stop watching.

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

A Deployment keeps a container running, and finds its own by the label `app: wiki`. From the top:

- **`strategy`** says how a new version replaces the old one: stop the old, then start the new. The wiki is down for a moment, and the worker doesn't need memory for both.
- **`image`** is what to run, and which version.
- **`env`** hands the wiki the address and password from the Secret, so neither is in your repository.
- **`readinessProbe`** is the health check: the cluster asks this path whether the wiki is ready.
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

The wiki runs version 3.13.0, and 3.14.0 is out. Stop the tunnel with Ctrl-C. In `kubernetes/demo/apps/wiki.yaml`, change the end of the `image` line to `3.14.0`, and push:

```sh
git add -A && git commit -m "Upgrade the wiki" && git push
kubectl -n wiki get pods --watch
```

Within a minute or two the old pod stops and a new one starts. The old one may say `Error` as it stops, which is expected. When the new one says `1/1`, press Ctrl-C and open the tunnel again:

```sh
kubectl -n wiki port-forward deployment/wiki 3000:3000
```

Reload the browser. Your page is still there. The red tools at the top right open the administration area, and its dashboard says 3.14.0.

What the cluster runs is now in Git. What you write in the wiki is only in the database, and nothing backs that up yet, so don't keep anything there that you can't afford to lose.

## Where to go next

- [Give the wiki a name and a certificate](give-it-a-name.md), if you are on your own machine with the dev platform.
- [Run an app of your own](../runbooks/add-an-app.md).
- [Give a database backups and more copies](../capabilities/postgres.md).
- [Give your apps names and HTTPS certificates](../capabilities/dns-and-certificates.md), with public addresses from your provider.

If something didn't work, [Troubleshooting](../troubleshooting/README.md) starts from what you see.
