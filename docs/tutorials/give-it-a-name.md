# Give it a name

Your wiki runs, but the only way in is a tunnel from your own machine. Now it gets a name, such as `wiki.demo.example.com`, and a certificate your browser trusts, and you see how a name reaches an app. Steps 1 and 2 prepare the cluster, once for all its apps. Step 3 is the wiki's own.

You need the cluster from [Your app runs](your-app-runs.md), made with the dev platform [on your own machine](../runbooks/try-on-your-own-machine.md), which stands in for your provider here too. On Debian or Ubuntu, first [have your browser trust your sites](../runbooks/try-on-your-own-machine.md#on-debian-and-ubuntu-have-your-browser-trust-your-sites).

If the tunnel still runs, stop it with Ctrl-C. Run everything in your project's folder, and connect to the cluster first:

```sh
eval "$(autark8s cluster kubeconfig demo)"
```

## 1. Give the cluster an address

A name leads to an address, and your cluster has none for its apps yet. Providers sell extra addresses, and route them to your servers over a vSwitch, a network between them. Have the dev platform make one, and connect the server to it:

```sh
autark8s-dev vswitch create -n try --name public --vlan 4000 --gateway 198.51.100.33/28
autark8s-dev vswitch attach public host-1 -n try
```

Then tell your project about the network, and which of its addresses `demo` may use:

```sh
autark8s vswitch add public --vlan 4000 --cluster demo --subnet 198.51.100.32/28=198.51.100.33
autark8s vswitch address add public demo 198.51.100.34
```

Something has to answer at that address. Add the Gateway, the cluster's one front door, which passes each request on to the app it asks for by name:

```sh
autark8s cluster component add demo infra:envoy-gateway
```

Last, connect the server itself. This takes about six minutes. Halfway it shows what will change on the server, and asks. It warns that it keeps the old network, which the cluster's machines still use:

```sh
autark8s host configure host-1
```

## 2. Let the cluster make names and certificates

Two things write to your DNS: `autark8s`, for the cluster's own address, and the cluster, for the names of its apps. Each needs a key. This gives your project the dev platform's key, encrypted, without showing it:

```sh
autark8s-dev service show dns -n try --json |
  yq -p json -o json '.key | {"tsig_key_name": .name, "tsig_secret": .secret, "tsig_algorithm": .algorithm}' |
  autark8s dns provider add dev --driver rfc2136 --setting server=198.51.100.17 --set-infra --credentials - --apply
```

`dev` is your name for the provider, and `rfc2136` a standard way to change DNS records. `198.51.100.17` is the DNS server you set in `autark8s.yaml` when you made the project, and `yq` is one of the project's tools. Now the cluster's key. This asks before it writes:

```sh
autark8s cluster dns writer add demo dev --same-credentials
```

Here it is a copy of the same key. In production, give the cluster one that can only change its own names.

Certificates normally come from Let's Encrypt, which can't see names that exist only on your machine. The dev platform has a stand-in. Save its root certificate, which the cluster has to trust, and print its address:

```sh
mkdir -p trust
autark8s-dev ca show > trust/dev-platform.pem
autark8s-dev service show acme -n try
```

In `autark8s.yaml`, set `server` to the address after `Directory`, and add `ca_roots`:

```yaml
certificates:
  issuers:
    letsencrypt-dns01:
      acme:
        server: https://acme.try.u1000.autark8s.internal:8443/acme/acme/directory
        ca_roots: [trust/dev-platform.pem]
        # leave the other lines as they are
```

Now put these settings into the cluster's files, and move its machines to the new network. The sync lists what it will do and asks first. Under `Machines` it restarts both machines, `RESTART`, to put them on the new network. Nothing there says `DELETE`: the disks stay. The cluster is away for a few minutes while the machines restart:

```sh
autark8s cluster sync demo
```

## 3. Lead the name to the wiki

DNS leads the name to the Gateway. There the ListenerSet answers, with the Certificate, and the HTTPRoute passes the request to the Service, which finds the wiki. The NetworkPolicy lets it in.

Write `kubernetes/demo/apps/wiki-name.yaml`. The cluster fills in each `${...}`, so the name becomes `wiki.demo.<your domain>`:

```yaml
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: wiki-tls
  namespace: wiki
spec:
  secretName: wiki-tls
  dnsNames: ["wiki.${CLUSTER_NAME}.${DNS_DOMAIN}"]
  issuerRef:
    kind: ClusterIssuer
    name: ${CLUSTER_ISSUER}
---
apiVersion: gateway.networking.k8s.io/v1
kind: ListenerSet
metadata:
  name: wiki
  namespace: wiki
spec:
  parentRef:
    kind: Gateway
    name: public
    namespace: gateway
  listeners:
    - name: https
      protocol: HTTPS
      port: 443
      hostname: wiki.${CLUSTER_NAME}.${DNS_DOMAIN}
      tls:
        certificateRefs:
          - name: wiki-tls
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: wiki
  namespace: wiki
spec:
  parentRefs:
    - group: gateway.networking.k8s.io
      kind: ListenerSet
      name: wiki
  rules:
    - backendRefs:
        - name: wiki-web
          port: 3000
---
apiVersion: v1
kind: Service
metadata:
  name: wiki-web
  namespace: wiki
spec:
  selector:
    app: wiki
    autark8s.org/gateway-backend: "true"
  ports:
    - port: 3000
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: wiki-from-gateway
  namespace: wiki
spec:
  podSelector:
    matchLabels:
      app: wiki
      autark8s.org/gateway-backend: "true"
  policyTypes: [Ingress]
  ingress:
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: envoy-gateway-system
          podSelector:
            matchLabels:
              app.kubernetes.io/name: envoy
              app.kubernetes.io/component: proxy
              app.kubernetes.io/managed-by: envoy-gateway
      ports:
        - port: 3000
```

- **The Certificate** keeps the certificate in the Secret `wiki-tls`, and renews it before it expires.
- **The ListenerSet** has the Gateway answer for the name.
- **The HTTPRoute** also makes the DNS record: external-dns, which the sync added, writes one for each route.
- **The Service** finds the wiki by two labels. The second, which you add below, marks a pod the Gateway may reach.
- **The NetworkPolicy** opens the wiki to the Gateway's proxies, the pods that carry its traffic, in a namespace of their own.

Nothing is opened by accident: the namespace and the pod each need a label. In `wiki-database.yaml`, let the namespace use the Gateway:

```yaml
kind: Namespace
metadata:
  name: wiki
  labels:
    autark8s.org/gateway-attach: "true"
```

In `wiki.yaml`, let the Gateway reach the wiki's pod. Add the label under `template`, not under `selector`:

```yaml
template:
  metadata:
    labels:
      app: wiki
      autark8s.org/gateway-backend: "true"
```

Add the new file to the list in `kustomization.yaml`, `resources: [hello.yaml, wiki-database.yaml, wiki.yaml, wiki-name.yaml]`, and push:

```sh
git add -A && git commit -m "Give the wiki a name" && git push
kubectl -n wiki get certificate --watch
```

The cluster first installs the Gateway and external-dns, so the list stays empty for a few minutes, and the wiki restarts with its new label. When `wiki-tls` says `True` under `READY`, press Ctrl-C.

## 4. Open it by its name

Print the address, and open it in your browser. If the browser can't find it yet, wait a minute and try again:

```sh
echo "https://$(kubectl -n wiki get certificate wiki-tls -o jsonpath='{.spec.dnsNames[0]}')"
```

There is your wiki, with the page you wrote, and no tunnel. Before it signed the certificate, the authority wanted proof that the name is yours, so the cluster used its key to write a temporary record in DNS. The record that leads to the Gateway is another one.

Another app needs a file like `wiki-name.yaml` and the two labels. With a real provider and domain, only steps 1 and 2 differ.

## Where to go next

- [Run an app of your own](../runbooks/add-an-app.md).
- [Use your provider's addresses and DNS](../capabilities/dns-and-certificates.md).
- [Give a database backups and more copies](../capabilities/postgres.md).

If something didn't work, [Troubleshooting](../troubleshooting/README.md) starts from what you see.
