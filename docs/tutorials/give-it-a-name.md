# Give it a name

Your wiki runs, but the only way in is a tunnel from your own machine. Now it gets a name, such as `wiki.demo.example.com`, and a certificate your browser trusts. You will see how a name reaches an app.

You need the cluster from [Your app runs](your-app-runs.md), made with the dev platform [on your own machine](../runbooks/try-on-your-own-machine.md), which stands in for your provider here too. Run everything in your project's folder, and connect to the cluster first:

```sh
eval "$(autark8s cluster kubeconfig demo)"
```

## 1. Give the cluster an address

A name leads to an address, and your cluster has none for its apps yet: the server's own address only lets in what runs the server and the cluster. Providers sell extra addresses, and bring them to your servers over a private network, a vSwitch. Have the dev platform make one, and connect the server to it:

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

Last, connect the server itself. This takes about six minutes, and asks halfway. It warns that it keeps the old network, because your machines are still on it:

```sh
autark8s host configure host-1
```

## 2. Let the cluster make names and certificates

The cluster writes its own DNS records, so it needs a key to your DNS provider. This hands the dev platform's key to your project, encrypted, without showing it:

```sh
autark8s-dev service show dns -n try --json |
  yq -p json -o json '.key | {"tsig_key_name": .name, "tsig_secret": .secret, "tsig_algorithm": .algorithm}' |
  autark8s dns provider add dev --driver rfc2136 --setting server=198.51.100.17 --set-infra --credentials - --apply
```

`dev` is your name for the provider, and `rfc2136` is the driver: the small program that speaks to its kind of DNS server. Now give the cluster a key too. It asks before it writes:

```sh
autark8s cluster dns writer add demo dev --same-credentials
```

Here both use the same key. In production, make the cluster a key of its own that can change less.

Certificates normally come from Let's Encrypt, which can't see names that exist only on your machine. The dev platform has a stand-in. Save the root certificate it signs with, and print its address:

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

Now have autark8s write what follows from all this, and move the machines to the new network. It shows its plan and asks. The plan counts two things to destroy: the tasks that write the machines' settings, which then run again. The machines keep their disks, and the cluster is away for a few minutes while they restart:

```sh
autark8s cluster sync demo
```

## 3. Lead the name to the wiki

Write `kubernetes/demo/apps/wiki-name.yaml`:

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
          port: 80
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
    - port: 80
      targetPort: 3000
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
  policyTypes: [Ingress]
  ingress:
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: envoy-gateway-system
      ports:
        - port: 3000
```

The cluster fills in `${CLUSTER_NAME}`, `${DNS_DOMAIN}` and `${CLUSTER_ISSUER}`, so the name becomes `wiki.demo.` and your domain. From the top, this is the way from the name to the wiki:

- **The Certificate** asks for a certificate for the name, and keeps it in the Secret `wiki-tls`. The cluster renews it in time.
- **The ListenerSet** tells the Gateway to answer for the name, with that certificate.
- **The HTTPRoute** says where requests for the name go: to the Service. For each route the cluster also writes the DNS record, which leads the name to the Gateway's address.
- **The Service** is a fixed address inside the cluster for a pod that comes and goes. It finds the wiki by its labels.
- **The NetworkPolicy** lets the Gateway reach the wiki, which until now took traffic from its own namespace only.

The cluster has two locks of its own, so that no app is opened by accident, and you open them with two labels. In `wiki-database.yaml`, let the namespace use the Gateway:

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

The cluster first installs the Gateway and what writes the records, so the list stays empty for a few minutes, and the wiki restarts with its new label. When `wiki-tls` says `True` under `READY`, press Ctrl-C.

## 4. Open it by its name

Print the address, and open it in your browser. If the browser can't find it yet, wait a minute and try again:

```sh
echo "https://$(kubectl -n wiki get certificate wiki-tls -o jsonpath='{.spec.dnsNames[0]}')"
```

On Debian and Ubuntu, a browser warns until it knows the dev platform's root: [add it](../runbooks/try-on-your-own-machine.md#on-debian-and-ubuntu-have-your-browser-trust-your-sites) once.

There is your wiki, with the page you wrote, and no tunnel. The browser shows the connection as secure: the cluster proved to the certificate authority that it controls the name, by writing a record in DNS that only the holder of the key can write.

You made no record and no certificate by hand. Another app needs a file like `wiki-name.yaml` and the two labels, and the cluster does the rest. With a real provider and domain, only steps 1 and 2 differ, and you set them up once.

## Where to go next

- [Run an app of your own](../runbooks/add-an-app.md).
- [Use your provider's addresses and DNS](../capabilities/dns-and-certificates.md).
- [Give a database backups and more copies](../capabilities/postgres.md).

If something didn't work, [Troubleshooting](../troubleshooting/README.md) starts from what you see.
