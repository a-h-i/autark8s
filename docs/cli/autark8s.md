# autark8s CLI

## autark8s

Create and maintain autark8s projects

**Synopsis**

Creates an autark8s project and adds its parts to it: hosts, clusters, vSwitches, components and admins. Starter files pass their schemas, and a command never replaces a file that exists: it stops instead. The project's shared files, such as `autark8s.yaml`, `.sops.yaml` and a cluster's `kustomization.yaml` files, it edits in place.

A command works on the nearest folder, from the working folder upwards, that holds `autark8s.yaml`. `--project` starts the search in another folder.

`autark8s init` pins this command in the project's `mise.toml` and the tools it runs in `.mise/autark8s.toml`, so `mise install` gives everyone on the project the same versions.

**Examples**

```text
  autark8s init infra
  autark8s --project infra host add epyc-7502 --address 198.51.100.13 --region fsn1.hetzner --cpus 64 --memory-mib 262144
```

**Options**

```text
  -h, --help             help for autark8s
      --project string   a folder inside the project to work on (default ".")
  -v, --version          version for autark8s
```

**SEE ALSO**

* [autark8s admin](#autark8s-admin)	 - Manage the project's admins
* [autark8s check](#autark8s-check)	 - Run the static checks on the project's files
* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project
* [autark8s dns](#autark8s-dns)	 - Say what serves the project's DNS
* [autark8s doctor](#autark8s-doctor)	 - Check that this workstation is ready to work on the project
* [autark8s hetzner](#autark8s-hetzner)	 - Manage Hetzner Robot resources and browse the Server Auction
* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts
* [autark8s init](#autark8s-init)	 - Make a folder an autark8s project
* [autark8s observability](#autark8s-observability)	 - Say where the project's telemetry and its alerts go
* [autark8s repo](#autark8s-repo)	 - Say where the project's repository is, and which SSH host keys its Git host has
* [autark8s secret](#autark8s-secret)	 - Make the project's secrets files, and keep them encrypted to the right keys
* [autark8s tofu](#autark8s-tofu)	 - Run OpenTofu in one of the project's roots
* [autark8s update](#autark8s-update)	 - Move the project to a newer release of autark8s
* [autark8s vswitch](#autark8s-vswitch)	 - Manage the project's vSwitches

## autark8s admin

Manage the project's admins

**Options**

```text
  -h, --help   help for admin
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s admin add](#autark8s-admin-add)	 - Add an admin's keys to the project
* [autark8s admin check](#autark8s-admin-check)	 - Check the admins' and the clusters' keys in the project
* [autark8s admin remove](#autark8s-admin-remove)	 - Remove an admin from the project

## autark8s admin add

Add an admin's keys to the project

**Synopsis**

Sets `admins.<name>.ssh_key` and `admins.<name>.age_key` in `autark8s.yaml`, as many as are given, and rewrites `.sops.yaml` when an age key is given. Give at least one of `--ssh` and `--age`; both keys are checked before either is written.

`--ssh` takes the key itself, as a `.pub` file holds it, or the path of that file: a path that does not end in `.pub` gets it, so the private key is never read. An SSH key may be Ed25519, ECDSA or `ssh-rsa` of at least 2048 bits. The key's comment is dropped; the name says whose it is. An admin has one key of each kind: a second key of the same person gets a name of its own.

`--age` takes the admin's age recipient, the public key `age-keygen -y` prints. The secrets that exist are re-encrypted to it, with the age key of the admin who runs the command; a file that admin cannot decrypt is named, and `autark8s secret sync`, run by an admin who can, re-encrypts it.

In a terminal, what is missing is asked for. Elsewhere the command fails and names everything that is missing.

```text
autark8s admin add <name> [flags]
```

**Examples**

```text
  autark8s admin add ada --ssh ~/.ssh/id_ed25519 --age age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p
  autark8s admin add bob --ssh "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
```

**Options**

```text
      --age string   the admin's age recipient
  -h, --help         help for add
      --ssh string   the admin's SSH public key, or the path of its file
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s admin](#autark8s-admin)	 - Manage the project's admins

## autark8s admin check

Check the admins' and the clusters' keys in the project

**Synopsis**

Reads the keys in `autark8s.yaml` and prints each admin or cluster whose key is not one `admin add` would write: a key that does not parse, has a comment (SSH), is an `ssh-rsa` key under 2048 bits, or is one another admin or cluster has. `--ssh` checks the admins' SSH keys, `--age` the admins' and clusters' age keys; with neither it checks both. It changes nothing, and fails when a key is wrong.

```text
autark8s admin check [flags]
```

**Examples**

```text
  autark8s admin check
  autark8s admin check --age
```

**Options**

```text
      --age    check the admins' and clusters' age keys
  -h, --help   help for check
      --ssh    check the admins' SSH keys
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s admin](#autark8s-admin)	 - Manage the project's admins

## autark8s admin remove

Remove an admin from the project

**Synopsis**

Removes `admins.<name>` from `autark8s.yaml`, with the admin's SSH key and age key, then rewrites `.sops.yaml` and re-encrypts every secret that is out of line with `autark8s.yaml`. A secret the admin could read gets a new data key. Run again after it was interrupted, it finishes the re-encryption, and exits 1 because the admin is already gone, as it does for any name `autark8s.yaml` doesn't have. The last admin with an age key is not removed.

```text
autark8s admin remove <name> [flags]
```

**Examples**

```text
  autark8s admin remove bob
```

**Options**

```text
  -h, --help   help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s admin](#autark8s-admin)	 - Manage the project's admins

## autark8s check

Run the static checks on the project's files

**Synopsis**

Runs every check on the project's files, in parallel, and prints `PASS`, `FAIL` or `NOT RUN` for each as it ends, then, in name order, what each failed check found. When a check did not pass, the last line names those that failed and those not run. It changes nothing, and needs no age key and no cluster. `NOT RUN` is a check that found no fault but could not read all it should, with the reason; the command then fails too. When nothing was printed for 10 seconds, it names the checks that still run.

Each cluster on Flux is checked with the platform's files of the release it pins, verified and pulled once into `~/.cache/autark8s/`. Of the built-in checks, only those that read these files wait for them.

These checks need the network, and the others none:

- Those that read a cluster's files, until its release is in the cache: `alert-rules`, `alertmanager-config`, `alloy-syntax`, `certificate-issuers`, `helm-values-refs`, `kustomize`, `lb-pools` and `substitution`. They ask `api.github.com`, `ghcr.io` and Sigstore.
- `kustomize` and `lb-pools`, for schemas from `raw.githubusercontent.com`, until they are in `.cache/kubeconform`.
- `tofu-validate`, on every run: the OpenTofu modules, which are not cached, from `ghcr.io`, and the providers, cached in `.cache/tofu-providers`, from `registry.opentofu.org` and `github.com`.

A download that does not arrive is given up on after a limit, and its check is `NOT RUN`.

`--only` runs only the named checks; `--skip` then leaves the named ones out. A check is a file `<name>.sh` that defines `check_<name>` (`-` becomes `_`); `--checks` adds those of a folder. Those wait for the clusters' files too, and one that finds no fault while some are missing is `NOT RUN`, whether it reads them or not.

```text
autark8s check [flags]
```

**Examples**

```text
  autark8s check
  autark8s check --only topology-schema --only host-capacity
```

**Options**

```text
      --checks stringArray   add the checks of this folder
  -h, --help                 help for check
      --only stringArray     run only this check
      --root string          check this folder, which need not be a project: with its own tools when it is one, else the project's (the project)
      --skip stringArray     leave this check out
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects

## autark8s cluster

Add a cluster, reach it, and bring it in line with the project

**Options**

```text
  -h, --help   help for cluster
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s cluster add](#autark8s-cluster-add)	 - Add a cluster: its files, its keys and its secrets
* [autark8s cluster bootstrap](#autark8s-cluster-bootstrap)	 - Install what a new cluster needs before Flux can run, and hand it to Flux
* [autark8s cluster component](#autark8s-cluster-component)	 - Add the platform's optional parts to a cluster
* [autark8s cluster dns](#autark8s-cluster-dns)	 - Say how a cluster writes its DNS
* [autark8s cluster issuer](#autark8s-cluster-issuer)	 - Change which certificate issuers a cluster runs
* [autark8s cluster kubeconfig](#autark8s-cluster-kubeconfig)	 - Make a kubeconfig and print the line to export
* [autark8s cluster patch](#autark8s-cluster-patch)	 - Add the cluster's own Talos config patches
* [autark8s cluster prove](#autark8s-cluster-prove)	 - Prove, by reading a cluster and changing nothing, that it works as the topology says
* [autark8s cluster runtime-folder](#autark8s-cluster-runtime-folder)	 - Print the folder in memory that holds a cluster's files
* [autark8s cluster signal](#autark8s-cluster-signal)	 - Change what a cluster sends as telemetry
* [autark8s cluster snapshot](#autark8s-cluster-snapshot)	 - Take a snapshot of a cluster's etcd, check one, open one, and restore one
* [autark8s cluster sync](#autark8s-cluster-sync)	 - Bring a cluster in line with its topology
* [autark8s cluster talosconfig](#autark8s-cluster-talosconfig)	 - Make a talosconfig and print its path
* [autark8s cluster tofu](#autark8s-cluster-tofu)	 - Run OpenTofu in a cluster's root
* [autark8s cluster upgrade](#autark8s-cluster-upgrade)	 - Upgrade a cluster's Kubernetes to the version of its topology file

## autark8s cluster add

Add a cluster: its files, its keys and its secrets

**Synopsis**

Writes every part of a new cluster: `topology/clusters/<name>.yaml` with one control plane node on the first host; `talos/<name>/` with its patch folders, its Talos secrets and the Kubernetes CA certificate; `tofu/clusters/<name>/`, the OpenTofu root, with its state passphrase; and `kubernetes/<name>/`, the cluster's Flux entry pinned to the platform's release, with the files `autark8s cluster sync` renders from the topology. It makes the cluster's age key and Flux deploy key into `talos/<name>/bootstrap.sops.yaml`, sets `clusters.<name>.age_key` in `autark8s.yaml` and rewrites `.sops.yaml`, so the cluster can decrypt its own secrets under `kubernetes/<name>/`.

Every secret is made in memory and encrypted to the admins; none is printed. A cluster that has any part already is refused, and a run that fails leaves nothing behind.

In a project whose ingest is another of its clusters, the new one gets its password for it, as `autark8s cluster sync` makes it.

The OpenTofu state is kept where the `--state-s3-*` flags say, all three together, or else where `state.default` in `autark8s.yaml` says. The first cluster's state becomes the default when the project has none.

The state bucket's credentials are left empty in `backend.sops.yaml`, and the command prints how to fill them in.

Without `--modules` and `--tag` it takes this CLI's release. Given the modules on `ghcr.io` by `?tag=`, it verifies their signature with `cosign` and writes the sources by `?digest=`. It pins autark8s's own Kubernetes artifact by its verified digest too; one on a mirror or of a fork needs `--digest`.

The root makes no DNS: `autark8s cluster sync` makes the cluster's zone and API record from `dns` in `autark8s.yaml`, and without it the root only outputs the records.

Without `--api-hostname` the API's name is `k8s.<name>.<dns.infra.zone>`.

In a terminal, what is missing is asked for, and a blank answer to the API's name takes that one. Elsewhere the API's name takes it, and the command fails and names everything else that is missing.

```text
autark8s cluster add <name> [flags]
```

**Examples**

```text
  autark8s cluster add production --host xeon-w2145 --host ryzen-8700 --api-hostname k8s.production.infra.example.com
  autark8s cluster add ci --host xeon-w2145 --api-hostname k8s.ci.infra.example.com \
    --state-s3-bucket example-tofu-state --state-s3-endpoint https://s3.region-1.example.com --state-s3-region region-1
```

**Options**

```text
      --api-hostname string         the DNS name of the cluster's API (default: k8s.<name>.<dns.infra.zone>)
      --artifact string             the oci:// address of the platform's Kubernetes artifact; by default this CLI's release, on ghcr.io
      --data string                 the data the cluster may hold: internal or customer (default "internal")
      --digest string               the platform release's digest (sha256:...); needed with --artifact, by default the verified digest of autark8s's own release
  -h, --help                        help for add
      --host strings                a host the cluster may run VMs on; repeat it, the first gets the control plane node
      --id int                      the cluster's ID, 1 to 127 (default: the lowest no cluster has)
      --insecure                    the platform's registry has no TLS
      --kubernetes-version string   the Kubernetes version (default "v1.37.4")
      --modules string              where the autark8s modules are: an oci:// address of the module package, with ?tag=<release> for one release, or a folder (an absolute one is written relative to the cluster's OpenTofu root); by default this CLI's release, on ghcr.io (default "oci://ghcr.io/a-h-i/autark8s/tofu?tag=@AUTARK8S_TAG@")
      --state-s3-bucket string      the S3-compatible bucket that holds the cluster's OpenTofu state (default: state.default.s3 in autark8s.yaml)
      --state-s3-endpoint string    the https URL of the bucket's S3 endpoint
      --state-s3-region string      the bucket's region
      --storage-pool string         the first host's volume group for the node's disk (default "vms")
      --tag string                  the platform release's tag; by default this CLI's
      --talos-version string        the Talos version (default "v1.15.0")
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project

## autark8s cluster bootstrap

Install what a new cluster needs before Flux can run, and hand it to Flux

**Synopsis**

Installs, in this order, what Flux can't install itself:

- `cni`: Cilium, then waits until every node is Ready;
- `security`: the cluster's security policies, which give pods DNS and the API server under default deny;
- `flux`: the Flux Operator, Flux's Secrets and the FluxInstance, which syncs the cluster from `repo.url` in `autark8s.yaml`.

All of it is built from the files Flux applies, at the platform release `kubernetes/<cluster>/<cluster>.autark8s.yaml` pins, verified and pulled once into your cache. A phase leaves alone what Flux manages already, so the command can run again. `--only security` is the exception: it always applies the policies, for a cluster whose DNS or API server access is cut off, so that Flux can't apply the fix.

Flux checks the repository's host with the SSH host keys of `repo.known_hosts`, or, for github.com without any, with GitHub's keys from this release. For another host without a key the command stops before it reaches the cluster: `autark8s repo host-keys` fetches them. The keys are added to the Secret `flux-system`, whose other keys stay.

In a terminal it shows what it would do and asks; elsewhere it changes nothing without `--apply`. It needs your age key, and waits up to 5 minutes for the cluster's API.

```text
autark8s cluster bootstrap <cluster> [flags]
```

**Examples**

```text
  autark8s cluster bootstrap ci
  autark8s cluster bootstrap ci --only security --apply
```

**Options**

```text
      --apply         make the change without asking; outside a terminal the change is made only with it
  -h, --help          help for bootstrap
      --only string   run one phase: cni, security or flux
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project

## autark8s cluster component

Add the platform's optional parts to a cluster

**Options**

```text
  -h, --help   help for component
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project
* [autark8s cluster component add](#autark8s-cluster-component-add)	 - Add an optional part of the platform to a cluster

## autark8s cluster component add

Add an optional part of the platform to a cluster

**Synopsis**

Adds the component's entries to the cluster's `kustomization.yaml` files under `kubernetes/<cluster>/`, keeping what is there. An app also gets a folder of starter files under `kubernetes/<cluster>/apps/`, which the cluster owns from then on. A cluster that already has the component is left as it is.

Secrets are not written: the command says which files to add and which values to change. LGTM is not added here: it comes with the project's ingest, which `autark8s observability set --cluster <cluster>` states.

Components:

- `app:arc-runners`: GitHub Actions runner scale sets, a lite and a heavy one
- `app:buildkit`: BuildKit: image builds for the runners, with a cache on a volume
- `app:forgejo`: Forgejo: a git forge, with its Postgres database and the database's backups
- `app:radar`: Radar: a view of the cluster's resources and their health, behind single sign-on
- `app:zot`: Zot: a pull-through cache of the registries the cluster pulls from
- `infra:actions-runner-controller`: Actions Runner Controller: the controller for GitHub Actions runner sets, with its metrics
- `infra:cloudnative-pg`: CloudNativePG: the Postgres operator, with its clusters' metrics and alerts
- `infra:envoy-gateway`: Envoy Gateway: the cluster's Gateway for HTTPS routes, on addresses from its load-balancer pool
- `infra:external-secrets`: External Secrets Operator, with its alerts
- `infra:image-automation`: Flux image automation: Flux commits new image tags to the project's repository
- `infra:openbao`: OpenBao: a secret store on Raft, unsealed through KMIP, with daily snapshots and its alerts

```text
autark8s cluster component add <cluster> <component> [flags]
```

**Examples**

```text
  autark8s cluster component add production infra:envoy-gateway
  autark8s cluster component add production app:zot
```

**Options**

```text
  -h, --help   help for add
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster component](#autark8s-cluster-component)	 - Add the platform's optional parts to a cluster

## autark8s cluster dns

Say how a cluster writes its DNS

**Options**

```text
  -h, --help   help for dns
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project
* [autark8s cluster dns add](#autark8s-cluster-dns-add)	 - Give a cluster's apps names in a zone
* [autark8s cluster dns list](#autark8s-cluster-dns-list)	 - Show the zones each cluster writes
* [autark8s cluster dns remove](#autark8s-cluster-dns-remove)	 - Stop a cluster writing a zone
* [autark8s cluster dns writer](#autark8s-cluster-dns-writer)	 - Give a cluster what it writes its zones with

## autark8s cluster dns add

Give a cluster's apps names in a zone

**Synopsis**

Adds `<zone>` to `dns.app_zones` in the cluster's topology file, and writes no file that follows from it. A zone that `dns.zones` in `autark8s.yaml` lacks is added there too, as `autark8s dns zone add` does, with its `--parent` when you give one; comments and layout of the changed files may change.

When the cluster has no writer at the zone's provider, the command makes it, as `autark8s cluster dns writer add` does: `--writer`, `--credentials` and `--same-credentials` are that command's. A writer file that is there is not asked about, and is replaced only when `--credentials` or `--same-credentials` is given.

`--provider` is needed for a new zone when the project has several. A zone that the project states needs neither `--provider` nor `--parent`.

It refuses a provider the project does not have, which `autark8s dns provider add` adds, a zone that is stated with another provider or parent, `--parent` when the provider's driver can't make zones, and `--writer` when it can't grant one its zones. `cluster sync` judges the rest of the cluster's DNS.

It shows everything it would write before it asks. In a terminal it asks for what is missing, but with `--apply` not for a parent: a new zone then gets the one `--parent` names, or none. Elsewhere it writes nothing without `--apply`. It changes nothing at the provider. Then run `autark8s cluster sync <cluster>`, which makes a zone that has a parent, grants the writer its zones and writes the files that follow, and commit and push.

```text
autark8s cluster dns add <cluster> <zone> [flags]
```

**Examples**

```text
  autark8s cluster dns add ci apps.example.com
  autark8s cluster dns add ci apps.example.com --parent example.com --credentials writer.yaml
  secret-tool lookup dns ci | autark8s cluster dns add ci apps.example.com --provider main --credentials - --apply
  autark8s cluster dns add ci staging.example.com --apply
```

**Options**

```text
      --apply                make the change without asking; outside a terminal the change is made only with it
      --credentials string   the file with the credentials as one JSON or YAML mapping, or - to read it from stdin; left out, a terminal asks for them
  -h, --help                 help for add
      --parent string        the zone above a new zone that sync delegates it from, such as example.com
      --provider string      the entry of dns.providers that serves a new zone; needed when the project has several
      --same-credentials     copy the project's own credentials for the provider
      --writer string        the identity that sync grants the cluster's zones to, in the form the driver takes
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster dns](#autark8s-cluster-dns)	 - Say how a cluster writes its DNS

## autark8s cluster dns list

Show the zones each cluster writes

**Synopsis**

Shows each zone that every cluster, or one cluster, writes: its own name under the project's domain (`infra`) and the zones of its `dns.app_zones` (`app`), with the provider, the writer's file and the identity that `dns.writers` states. It reads the project's files, decrypts nothing, reaches no provider and changes nothing.

```text
autark8s cluster dns list [cluster] [flags]
```

**Examples**

```text
  autark8s cluster dns list
  autark8s cluster dns list ci
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster dns](#autark8s-cluster-dns)	 - Say how a cluster writes its DNS

## autark8s cluster dns remove

Stop a cluster writing a zone

**Synopsis**

Takes `<zone>` out of `dns.app_zones` in the cluster's topology file, and writes no other file. When the cluster then writes no zone at the zone's provider, its `dns.writers` entry there goes too; the writer's credentials stay, and `autark8s cluster dns writer remove` takes them out. The zone stays in `autark8s.yaml`, and `autark8s dns zone remove` takes it out. Comments and layout of the topology file may change.

It deletes nothing at the provider: it names the zone, the records and the grant that stay there. A zone the cluster does not name is said and left.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which says what stops and writes the files that follow, and commit and push. Until then the cluster stays as it was.

```text
autark8s cluster dns remove <cluster> <zone> [flags]
```

**Examples**

```text
  autark8s cluster dns remove ci apps.example.com
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster dns](#autark8s-cluster-dns)	 - Say how a cluster writes its DNS

## autark8s cluster dns writer

Give a cluster what it writes its zones with

**Options**

```text
  -h, --help   help for writer
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster dns](#autark8s-cluster-dns)	 - Say how a cluster writes its DNS
* [autark8s cluster dns writer add](#autark8s-cluster-dns-writer-add)	 - Give a cluster its DNS writer at a provider, or replace its credentials
* [autark8s cluster dns writer list](#autark8s-cluster-dns-writer-list)	 - Show the DNS writers of each cluster
* [autark8s cluster dns writer remove](#autark8s-cluster-dns-writer-remove)	 - Take a cluster's DNS writer at a provider out

## autark8s cluster dns writer add

Give a cluster its DNS writer at a provider, or replace its credentials

**Synopsis**

Writes the credentials that external-dns and the certificates' DNS-01 solver of the cluster use at the provider to `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`, encrypted, and no file that follows from it. A file that is there is replaced, also one made by hand. The provider can be left out when the cluster writes its zones at one alone.

The provider's driver says which credentials it takes. In a terminal the command asks for them, and does not show them as you type. `--credentials` takes them as one JSON or YAML mapping of the driver's names to values, from a file or from stdin. `--same-credentials` copies the project's own, which needs an admin's age key; in production give a cluster credentials of its own, with fewer rights.

`--writer` states the identity that sync grants the cluster's zones to, in `dns.writers` of the topology file, whose comments and layout may change. Leave it out for a writer that has its rights already, and for a Route 53 role. With only `--writer`, a cluster that has its credentials keeps them, and the driver can be one too old to say what it takes.

It refuses a provider that the cluster writes no zone at, an identity for a driver that can't grant one its zones, and new credentials with a driver too old to say what it takes. It does not ask the provider whether the credentials work.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. For a new writer or identity, then run `autark8s cluster sync <cluster>`, which writes the files that follow and grants the identity its zones, and commit and push. New credentials alone, for a writer the cluster runs with, need no sync, unless its identity or the provider's driver changed since the last one: commit and push, and Flux applies them.

```text
autark8s cluster dns writer add <cluster> [<provider>] [flags]
```

**Examples**

```text
  autark8s cluster dns writer add ci main
  autark8s cluster dns writer add ci main --credentials writer.yaml
  secret-tool lookup dns ci | autark8s cluster dns writer add ci main --credentials - --apply
  autark8s cluster dns writer add ci main --writer arn:aws:iam::123456789012:user/autark8s-ci
```

**Options**

```text
      --apply                make the change without asking; outside a terminal the change is made only with it
      --credentials string   the file with the credentials as one JSON or YAML mapping, or - to read it from stdin; left out, a terminal asks for them
  -h, --help                 help for add
      --same-credentials     copy the project's own credentials for the provider
      --writer string        the identity that sync grants the cluster's zones to, in the form the driver takes
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster dns writer](#autark8s-cluster-dns-writer)	 - Give a cluster what it writes its zones with

## autark8s cluster dns writer list

Show the DNS writers of each cluster

**Synopsis**

Shows, for every cluster or one cluster, each provider it writes a zone at: whether the writer's file is there, the identity that `dns.writers` states and the zones the cluster writes with it. With a driver that can't make zones, the writer holds rights on the whole domain. For a missing file it names the command that makes it. A writer that is left at a provider where the cluster writes no zone is listed too. It reads the project's files, decrypts nothing, reaches no provider and changes nothing.

```text
autark8s cluster dns writer list [cluster] [flags]
```

**Examples**

```text
  autark8s cluster dns writer list
  autark8s cluster dns writer list ci
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster dns writer](#autark8s-cluster-dns-writer)	 - Give a cluster what it writes its zones with

## autark8s cluster dns writer remove

Take a cluster's DNS writer at a provider out

**Synopsis**

Removes `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml` and the cluster's `dns.writers` entry for the provider, and changes nothing that follows from them. Comments and layout of the topology file may change.

A cluster that still writes zones at the provider keeps them in `dns.app_zones`, and its external-dns and its certificates for them stop once the sync has run and its files are pushed. `autark8s cluster dns writer add` gives it a writer again, also one with another identity or none.

It deletes nothing at the provider: revoke the credentials and grants there. It does not ask the provider anything.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which says what stops and writes the files that follow, and commit and push. Run the sync before the push: `kustomization.yaml` in that folder lists the file until then, so Flux can't build the cluster's controllers, and keeps what runs as it is.

```text
autark8s cluster dns writer remove <cluster> <provider> [flags]
```

**Examples**

```text
  autark8s cluster dns writer remove ci main
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster dns writer](#autark8s-cluster-dns-writer)	 - Give a cluster what it writes its zones with

## autark8s cluster issuer

Change which certificate issuers a cluster runs

**Options**

```text
  -h, --help   help for issuer
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project
* [autark8s cluster issuer add](#autark8s-cluster-issuer-add)	 - Run more certificate issuers in a cluster
* [autark8s cluster issuer default](#autark8s-cluster-issuer-default)	 - Choose the certificate issuer of a cluster's apps
* [autark8s cluster issuer list](#autark8s-cluster-issuer-list)	 - Show which certificate issuers each cluster states that it runs
* [autark8s cluster issuer remove](#autark8s-cluster-issuer-remove)	 - Stop running certificate issuers in a cluster

## autark8s cluster issuer add

Run more certificate issuers in a cluster

**Synopsis**

Adds the issuers to `certificates.issuers` in the cluster's topology file, after those it lists, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. An issuer is `selfsigned`, or one that `certificates.issuers` in `autark8s.yaml` declares. Another name is refused.

An issuer the file lists already is named and left. An issuer that `autark8s.yaml` declares waits until the cluster has the credentials of a DNS writer, which `autark8s cluster issuer list` shows. The only issuer of a cluster is the default of its apps. When another one joins it, the command also states it as `certificates.default_issuer`, so it stays the default.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which writes the files that follow and says what they do, and commit and push. Until then the cluster stays as it was, and `autark8s check` names the files that don't follow yet.

```text
autark8s cluster issuer add <cluster> <issuer>... [flags]
```

**Examples**

```text
  autark8s cluster issuer add ci selfsigned
  autark8s cluster issuer add ci letsencrypt-dns01 --apply
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for add
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster issuer](#autark8s-cluster-issuer)	 - Change which certificate issuers a cluster runs

## autark8s cluster issuer default

Choose the certificate issuer of a cluster's apps

**Synopsis**

States the issuer as `certificates.default_issuer` in the cluster's topology file, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. Apps whose certificate names `${CLUSTER_ISSUER}` get it, such as Forgejo, LGTM and Radar.

The cluster need not list the issuer, since it can be a `ClusterIssuer` of your own. The command then says so, and `autark8s check` looks for it. It warns when `selfsigned` becomes the default of the cluster that receives the telemetry.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which writes the files that follow and says what they do, and commit and push. Until then the cluster stays as it was, and `autark8s check` names the files that don't follow yet.

```text
autark8s cluster issuer default <cluster> <issuer> [flags]
```

**Examples**

```text
  autark8s cluster issuer default ci selfsigned
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for default
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster issuer](#autark8s-cluster-issuer)	 - Change which certificate issuers a cluster runs

## autark8s cluster issuer list

Show which certificate issuers each cluster states that it runs

**Synopsis**

Shows what is stated: the issuers each cluster lists in `certificates.issuers` of its topology file, or those of one cluster, the default of its apps, and why an issuer waits, such as for the credentials of a DNS writer. After a change that no sync has carried out yet, `autark8s check` names the files that don't follow. It reads the project's files and no cluster, and changes nothing.

```text
autark8s cluster issuer list [cluster] [flags]
```

**Examples**

```text
  autark8s cluster issuer list
  autark8s cluster issuer list ci
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster issuer](#autark8s-cluster-issuer)	 - Change which certificate issuers a cluster runs

## autark8s cluster issuer remove

Stop running certificate issuers in a cluster

**Synopsis**

Takes the issuers out of `certificates.issuers` in the cluster's topology file, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. An issuer is `selfsigned`, or one that `certificates.issuers` in `autark8s.yaml` declares.

An issuer the file does not list is named and left, and one that it lists can go also when `autark8s.yaml` no longer declares it. Without its last issuer the list stays as `[]`. When `certificates.default_issuer` names what goes, the setting goes with it, and an issuer that is left alone is the default. While several are left the command refuses: choose another default first, with `autark8s cluster issuer default`. After the sync, `autark8s check` names each certificate that asks for an issuer the cluster does not run.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which writes the files that follow and says what they do, and commit and push. Until then the cluster stays as it was, and `autark8s check` names the files that don't follow yet.

```text
autark8s cluster issuer remove <cluster> <issuer>... [flags]
```

**Examples**

```text
  autark8s cluster issuer remove ci letsencrypt-dns01
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster issuer](#autark8s-cluster-issuer)	 - Change which certificate issuers a cluster runs

## autark8s cluster kubeconfig

Make a kubeconfig and print the line to export

**Synopsis**

Fetches an admin kubeconfig through the hosts' API proxy and writes it as `kubeconfig` in the cluster's runtime folder (`autark8s cluster runtime-folder`), which only you can read. Its certificate lasts 12 hours. It needs your age key. While the API doesn't answer, it tries again for up to 5 minutes. When it fails, with or without `--oidc`, it prints `export KUBECONFIG=/dev/null`, so the `eval` leaves the shell on no cluster.

With `--oidc`, writes a kubeconfig that signs in through the OpenID Connect provider in `talos/oidc.yaml`, with kubelogin, to `autark8s/<project-name>/<path-hash>/<cluster>/kubeconfig-oidc` under `${XDG_CONFIG_HOME:-~/.config}`, so each project's folder has its own. It holds no secret and needs no age key.

```text
autark8s cluster kubeconfig <cluster> [flags]
```

**Examples**

```text
  eval "$(autark8s cluster kubeconfig ci)"
  eval "$(autark8s cluster kubeconfig ci --oidc)"
```

**Options**

```text
  -h, --help   help for kubeconfig
      --oidc   sign in through the project's OpenID Connect provider instead
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project

## autark8s cluster patch

Add the cluster's own Talos config patches

**Options**

```text
  -h, --help   help for patch
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project
* [autark8s cluster patch add](#autark8s-cluster-patch-add)	 - Add a Talos config patch, for every node, a role, a node pool or one node

## autark8s cluster patch add

Add a Talos config patch, for every node, a role, a node pool or one node

**Synopsis**

Writes a Talos config patch that changes nothing until you edit it, in the cluster's `talos/<cluster>/patches/`: `all/<name>.yaml` for every node, `<role>/<name>.yaml` with `--role controlplane` or `--role worker`, `pools/<pool>/<name>.yaml` with `--pool`, or `nodes/<vm>.yaml` with `--node <vm>`, which takes no name. The role, pool or node must be in `topology/clusters/<cluster>.yaml`. A patch that exists is left as it is.

https://autark8s.org/docs/latest/project/talos/ says what a patch holds and in which order they apply.

```text
autark8s cluster patch add <cluster> [<name>] [flags]
```

**Examples**

```text
  autark8s cluster patch add ci sysctls
  autark8s cluster patch add ci kubelet --role worker
  autark8s cluster patch add ci runners-disk --pool runners
  autark8s cluster patch add ci --node ci-services
```

**Options**

```text
  -h, --help          help for add
      --node string   for the one VM of that name
      --pool string   for every node of the node pool
      --role string   for every node of the role: controlplane or worker
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster patch](#autark8s-cluster-patch)	 - Add the cluster's own Talos config patches

## autark8s cluster prove

Prove, by reading a cluster and changing nothing, that it works as the topology says

**Options**

```text
  -h, --help   help for prove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project
* [autark8s cluster prove public-reply](#autark8s-cluster-prove-public-reply)	 - Prove that a public address answers on the node NIC

## autark8s cluster prove public-reply

Prove that a public address answers on the node NIC

**Synopsis**

Finds the Cilium L2 lease holder of the address `<hostname>` resolves to, and the nodes that run the Service's ready endpoints, which reply directly under Cilium's DSR. Captures 10 s on each one's `enp1s0` (node NIC) and `enp2s0` (way-out NIC) with `talosctl pcap` while curling the hostname, and prints `PASS` when the SYN reaches the lease holder, every reply on an `enp1s0` goes to the MAC the SYN came from, and no `enp2s0` saw the address. Otherwise it prints one line naming what failed and exits 1.

It reaches the cluster with an admin kubeconfig and a talosconfig whose certificate lasts an hour, made for this run and removed after it, so it needs your age key. Changes nothing on the cluster.

```text
autark8s cluster prove public-reply <cluster> <hostname> [flags]
```

**Examples**

```text
  autark8s cluster prove public-reply ci grafana.example.org
```

**Options**

```text
  -h, --help   help for public-reply
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster prove](#autark8s-cluster-prove)	 - Prove, by reading a cluster and changing nothing, that it works as the topology says

## autark8s cluster runtime-folder

Print the folder in memory that holds a cluster's files

**Synopsis**

Prints the path of the cluster's runtime folder, where the commands write its decrypted files, and makes the folder, which only you can read, when it is missing. It needs no age key.

The runtime folder is in memory: `XDG_RUNTIME_DIR` on tmpfs; on macOS, `XDG_RUNTIME_DIR` on a RAM disk, else the RAM disk at `/Volumes/autark8s-runtime`, which it makes when it is missing.

```text
autark8s cluster runtime-folder <cluster> [flags]
```

**Examples**

```text
  folder="$(autark8s cluster runtime-folder ci)" &&
    ls -l "$folder"
```

**Options**

```text
  -h, --help   help for runtime-folder
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project

## autark8s cluster signal

Change what a cluster sends as telemetry

**Options**

```text
  -h, --help   help for signal
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project
* [autark8s cluster signal add](#autark8s-cluster-signal-add)	 - Send more signals from a cluster
* [autark8s cluster signal list](#autark8s-cluster-signal-list)	 - Show what each cluster states that it sends as telemetry
* [autark8s cluster signal remove](#autark8s-cluster-signal-remove)	 - Stop sending signals from a cluster

## autark8s cluster signal add

Send more signals from a cluster

**Synopsis**

Adds the signals to `telemetry.signals` in the cluster's topology file, after those it lists, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. The signals are `metrics`, `logs`, `audit` and `traces`.

A signal the file lists already is named and left. The cluster runs Alloy once the project states an ingest, and the command says when it states none. It refuses to change the list of a cluster whose own kustomization lists Alloy, since the list decides nothing there.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which writes the files that follow and says what they do, and commit and push. Until then the cluster stays as it was, and `autark8s check` names the files that don't follow yet.

```text
autark8s cluster signal add <cluster> <signal>... [flags]
```

**Examples**

```text
  autark8s cluster signal add ci traces
  autark8s cluster signal add ci metrics logs --apply
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for add
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster signal](#autark8s-cluster-signal)	 - Change what a cluster sends as telemetry

## autark8s cluster signal list

Show what each cluster states that it sends as telemetry

**Synopsis**

Shows what is stated: the signals each cluster lists in `telemetry.signals` of its topology file, or those of one cluster, and why a cluster sends nothing. After a change that no sync has carried out yet, `autark8s check` names the files that don't follow. It reads the project's files and no cluster, and changes nothing.

```text
autark8s cluster signal list [cluster] [flags]
```

**Examples**

```text
  autark8s cluster signal list
  autark8s cluster signal list ci
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster signal](#autark8s-cluster-signal)	 - Change what a cluster sends as telemetry

## autark8s cluster signal remove

Stop sending signals from a cluster

**Synopsis**

Takes the signals out of `telemetry.signals` in the cluster's topology file, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. The signals are `metrics`, `logs`, `audit` and `traces`.

A signal the file does not list is named and left. Without its last signal the cluster runs no Alloy after the sync, and its alert rules are no longer synced; the list stays as `[]`, and the credential file stays in the project. The command stops before it asks when an addition of the cluster's own needs what would go: anything of its own for Alloy with the last signal, or a filter in a `traces-drop.alloy` file of its own with `traces`. `autark8s check` finds a filter it does not see, such as one in a patch. It refuses to change the list of a cluster whose own kustomization lists Alloy, since the list decides nothing there.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which writes the files that follow and says what they do, and commit and push. Until then the cluster stays as it was, and `autark8s check` names the files that don't follow yet.

```text
autark8s cluster signal remove <cluster> <signal>... [flags]
```

**Examples**

```text
  autark8s cluster signal remove ci audit
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster signal](#autark8s-cluster-signal)	 - Change what a cluster sends as telemetry

## autark8s cluster snapshot

Take a snapshot of a cluster's etcd, check one, open one, and restore one

**Options**

```text
  -h, --help   help for snapshot
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project
* [autark8s cluster snapshot decrypt](#autark8s-cluster-snapshot-decrypt)	 - Write the plain snapshot beside an encrypted one
* [autark8s cluster snapshot restore](#autark8s-cluster-snapshot-restore)	 - Start a cluster's etcd from a snapshot, on a control plane whose etcd waits
* [autark8s cluster snapshot take](#autark8s-cluster-snapshot-take)	 - Save etcd's whole state in an encrypted file, in the current folder
* [autark8s cluster snapshot verify](#autark8s-cluster-snapshot-verify)	 - Check that a snapshot is whole and the cluster's own, before a restore

## autark8s cluster snapshot decrypt

Write the plain snapshot beside an encrypted one

**Synopsis**

Decrypts and decompresses a snapshot that `autark8s cluster snapshot take` or `talos-backup` wrote, and checks its SHA-256. Writes it beside the file, under the same name without `.zst.age`, for you alone to read, and prints its path. The encrypted file stays as it is.

It never replaces a file, and leaves none when it fails. It needs an age key that the file is encrypted to, from where `sops` finds yours, and no project. In the plain file a cluster's Secrets are still encrypted, and everything else can be read: delete it when it has served.

```text
autark8s cluster snapshot decrypt <file> [flags]
```

**Examples**

```text
  autark8s cluster snapshot decrypt ci-2026-12-30T12:15:00Z.snap.zst.age
```

**Options**

```text
  -h, --help   help for decrypt
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster snapshot](#autark8s-cluster-snapshot)	 - Take a snapshot of a cluster's etcd, check one, open one, and restore one

## autark8s cluster snapshot restore

Start a cluster's etcd from a snapshot, on a control plane whose etcd waits

**Synopsis**

Starts etcd from a snapshot, encrypted or plain, on one control plane, and says whether etcd took it. Every change made after the snapshot is lost. It is a step of the runbooks for a control plane that failed, which bring the control plane to where its etcd waits: the command wipes nothing and makes no VM.

It checks the file as `autark8s cluster snapshot verify` does. Then every control plane has to wait for a bootstrap, and it restores on the first by name, or on the one `--node` names; the others join it. It refuses beside an etcd that runs or has data, and beside a control plane that doesn't answer unless `--gone` names it, since a restore there makes a second cluster. It needs Talos 1.15 or newer on the nodes.

In a terminal it asks before it restores; elsewhere it restores nothing without `--apply`. Sending the snapshot may take up to 30 minutes, and etcd then has five to start. When it says that the outcome is unknown, don't restore or wipe again: it names the commands that only look. It needs your age key. While it runs, the plain snapshot is in a folder of its own in `TMPDIR`, which only you can read. The file you give stays as it is.

```text
autark8s cluster snapshot restore <cluster> <file> [flags]
```

**Examples**

```text
  autark8s cluster snapshot restore ci ci-2026-12-30T12:15:00Z.snap.zst.age
```

**Options**

```text
      --apply              make the change without asking; outside a terminal the change is made only with it
      --gone stringArray   a control plane that doesn't answer, whose VM and disk you checked are gone; repeat it
  -h, --help               help for restore
      --node string        restore on the control plane of that name
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster snapshot](#autark8s-cluster-snapshot)	 - Take a snapshot of a cluster's etcd, check one, open one, and restore one

## autark8s cluster snapshot take

Save etcd's whole state in an encrypted file, in the current folder

**Synopsis**

Saves the state of the cluster's etcd as `<cluster>-<time>.snap.zst.age` in the current folder, which only you can read, compressed and encrypted to every admin's age key in `autark8s.yaml`. Prints the file's path on stdout, and which control plane it is from on stderr. It changes nothing on the cluster.

It takes the snapshot from etcd's leader, or from another control plane whose etcd has one when the leader doesn't answer, and checks its SHA-256. When it fails or is interrupted, it leaves no file. Without a leader an etcd may hold old state, so the command refuses; `--node` takes what the control plane you name holds, with or without a leader.

It needs your age key. Until the file is encrypted, the snapshot is in a folder of its own in `TMPDIR`, which only you can read.

```text
autark8s cluster snapshot take <cluster> [flags]
```

**Examples**

```text
  autark8s cluster snapshot take ci
```

**Options**

```text
  -h, --help          help for take
      --node string   take it from the control plane of that name, also when its etcd has no leader
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster snapshot](#autark8s-cluster-snapshot)	 - Take a snapshot of a cluster's etcd, check one, open one, and restore one

## autark8s cluster snapshot verify

Check that a snapshot is whole and the cluster's own, before a restore

**Synopsis**

Checks a snapshot, encrypted or plain, and exits 1 unless it is whole and this cluster's: its SHA-256 has to match, and a Secret in it has to open with the encryption key in `talos/<cluster>/secrets.sops.yaml`. Then it shows the cluster, etcd's revision, and when the snapshot was taken, which only the file's name can say. When Cilium's settings in the snapshot name another cluster or ID than the topology file, it says so, and still succeeds. An encrypted file has to end in `.snap.zst.age`, since the name says whether to decrypt it before a restore.

It asks no node, so it works while the cluster is down, and changes nothing. It needs your age key. While it runs, the plain snapshot is in a folder of its own in `TMPDIR`, which only you can read.

```text
autark8s cluster snapshot verify <cluster> <file> [flags]
```

**Examples**

```text
  autark8s cluster snapshot verify ci ci-2026-12-30T12:15:00Z.snap.zst.age
```

**Options**

```text
  -h, --help   help for verify
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster snapshot](#autark8s-cluster-snapshot)	 - Take a snapshot of a cluster's etcd, check one, open one, and restore one

## autark8s cluster sync

Bring a cluster in line with its topology

**Synopsis**

Renders the files that follow from the topology: the cluster's `cluster-vars.yaml` and `lb-pools.yaml`, `generated/observability-vars.yaml` and `repo-vars.yaml` in `kubernetes/settings/`, and `kubernetes/<cluster>/controllers/generated/`, which lists TopoLVM with its storage classes while a node has a data disk, trust-manager with the project's roots while `trust.roots` in `autark8s.yaml` names one, and Alloy with the signals and the writer that `observability.ingest` in `autark8s.yaml` and `telemetry.signals` in the cluster's topology file give it. While it does, the cluster's `controllers/kustomization.yaml` and `apps/kustomization.yaml` list the Component that points the platform's callers at the bundle. A cluster that writes to the ingest of another cluster of the project gets its credential, `controllers/alloy/alloy-ingest.sops.yaml`, from sync when it has no password: the user is the cluster's name and the password is random. Sync brings that user into the list of users the ingest accepts, and a sync of the ingest's cluster brings in every cluster and the hosts. A password that is there is kept and the list follows it; a credential with another user, and that user's line, are left alone. No password is printed. For an ingest outside the project you make the credential, and the cluster runs no Alloy until then. Sync lists the credential in the cluster's `controllers/kustomization.yaml`. A cluster that lists Alloy there itself gets none from sync. The cluster that `observability.ingest` names gets LGTM from sync. Sync writes the starter files of its folders, `apps/lgtm/` and `configs/platform-monitoring/lgtm/`, where there is none, and never over a file of yours. It lists them once the cluster has `infra:envoy-gateway`, every file the folder's kustomization names is there with its values, and no other cluster of the project lists an LGTM. Until then it lists nothing and says what is missing. Nothing takes an LGTM out. It also writes how long every LGTM of the project keeps its telemetry, from `observability.retention` in `autark8s.yaml` and `telemetry.retention` in each cluster's topology file, and names each period that becomes shorter: older data is deleted for good once Flux applies it. While `etcd.backups` in the cluster's topology file states a schedule, sync writes `etcd-backup.yaml` and the folder `etcd-backup/` in `kubernetes/<cluster>/`, a job that takes an encrypted etcd snapshot, and says whose age keys open one; it needs the object store's credential in that folder first, and leaves it there when the schedule goes. When the ingest's address is new, sync names every credential that will be sent there. It also writes `talos/<cluster>/kubernetes-ca.crt` from the cluster's Talos secrets, decrypting the certificate only, so a run after a CA rotation brings it up to date. Before the Kubernetes dry run, it shows one numbered list of the planned changes to these files, the cluster's DNS, its Kubernetes version and its machines, in the order it applies them. What is deleted is written `DELETE`, a node that restarts `RESTART`, a VM that is not running and would run again `START`, and a change sync has no words for has its address in OpenTofu. What can cost data follows the list, just above the question. `--verbose` shows the name of each file, each DNS change and OpenTofu's whole plan before the list, and `talosctl`'s dry run after it. Otherwise OpenTofu's plan and the dry run are shown only when they fail.

`--trace <file>` records the run in a new file, to find out later what happened or to send to someone who helps: what sync read, the health of etcd and the nodes around an upgrade, the list, your answer, how each step ended, and each command with its arguments, its exit code and how long it took. It is made to hold no secret: what a tool printed is left out, also where an error quotes it, and an argument that sync does not know as harmless is replaced. It does name hosts, addresses, domains and your own resources, so only you can read the file, and read it before you send it. It is written as the run goes, so a sync that is killed leaves what it had. Keep it out of git.

The DNS is what `dns` in `autark8s.yaml` and in the cluster's topology file state: the cluster's infra zone `<cluster>.<dns.infra.zone>` with its delegation and the record of `api_hostname`, the app zones in its `dns.app_zones`, and the grants of its `dns.writers`. The zone of the domain, `dns.infra.zone`, is made at `dns.infra.provider` and delegated from `dns.infra.parent` first, when that is set and the provider's driver can make zones; otherwise it is yours to make, and sync stops before it changes anything while it is missing. Each provider's driver, `autark8s-dns-<driver>`, makes them with the credentials of `dns.providers.<name>.credentials`, decrypted into memory. It writes a TXT marker beside each record it makes, marks an existing unmarked record whose values match what the cluster wants, and changes or deletes only the records its markers say are the cluster's. It never deletes a zone, and it refuses an OpenTofu plan that deletes a DNS resource it didn't make; apply that by hand with `autark8s cluster tofu <cluster> -- apply`. Where a driver lacks a capability, the dry run says what it does in its place. The DNS is made after an upgrade, also one that failed, and before the files are written and the plan applied. When it fails, the files are written all the same, and the plan is not applied.

A `dns.tf` in the cluster's OpenTofu root cannot be used alongside `dns.infra.provider`: `cluster sync` refuses before decrypting credentials, changing DNS, writing files, or running OpenTofu, and names the `v0.2` migration runbook and the manual `state rm` step. Without `dns.infra.provider`, a cluster's own `dns.tf` and its OpenTofu state stay untouched.

In a terminal it asks before it changes anything; elsewhere it changes nothing without `--apply`. Where it would upgrade, though, `talosctl`'s dry run comes before the question: with or without `--apply`, and whatever you answer, it pulls the new images onto every node and applies each control plane's machine config again. It upgrades Kubernetes where it must, then writes the files and applies the plan it showed; the files stay written when the apply fails. Commit and push them, and Flux applies them.

Don't edit the project while a sync runs. It makes the changes it showed, also over an edit of a file it writes, and an edit of the topology waits for the next sync.

When the last data disk goes, TopoLVM goes with it. The dry run names that, and lists the TopoLVM volumes the cluster still holds when it can read them. It names it too when trust-manager comes or goes.

Sync also upgrades Kubernetes. On every run of a cluster that exists it reads from each node's machine config which version it names, a node the plan makes aside. Where only the upgrade keeps the cluster from `kubernetes_version`, because the plan gives no node the version or changes a node's config while one is a minor behind, sync upgrades first, as `autark8s cluster upgrade <cluster>` does, with `talosctl`'s dry run and the checks, and then applies the plan it showed. It asks once. After a yes or `--apply` it first saves a fresh etcd snapshot as `<cluster>-<time>.snap.zst.age` in the current folder, encrypted to the admins in `autark8s.yaml`. Even a dry run needs a writable folder and an admin age key when the plan includes an upgrade. If the snapshot fails, sync still makes the DNS and writes the files, but holds Kubernetes and the machines. Fix the cause and sync again. A plan with nothing else to apply upgrades too. When the upgrade fails, the DNS and the files are made all the same, and the machines are held. When you interrupt it, nothing more starts. Sync then says what was made, and how to go on: with `autark8s cluster upgrade <cluster>`, then another sync. When the dry run fails and the plan also changes a machine config, it says how to apply a fix that is among those changes: with `kubernetes_version` set back first. When the plan starts a stopped VM or brings back a missing node, sync leaves the upgrade for another sync once the nodes are ready. It starts no upgrade without a verified majority of healthy etcd voters, never runs an upgrade to an older version and skips no minor. Where it does not upgrade, it refuses a plan that breaks Kubernetes's version skew policy, and one that makes and changes no node while a node is newer than the file, and says the way on. Within a minor it refuses no change of a node, and says which nodes the plan also moves to the file's version. A node that does not answer within 20 seconds is named and not checked; with none answering, sync says so, and neither refuses nor upgrades.

A data disk or a node you remove from the topology loses its volumes when the plan is applied. Before it asks, the command lists each volume the plan deletes or replaces.

`--check` and `--files-only` run no OpenTofu and need no cluster, so the `repo` role can use them. They leave `kubernetes-ca.crt` as it is, and make no DNS. Both ask the DNS providers' drivers, without their credentials, so the drivers must be installed; `--check` refuses DNS that needs a capability a driver lacks. `--check` needs no age key, so it does not see an ingest's list that is behind. `--files-only` needs one only to add a provider's key to TSIG files that exist, to copy one TSIG file's key into the other, or to fill in a credential file with empty values; without one it leaves the ingest's list to an admin's `autark8s cluster sync <ingest>`, and says so when it made a password.

```text
autark8s cluster sync <cluster> [flags]
```

**Examples**

```text
  autark8s cluster sync ci
  autark8s cluster sync ci --verbose
  autark8s cluster sync ci --apply --trace ~/ci-sync.trace
  autark8s cluster sync ci --check
```

**Options**

```text
      --apply          make the change without asking; outside a terminal the change is made only with it
      --check          only check the rendered files: name each that doesn't match the topology, and exit 1 when one doesn't
      --files-only     only write the rendered files, without asking
  -h, --help           help for sync
      --trace string   record what the sync read, planned and ran in this new file, without secrets
      --verbose        also show the name of each file, each DNS change, OpenTofu's whole plan and talosctl's dry run
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project

## autark8s cluster talosconfig

Make a talosconfig and print its path

**Synopsis**

Signs a short-lived Talos client certificate with the cluster's OS CA, from `talos/<cluster>/secrets.sops.yaml`, and writes it as `talosconfig` in the cluster's runtime folder (`autark8s cluster runtime-folder`), which only you can read. Prints its path. With other roles than the default, the file is named after them, such as `talosconfig-reader`, and the admin's stays as it is. When it fails, it prints `/dev/null` in place of the path, so `talosctl` given it reaches no cluster.

It needs your age key. The runtime folder is in memory: `XDG_RUNTIME_DIR` on tmpfs; on macOS, `XDG_RUNTIME_DIR` on a RAM disk, else the RAM disk at `/Volumes/autark8s-runtime`, which it makes when it is missing.

```text
autark8s cluster talosconfig <cluster> [flags]
```

**Examples**

```text
  talosctl --talosconfig "$(autark8s cluster talosconfig ci)" dmesg
```

**Options**

```text
  -h, --help          help for talosconfig
      --hours int     how long the certificate is valid, in hours (default 12)
      --role string   the certificate's Talos role, or several separated by commas (default "os:admin")
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project

## autark8s cluster tofu

Run OpenTofu in a cluster's root

**Synopsis**

Runs `autark8s tofu clusters/<cluster>` with the same arguments: `tofu` in `tofu/clusters/<cluster>`, with its state's encryption, the state bucket's credentials and a Talos client certificate, valid 2 hours, made for the run. For the daily work, `autark8s cluster sync` plans and applies; this is for everything else.

It exits with tofu's own code. A path in the arguments is relative to the root's folder.

```text
autark8s cluster tofu <cluster> -- <tofu args>... [flags]
```

**Examples**

```text
  autark8s cluster tofu ci -- plan -detailed-exitcode
  autark8s cluster tofu ci -- state list
```

**Options**

```text
  -h, --help   help for tofu
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project

## autark8s cluster upgrade

Upgrade a cluster's Kubernetes to the version of its topology file

**Synopsis**

Brings the cluster to `kubernetes_version` of `topology/clusters/<cluster>.yaml`, with the `talosctl upgrade-k8s` of the project. No flag takes a version.

Before the dry run it requires a healthy majority of etcd voters, an admin age key in `autark8s.yaml` and a writable current folder. It lists the snapshot and the upgrade, then runs `talosctl`'s dry run and shows it: each component's change on each node. The dry run changes no version, but it pulls the new images onto every node and applies each control plane's machine config again.

After the dry run it checks that every node is `Ready` and that etcd is healthy on every control plane, and names what is not: an upgrade can stop halfway while that lasts. The check refuses nothing: the question still follows, and `--apply` still upgrades. It checks again after a dry run or an upgrade that failed or took too long.

After a yes or `--apply` it saves a fresh etcd snapshot as `<cluster>-<time>.snap.zst.age` in the current folder, encrypted to the admins. If that fails, fix the cause and run this command again. Outside a terminal it stops after the dry run unless given `--apply`. The upgrade goes one component and one node at a time, and its progress is shown as it happens. When it succeeds, run `autark8s cluster sync <cluster>`.

After an upgrade that succeeded it checks once more, with the version each node's kubelet reports, and says whether every node is `Ready` on the file's version. A node on another version is named, and the command then fails instead of saying `upgraded`. A node that is not `Ready`, an etcd that is not healthy and a read that failed are named and fail nothing.

The start, one image pull, one component on one node, and the manifests may each take 10 minutes; a step that takes longer is stopped. When the upgrade stops, for that or because `talosctl` failed or you interrupted it, it lists the components that this run finished on each node; what an earlier run finished may be missing from the list. Running the command again carries on from there. A node that was in the middle of a step may finish it by itself. No `talosctl` is left running when the command ends.

It reaches the cluster with a talosconfig whose certificate lasts 12 hours, and a kubeconfig for the check, both made for this run and removed after it, so it needs your age key.

```text
autark8s cluster upgrade <cluster> [flags]
```

**Examples**

```text
  autark8s cluster upgrade ci
  autark8s cluster upgrade ci --apply
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for upgrade
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s cluster](#autark8s-cluster)	 - Add a cluster, reach it, and bring it in line with the project

## autark8s dns

Say what serves the project's DNS

**Options**

```text
  -h, --help   help for dns
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s dns infra](#autark8s-dns-infra)	 - Say which domain the clusters' names are under, and what serves it
* [autark8s dns provider](#autark8s-dns-provider)	 - Say which DNS providers the project uses, and with which credentials
* [autark8s dns zone](#autark8s-dns-zone)	 - Say which zones the project's apps get names in, and what serves them

## autark8s dns infra

Say which domain the clusters' names are under, and what serves it

**Options**

```text
  -h, --help   help for infra
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns](#autark8s-dns)	 - Say what serves the project's DNS
* [autark8s dns infra set](#autark8s-dns-infra-set)	 - Set the project's domain, the provider that serves it and the zone it is delegated from

## autark8s dns infra set

Set the project's domain, the provider that serves it and the zone it is delegated from

**Synopsis**

Sets `dns.infra` in `autark8s.yaml`: `--zone` is the domain every cluster's names are under, `<cluster>.<zone>`, and `--provider` the entry of `dns.providers` that serves it. `--parent` is the zone above the domain that `cluster sync` delegates the domain's zone from, when it makes that zone: a parent that `dns.zones` lacks is added at the domain's provider. A flag you leave out keeps its value. A new provider is also written to the domain's entry in `dns.zones`, if it has one: a zone is at one provider.

It refuses a provider the project does not have, a zone that a cluster's `api_hostname` is not under, a change that leaves a cluster's `dns.writers` entry for a provider the cluster then writes to no zone of, and an app zone `<cluster>.<zone>` at another provider than the zone's. `--parent` is also refused when the provider's driver can't make zones. It writes no cluster's files: it ends with the clusters to sync. When the zone moves the ingest's address, it names every password the project has before it asks: the new address will be sent them.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.

```text
autark8s dns infra set [flags]
```

**Examples**

```text
  autark8s dns infra set --zone infra.example.com
  autark8s dns infra set --provider main
  autark8s dns infra set --parent example.com
  autark8s dns infra set --zone infra.example.com --provider main --apply
```

**Options**

```text
      --apply             make the change without asking; outside a terminal the change is made only with it
  -h, --help              help for set
      --parent string     the zone above the domain that it is delegated from, such as example.com
      --provider string   the entry of dns.providers that serves the domain
      --zone string       the domain the clusters' names are under, such as infra.example.com
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns infra](#autark8s-dns-infra)	 - Say which domain the clusters' names are under, and what serves it

## autark8s dns provider

Say which DNS providers the project uses, and with which credentials

**Options**

```text
  -h, --help   help for provider
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns](#autark8s-dns)	 - Say what serves the project's DNS
* [autark8s dns provider add](#autark8s-dns-provider-add)	 - Add a DNS provider with its driver and credentials, or replace one
* [autark8s dns provider list](#autark8s-dns-provider-list)	 - Show the project's DNS providers

## autark8s dns provider add

Add a DNS provider with its driver and credentials, or replace one

**Synopsis**

Adds `<name>` to `dns.providers` in `autark8s.yaml`, writes the project's credentials for it to `dns/<name>.sops.yaml`, encrypted, and pins its driver in `mise.toml` and `mise.lock`. A provider that is there is replaced whole, settings and credentials: what you leave out is dropped.

`--driver` is one that autark8s publishes, azure, cloudflare, google, hetzner, rfc2136, route53, or one of your own, which `mise.toml` pins already and which needs `--image`. mise installs the driver, and the driver says which settings and credentials it takes. In a terminal the command asks for them, and does not show the credentials as you type. Elsewhere give each setting with `--setting`, and the credentials with `--credentials`, as one JSON or YAML mapping of the driver's names to values, from a file or from stdin. Never put a credential in `--setting`: the shell keeps it.

`--infra-zone` and `--infra-parent` also have the provider serve the project's domain, and `--set-infra` alone does that for the zone that is stated. Without them, a terminal asks about the domain while no provider serves it, and a script leaves it as it is. `autark8s dns infra set` changes it later.

It refuses a credentials file that another provider uses, a driver too old to say what it takes, `--infra-parent` when the driver can't make zones, and a driver that can't do what a cluster uses the provider for. It does not ask the provider whether the credentials work.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.

```text
autark8s dns provider add <name> [flags]
```

**Examples**

```text
  autark8s dns provider add main --driver route53
  autark8s dns provider add main --driver route53 --setting region=eu-central-1 --infra-zone infra.example.com --credentials admin.yaml
  secret-tool lookup dns admin | autark8s dns provider add corp --driver rfc2136 --setting server=198.51.100.53 --set-infra --credentials - --apply
  autark8s dns provider add acme --driver acme --image registry.example.com/acme/adi-driver-acme
```

**Options**

```text
      --apply                 make the change without asking; outside a terminal the change is made only with it
      --credentials string    the file with the credentials as one JSON or YAML mapping, or - to read it from stdin; left out, a terminal asks for them
      --driver string         the driver that speaks to the provider, such as route53
  -h, --help                  help for add
      --image string          the repository of the driver's image, without a tag; needed for a driver of your own
      --infra-parent string   the zone above the domain that sync delegates it from, such as example.com
      --infra-zone string     the domain the clusters' names are under, which this provider is to serve, such as infra.example.com
      --set-infra             have this provider serve the project's domain
      --setting stringArray   a setting of the driver, as key=value; repeat it for each one
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns provider](#autark8s-dns-provider)	 - Say which DNS providers the project uses, and with which credentials

## autark8s dns provider list

Show the project's DNS providers

**Synopsis**

Shows each entry of `dns.providers` in `autark8s.yaml`: its driver, what the driver can do, whether it serves the project's domain, its credentials file and how many zones the project has at it.

The driver is asked what it can do only if it is installed; otherwise, and when it does not answer, that column is `-` and a warning says why. It installs nothing, decrypts nothing, reaches no provider and changes nothing.

```text
autark8s dns provider list [flags]
```

**Examples**

```text
  autark8s dns provider list
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns provider](#autark8s-dns-provider)	 - Say which DNS providers the project uses, and with which credentials

## autark8s dns zone

Say which zones the project's apps get names in, and what serves them

**Options**

```text
  -h, --help   help for zone
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns](#autark8s-dns)	 - Say what serves the project's DNS
* [autark8s dns zone add](#autark8s-dns-zone-add)	 - Add a zone that clusters can name their apps in
* [autark8s dns zone list](#autark8s-dns-zone-list)	 - Show the project's zones and what uses them
* [autark8s dns zone remove](#autark8s-dns-zone-remove)	 - Take a zone out of the project

## autark8s dns zone add

Add a zone that clusters can name their apps in

**Synopsis**

Adds `<zone>` to `dns.zones` in `autark8s.yaml`, served by the entry of `dns.providers` that `--provider` names. A project with one provider needs no `--provider`; with several, a terminal asks for it.

A zone without `--parent` exists at the provider already. With `--parent`, `cluster sync` makes the zone and delegates it from the parent, for a cluster that names it in `dns.app_zones`. A parent that `dns.zones` lacks is added at the same provider, and is taken to exist there.

It refuses a provider the project does not have, a zone that is stated with another provider or parent, a parent that is not above the zone, and `--parent` when the provider's driver can't make zones.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.

```text
autark8s dns zone add <zone> [flags]
```

**Examples**

```text
  autark8s dns zone add example.com --provider main
  autark8s dns zone add apps.example.com --provider main --parent example.com --apply
```

**Options**

```text
      --apply             make the change without asking; outside a terminal the change is made only with it
  -h, --help              help for add
      --parent string     the zone above it that sync delegates it from, such as example.com
      --provider string   the entry of dns.providers that serves the zone; needed when the project has several
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns zone](#autark8s-dns-zone)	 - Say which zones the project's apps get names in, and what serves them

## autark8s dns zone list

Show the project's zones and what uses them

**Synopsis**

Shows the project's domain and each zone of `dns.zones` in `autark8s.yaml`: the provider that serves it, its parent and what uses it, which is the clusters that name it in `dns.app_zones`, the domain and the zones it is the parent of. It reads the project's files and no provider, and changes nothing.

```text
autark8s dns zone list [flags]
```

**Examples**

```text
  autark8s dns zone list
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns zone](#autark8s-dns-zone)	 - Say which zones the project's apps get names in, and what serves them

## autark8s dns zone remove

Take a zone out of the project

**Synopsis**

Takes `<zone>` out of `dns.zones` in `autark8s.yaml`. It refuses a zone that a cluster names in `dns.app_zones`, that another zone has as its `parent` or that `dns.infra.parent` names, and says who uses it and how to free it. A zone the project does not state is said and left.

It deletes nothing at the provider: the zone, its delegation, records and grants stay there.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.

```text
autark8s dns zone remove <zone> [flags]
```

**Examples**

```text
  autark8s dns zone remove apps.example.com
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s dns zone](#autark8s-dns-zone)	 - Say which zones the project's apps get names in, and what serves them

## autark8s doctor

Check that this workstation is ready to work on the project

**Synopsis**

Checks this workstation for a role, and prints a header per role, then one `OK` or `FAIL` line per check, with how to fix each failure. `repo`, the default, is for editing the project and running `autark8s check`: bash 5, mise and the project's tools at their pinned versions, `mise.lock`, and git's `origin`. `admin` adds what decrypting secrets and reaching hosts and clusters needs: your age key, where decrypted files go, `xorriso`, `ssh-keygen` and `ssh-keyscan`.

It changes nothing. With `--fix` it first fixes the workstation's tools, and refuses to run as root: `mise self-update` when mise is older than the project needs, `mise lock` when `mise.lock` is missing, which writes it in the project and needs the project's `uv`, installed first, and `mise install --locked`. What needs root or an age key, it names the command or page for. A fix that fails is printed, and the checks still run.

```text
autark8s doctor [repo|admin] [flags]
```

**Examples**

```text
  autark8s doctor
  autark8s doctor admin --fix
```

**Options**

```text
      --fix    first fix the workstation's tools through mise
  -h, --help   help for doctor
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects

## autark8s hetzner

Manage Hetzner Robot resources and browse the Server Auction

**Options**

```text
  -h, --help   help for hetzner
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s hetzner auction](#autark8s-hetzner-auction)	 - Compare Hetzner Server Auction offers and watch for deals
* [autark8s hetzner host](#autark8s-hetzner-host)	 - Inspect, name, rescue and reset dedicated servers
* [autark8s hetzner keys](#autark8s-hetzner-keys)	 - Preview missing admin SSH keys in Robot
* [autark8s hetzner vswitch](#autark8s-hetzner-vswitch)	 - Inspect and reconcile Hetzner vSwitches

## autark8s hetzner auction

Compare Hetzner Server Auction offers and watch for deals

**Options**

```text
      --config string   auction TOML file (default $XDG_CONFIG_HOME/hetzner-auction-watch/config.toml or ~/.config/hetzner-auction-watch/config.toml)
  -h, --help            help for auction
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner](#autark8s-hetzner)	 - Manage Hetzner Robot resources and browse the Server Auction
* [autark8s hetzner auction init](#autark8s-hetzner-auction-init)	 - Create a sample auction config offline
* [autark8s hetzner auction list](#autark8s-hetzner-auction-list)	 - Rank public auction listings by big memory value
* [autark8s hetzner auction watch](#autark8s-hetzner-auction-watch)	 - Watch public auction offers and alert on matching servers

## autark8s hetzner auction init

Create a sample auction config offline

**Synopsis**

Write the bundled sample to the config file used by `list` and `watch`. Create missing directories and never overwrite an existing file. No project or network is needed.

Review the settings before starting `watch`. The sample enables the optional userscript, which can press Order.

```text
autark8s hetzner auction init [flags]
```

**Examples**

```text
  autark8s hetzner auction init
  autark8s hetzner auction init --config auction.toml
```

**Options**

```text
  -h, --help   help for init
```

**Options inherited from parent commands**

```text
      --config string    auction TOML file (default $XDG_CONFIG_HOME/hetzner-auction-watch/config.toml or ~/.config/hetzner-auction-watch/config.toml)
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner auction](#autark8s-hetzner-auction)	 - Compare Hetzner Server Auction offers and watch for deals

## autark8s hetzner auction list

Rank public auction listings by big memory value

**Synopsis**

Read one public feed and show all scored offers in the configured datacenters above or at the RAM minimum. Prices include one IPv4 address and exclude VAT and setup. No project or credentials are needed. This writes no history, opens no pages and plays no sounds.

```text
autark8s hetzner auction list [flags]
```

**Examples**

```text
  autark8s hetzner auction list
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --config string    auction TOML file (default $XDG_CONFIG_HOME/hetzner-auction-watch/config.toml or ~/.config/hetzner-auction-watch/config.toml)
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner auction](#autark8s-hetzner-auction)	 - Compare Hetzner Server Auction offers and watch for deals

## autark8s hetzner auction watch

Watch public auction offers and alert on matching servers

**Synopsis**

Watch until Ctrl+C, or check once and show the ten best scored listings. No project or credentials are needed. Record sightings and logs under $XDG_STATE_HOME/hetzner-auction-watch (default ~/.local/state/hetzner-auction-watch). Hits open browser tabs and play a sound.

In userscript mode the optional userscript can press Order and report Robot sign-in status to 127.0.0.1:47615 during continuous watch. The --open-order diagnostic skips config even with ordering disabled and can trigger the same Order request. You must confirm any purchase yourself in Robot.

```text
autark8s hetzner auction watch [flags]
```

**Examples**

```text
  autark8s hetzner auction watch --once
  autark8s hetzner auction watch
```

**Options**

```text
  -h, --help                help for watch
      --once                check one feed and exit
      --open-order string   open one listing by ID, ignoring config and allowing the userscript to press Order
      --threshold float     fraction below the big memory baseline to accept (default from config)
```

**Options inherited from parent commands**

```text
      --config string    auction TOML file (default $XDG_CONFIG_HOME/hetzner-auction-watch/config.toml or ~/.config/hetzner-auction-watch/config.toml)
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner auction](#autark8s-hetzner-auction)	 - Compare Hetzner Server Auction offers and watch for deals

## autark8s hetzner host

Inspect, name, rescue and reset dedicated servers

**Options**

```text
  -h, --help   help for host
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner](#autark8s-hetzner)	 - Manage Hetzner Robot resources and browse the Server Auction
* [autark8s hetzner host list](#autark8s-hetzner-host-list)	 - Compare Robot servers with project hosts
* [autark8s hetzner host name](#autark8s-hetzner-host-name)	 - Preview Robot display names for Hetzner hosts
* [autark8s hetzner host rescue](#autark8s-hetzner-host-rescue)	 - Preview Linux rescue, cancel it or inspect the last activation
* [autark8s hetzner host reset](#autark8s-hetzner-host-reset)	 - Preview a hardware reset without changing boot settings
* [autark8s hetzner host status](#autark8s-hetzner-host-status)	 - Show Robot status, rescue on next boot and the current system

## autark8s hetzner host list

Compare Robot servers with project hosts

**Synopsis**

Match servers by main IP. A match is known, even when cancelled. Other servers are new or cancelled. Missing Hetzner hosts are gone. A host is broken when its file is invalid, its `provider_id` and address disagree, or another host has the same server. The reason is below the list. A server whose only host is broken is listed as new or cancelled. LAST-PAYMENT gives the paid-through date. SYSTEM shows rescue, installed or unreachable for active servers with IPv4. If Robot supplies no IPv4 address, the server is matched by `provider_id`, IP shows `-` and SYSTEM shows `not checked`. SSH skips that server.

Read `accounts/hetzner-robot.sops.yaml` with SOPS. No project files or Robot settings change. SSH checks your workstation's known hosts. An unknown or changed key, including a new rescue key, gives `unreachable`. SSH does not add or update keys.

```text
autark8s hetzner host list [flags]
```

**Examples**

```text
  autark8s hetzner host list
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner host](#autark8s-hetzner-host)	 - Inspect, name, rescue and reset dedicated servers

## autark8s hetzner host name

Preview Robot display names for Hetzner hosts

**Synopsis**

Compare project hosts in `.hetzner` regions with Robot, including cancelled servers. A recorded `provider_id` must agree with the address. Missing servers are skipped. Review the preview before applying. After a failure, preview again to see what remains.

```text
autark8s hetzner host name [flags]
```

**Examples**

```text
  autark8s hetzner host name
  autark8s hetzner host name --apply
```

**Options**

```text
      --apply   rename mismatched servers in Robot
  -h, --help    help for name
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner host](#autark8s-hetzner-host)	 - Inspect, name, rescue and reset dedicated servers

## autark8s hetzner host rescue

Preview Linux rescue, cancel it or inspect the last activation

**Synopsis**

Select a Robot server by main IPv4 or project host name. Even a direct IP requires readable, valid project host records and must agree with any recorded Hetzner number. Robot labels cannot select servers.

Use --last alone to read the last rescue activation without admin keys. The reported boot time and host fingerprints do not establish the running system or SSH trust.

Without --apply, changes are previewed even in a terminal. Activation needs every configured admin SSH key in Robot. Cancellation skips keys. A hardware reset stops all workloads and requires confirmation from Robot of the server, Linux rescue and exact keys. Check Robot after uncertain results before acting again. Verify rescue host fingerprints independently. This command never uses SSH or changes trust.

```text
autark8s hetzner host rescue <ip|name> [flags]
```

**Examples**

```text
  autark8s hetzner host rescue node --reset
  autark8s hetzner host rescue node --reset --apply
  autark8s hetzner host rescue node --last
```

**Options**

```text
      --apply   apply the previewed action
  -h, --help    help for rescue
      --last    show the last rescue activation without making changes
      --off     cancel pending rescue without rebooting
      --reset   request an immediate hardware reset after activation
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner host](#autark8s-hetzner-host)	 - Inspect, name, rescue and reset dedicated servers

## autark8s hetzner host reset

Preview a hardware reset without changing boot settings

**Synopsis**

Select a Robot server by main IPv4 or project host name. A hardware reset immediately stops all workloads. Preview only, even in a terminal. Apply checks again and refuses pending rescue, installation or uncertain boot settings. Even with clear settings, disk boot and unlock remain unverified. Verify boot through the console. This command never uses SSH or admin keys.

```text
autark8s hetzner host reset <ip|name> [flags]
```

**Examples**

```text
  autark8s hetzner host reset node
  autark8s hetzner host reset node --apply
```

**Options**

```text
      --apply   request a hardware reset after checking boot settings
  -h, --help    help for reset
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner host](#autark8s-hetzner-host)	 - Inspect, name, rescue and reset dedicated servers

## autark8s hetzner host status

Show Robot status, rescue on next boot and the current system

**Synopsis**

Look up a host by its address. A recorded `provider_id` must agree with it. Status requires an IPv4 address from Robot even with `--no-ssh`. RESCUE describes the next boot. SYSTEM reports what answers SSH now.

Read `accounts/hetzner-robot.sops.yaml` with SOPS. No project files or Robot settings change. SSH checks your workstation's known hosts. An unknown or changed key, including a new rescue key, gives `unreachable`. SSH does not add or update keys.

```text
autark8s hetzner host status <name> [flags]
```

**Examples**

```text
  autark8s hetzner host status epyc-7502
  autark8s hetzner host status epyc-7502 --no-ssh
```

**Options**

```text
  -h, --help     help for status
      --no-ssh   read Robot only, leaving the current system unchecked
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner host](#autark8s-hetzner-host)	 - Inspect, name, rescue and reset dedicated servers

## autark8s hetzner keys

Preview missing admin SSH keys in Robot

**Synopsis**

Compare admin SSH keys with Robot by fingerprint. Only --apply adds missing keys. Existing keys keep their names and stay in Robot. After a failure check Robot and preview again before retrying.

```text
autark8s hetzner keys [flags]
```

**Examples**

```text
  autark8s hetzner keys
  autark8s hetzner keys --apply
```

**Options**

```text
      --apply   add missing admin SSH keys to Robot
  -h, --help    help for keys
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner](#autark8s-hetzner)	 - Manage Hetzner Robot resources and browse the Server Auction

## autark8s hetzner vswitch

Inspect and reconcile Hetzner vSwitches

**Options**

```text
  -h, --help   help for vswitch
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner](#autark8s-hetzner)	 - Manage Hetzner Robot resources and browse the Server Auction
* [autark8s hetzner vswitch delete](#autark8s-hetzner-vswitch-delete)	 - Preview immediate cancellation and local cleanup
* [autark8s hetzner vswitch list](#autark8s-hetzner-vswitch-list)	 - List Robot vSwitch IDs, VLANs and cancellation states
* [autark8s hetzner vswitch status](#autark8s-hetzner-vswitch-status)	 - Inspect subnets and server readiness by name
* [autark8s hetzner vswitch sync](#autark8s-hetzner-vswitch-sync)	 - Preview creation, local refresh and exact membership

## autark8s hetzner vswitch delete

Preview immediate cancellation and local cleanup

**Synopsis**

Requires an active Robot binding and no cluster references. Apply cancels immediately and removes only the unchanged declaration after confirmation. Verify uncertain outcomes in Robot before retrying.

```text
autark8s hetzner vswitch delete <name> [flags]
```

**Examples**

```text
  autark8s hetzner vswitch delete ingress
  autark8s hetzner vswitch delete ingress --apply
```

**Options**

```text
      --apply   cancel immediately and remove the unchanged declaration after confirmation
  -h, --help    help for delete
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner vswitch](#autark8s-hetzner-vswitch)	 - Inspect and reconcile Hetzner vSwitches

## autark8s hetzner vswitch list

List Robot vSwitch IDs, VLANs and cancellation states

**Synopsis**

Read the complete Robot vSwitch list, including cancelled predecessors. No local declarations are required.

```text
autark8s hetzner vswitch list [flags]
```

**Examples**

```text
  autark8s hetzner vswitch list
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner vswitch](#autark8s-hetzner-vswitch)	 - Inspect and reconcile Hetzner vSwitches

## autark8s hetzner vswitch status

Inspect subnets and server readiness by name

**Synopsis**

Show the bound Robot network or resolve one active name without a declaration. In-process servers may be joining or leaving.

```text
autark8s hetzner vswitch status <name> [flags]
```

**Examples**

```text
  autark8s hetzner vswitch status blue
```

**Options**

```text
  -h, --help   help for status
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner vswitch](#autark8s-hetzner-vswitch)	 - Inspect and reconcile Hetzner vSwitches

## autark8s hetzner vswitch sync

Preview creation, local refresh and exact membership

**Synopsis**

Apply saves confirmed Robot fields, writing the file anew so its spacing, comments and order may change, then queues additions before removals without waiting for readiness. All extra servers are removed, even unmanaged ones. An empty cluster map disconnects everyone. Check status after applying.

```text
autark8s hetzner vswitch sync <name> [flags]
```

**Examples**

```text
  autark8s hetzner vswitch sync blue
  autark8s hetzner vswitch sync blue --apply
```

**Options**

```text
      --apply   apply the displayed changes without prompting
  -h, --help    help for sync
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s hetzner vswitch](#autark8s-hetzner-vswitch)	 - Inspect and reconcile Hetzner vSwitches

## autark8s host

Describe, install and run the project's hosts

**Options**

```text
  -h, --help   help for host
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s host add](#autark8s-host-add)	 - Add a host's starter file to the topology
* [autark8s host capacity](#autark8s-host-capacity)	 - Show what each host has, and what its VMs are allocated
* [autark8s host configure](#autark8s-host-configure)	 - Set up hosts as their files describe them, their drives included
* [autark8s host install](#autark8s-host-install)	 - Install hosts from scratch, erasing the drives their files list
* [autark8s host passphrase](#autark8s-host-passphrase)	 - Print a host's LUKS passphrase
* [autark8s host prove](#autark8s-host-prove)	 - Prove, by reading a host and changing nothing, that it works as its host file says
* [autark8s host pull](#autark8s-host-pull)	 - Replace a host file's hardware block with what its server has
* [autark8s host reboot](#autark8s-host-reboot)	 - Reboot hosts one after another, unlocking each
* [autark8s host remove](#autark8s-host-remove)	 - Take a host that is gone for good out of the project
* [autark8s host replace-drive](#autark8s-host-replace-drive)	 - Replace a failed drive of a mirrored system
* [autark8s host unlock](#autark8s-host-unlock)	 - Unlock the encrypted root of rebooted hosts
* [autark8s host update](#autark8s-host-update)	 - Update every package of hosts
* [autark8s host wipe](#autark8s-host-wipe)	 - Erase every drive of hosts and power them off, without asking

## autark8s host add

Add a host's starter file to the topology

**Synopsis**

Writes `topology/hosts/<name>.yaml` with every CPU shared and no storage. Edit it to say which CPUs are exclusive and how the drives are used.

It makes no secret: `autark8s host install` makes the host's LUKS passphrase, and the password the hosts send their telemetry with.

With `--read-hardware` it reads the server's memory, CPUs, uplink (its MAC, prefix and gateway) and drives over SSH as `root@<address>`, with your `ssh` and its settings, and changes nothing on the server. With `--hetzner`, Robot supplies the region and server number. Hardware reads then require noninteractive root login and a key already trusted by your SSH client, including in rescue. Without `--read-hardware`, give `--cpus` and `--memory-mib`, and add the uplink and the drives by hand.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.

```text
autark8s host add <name> [flags]
```

**Examples**

```text
  autark8s host add atlas --address 203.0.113.11 --hetzner --read-hardware
  autark8s host add epyc-7502 --address 198.51.100.13 --region fsn1.hetzner --read-hardware
  autark8s host add epyc-7502 --address 198.51.100.13 --region fsn1.hetzner --cpus 64 --memory-mib 262144 --apply
```

**Options**

```text
      --address string   the host's public IPv4 address
      --apply            make the change without asking; outside a terminal the change is made only with it
      --cpus int         how many CPUs the host has, counting threads
  -h, --help             help for add
      --hetzner          read region and provider_id from Hetzner Robot by IPv4 address
      --memory-mib int   the host's memory in MiB
      --read-hardware    read the CPUs, memory, uplink and drives over SSH as root, instead of taking --cpus and --memory-mib
      --region string    where the host is, such as fsn1.hetzner
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host capacity

Show what each host has, and what its VMs are allocated

**Synopsis**

Prints one block per host in `topology/hosts/`: its memory, its CPU threads and each storage pool, against what the VMs in `topology/clusters/` are allocated, each with a bar of the share allocated. It reads the files only.

Sizes are in GiB from 1 GiB up, else in MiB. Shared vCPUs show as vCPUs per thread, and may pass 100%. A pool whose capacity the host file's `storage` block doesn't give shows as unknown. A line over 100% is overcommitted, and shows in orange on a terminal unless `NO_COLOR` is set. Memory or a pool over 100% fails the `host-capacity` check.

```text
autark8s host capacity [flags]
```

**Examples**

```text
  autark8s host capacity
```

**Options**

```text
  -h, --help   help for capacity
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host configure

Set up hosts as their files describe them, their drives included

**Synopsis**

Installs each host's packages, makes its drives match its `storage` block, and sets up SSH, libvirt, the bridges and VLANs of its clusters, the firewall, the API proxy and the exporters. Alloy sends the host's telemetry to `observability.ingest` of `autark8s.yaml`; in a project that states none, it is installed and off, and one that ran is stopped. Where the ingest is a cluster of the project and the hosts have no password for it, the change makes one, before the hosts change. The dry run shows the storage plan first, what it would erase, resize and create, then what each role would change.

Read the storage plan before applying: making the drives match can erase them. In a terminal it then asks; outside one it changes the hosts only with `--apply`.

Each host is named by its file in `topology/hosts/`.

`--trace <file>` records the run in a new file that only you can read: Ansible's own log, with each step and the commands that reached the host. Ansible leaves out what the steps mark as secret.

```text
autark8s host configure <host>... [flags]
```

**Examples**

```text
  autark8s host configure host-1 host-2
  autark8s host configure host-1 --verbose
  autark8s host configure host-1 --apply
```

**Options**

```text
      --apply          make the change without asking; outside a terminal the change is made only with it
  -h, --help           help for configure
      --trace string   record the run in this new file: Ansible's own log, with each step and how it reached the host
      --verbose        also show what changes in each file, line by line
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host install

Install hosts from scratch, erasing the drives their files list

**Synopsis**

Installs AlmaLinux on each host from whatever Linux it runs, its installed system or a provider's rescue system, as its host file describes it. **It erases every drive the host file lists.**

The dry run prints, per host, the kickstart, the drives it would erase and what they hold, the VMs that run there, and what it found as refusals and information. In a terminal it then asks; outside one it installs only with `--apply`. A host that is refused, or fails, leaves the others to finish.

Every real install gives each host a new LUKS passphrase before it starts, in `ansible/inventory/host_vars/<host>.sops.yaml`, and the dry run says whose it would replace. Commit that file after the install: git's history is the only copy of the passphrase it replaced. `autark8s host passphrase <host>` prints the passphrase.

Each host is named by its file in `topology/hosts/`.

`--trace <file>` records the run in a new file that only you can read: Ansible's own log, with each step and the commands that reached the host. Ansible leaves out what the steps mark as secret.

```text
autark8s host install <host>... [flags]
```

**Examples**

```text
  autark8s host install host-1
  autark8s host install host-1 host-2 --apply
```

**Options**

```text
      --accept-changed-host-key   for this run, trust the SSH key the server answers with, even when known_hosts holds another; a server with no key there is trusted without this
      --apply                     make the change without asking; outside a terminal the change is made only with it
  -h, --help                      help for install
      --trace string              record the run in this new file: Ansible's own log, with each step and how it reached the host
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host passphrase

Print a host's LUKS passphrase

**Synopsis**

Prints `luks_passphrase` from `ansible/inventory/host_vars/<host>.sops.yaml`, for an operator at the host's console when `autark8s host unlock` can't reach it. **It prints a secret.** Where a command needs it, pipe the output into that command.

Every real `autark8s host install` replaces the passphrase. The one before it is in an earlier commit of the host's secrets file.

```text
autark8s host passphrase <host> [flags]
```

**Examples**

```text
  autark8s host passphrase host-1
```

**Options**

```text
  -h, --help   help for passphrase
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host prove

Prove, by reading a host and changing nothing, that it works as its host file says

**Options**

```text
  -h, --help   help for prove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts
* [autark8s host prove mirror](#autark8s-host-prove-mirror)	 - Prove that a mirrored host keeps its system on the mirror

## autark8s host prove mirror

Prove that a mirrored host keeps its system on the mirror

**Synopsis**

Reads the host, whose `storage.system.on` names an array, over one SSH connection as `root`, and prints `PASS` when: every array on the system drives is RAID1, running, with a member up on every system drive and no rebuild under way; the root, `/boot`, `/boot/efi` and each volume group on the system array sit on those arrays; the boot loader is on every system drive: on BIOS the same core image on each, on UEFI an active entry in the firmware's boot order for each drive's EFI partition, and none of this system's for a partition that is gone, and on a host that was installed with both boot loaders, both; and `/etc/mdadm.conf` names every array and `mdmonitor` is active. Otherwise it prints one line, `FAIL:` and what is wrong, and exits 1. A `WARNING:` before `PASS` names each member with places the array can't read, and a BIOS boot loader that is older than the installed package.

`--degraded <drive id>` proves the host after that drive of the system array was failed, removed or replaced by a blank one: every array lacks exactly its member on that drive, runs, and the boot loader is checked on the other drives only.

The drives are the host file's ids; nothing is found by an array's or a kernel name. The host is read, never changed, and no secret is needed.

```text
autark8s host prove mirror <host> [flags]
```

**Examples**

```text
  autark8s host prove mirror xeon-w2145
  autark8s host prove mirror xeon-w2145 --degraded ata-EXAMPLE_HDD_6TB_S0000002
```

**Options**

```text
      --degraded string   the system drive, by its id in the host file, that was taken out
  -h, --help              help for mirror
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host prove](#autark8s-host-prove)	 - Prove, by reading a host and changing nothing, that it works as its host file says

## autark8s host pull

Replace a host file's hardware block with what its server has

**Synopsis**

Reads the memory, CPUs, uplink (its MAC, prefix and gateway) and drives of the server at the host file's `address` over SSH as `root`, with your `ssh` and its settings, and changes nothing on the server. It replaces the `hardware` block of `topology/hosts/<name>.yaml`, comments in it included, and prints each line it took out (`-`) and put in (`+`). The rest of the file keeps its values and comments; its blank lines, line breaks and quotes may change. It writes nothing when the block already states what the server has.

It never edits the `storage` block: when a drive it names has gone or changed, edit it yourself. Nor does it edit `cpus`: it compares the server's CPUs with `cpus.exclusive` and `cpus.shared`, names the CPUs a pool holds that the server lacks and the server's CPUs that no pool holds, and then exits non-zero.

```text
autark8s host pull <name> [flags]
```

**Examples**

```text
  autark8s host pull epyc-7502
```

**Options**

```text
  -h, --help   help for pull
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host reboot

Reboot hosts one after another, unlocking each

**Synopsis**

Reboots each host, unlocks it with `autark8s host unlock` when its system is encrypted, and waits until it answers, before the next goes down. Every VM on a host stops while it reboots.

The dry run lists, per host, the VMs that will stop. In a terminal it then asks; outside one it reboots only with `--apply`.

Each host is named by its file in `topology/hosts/`.

`--trace <file>` records the run in a new file that only you can read: Ansible's own log, with each step and the commands that reached the host. Ansible leaves out what the steps mark as secret.

```text
autark8s host reboot <host>... [flags]
```

**Examples**

```text
  autark8s host reboot host-1
  autark8s host reboot host-1 host-2 --apply
```

**Options**

```text
      --apply          make the change without asking; outside a terminal the change is made only with it
  -h, --help           help for reboot
      --trace string   record the run in this new file: Ansible's own log, with each step and how it reached the host
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host remove

Take a host that is gone for good out of the project

**Synopsis**

For a server that is off and never starts again with its disks, or a retired host whose VMs have all moved off. It changes the project only, and nothing on the server:

- in each `topology/clusters/<cluster>.yaml` that names the host, it takes the host out of `hosts`, gives each of its VMs the host you choose, or drops the VM, and adds that host to `hosts` when it is not there. A node pool left without nodes goes too. The rest of the file keeps its values and comments; its blank lines, line breaks and quotes may change
- it removes the host's VMs, disks and network from every cluster's OpenTofu state that holds them, also when the cluster's file no longer names the host
- it deletes `topology/hosts/<host>.yaml` and `ansible/inventory/host_vars/<host>.sops.yaml`, without decrypting it

Every VM on the host needs a decision: `--move <cluster>/<vm>=<host>`, or `--destroy <cluster>/<vm>`. In a terminal it asks for each VM you did not name; elsewhere it lists them and changes nothing. A moved VM starts with new, empty disks: every disk on the host is lost.

It shows the moves, the drops and the lost disks, and asks whether the server is off for good. Without a terminal it changes nothing unless given `--apply`.

A host without VMs that still answers is removed all the same, with a warning: wipe a retired server first, since `host wipe` does not work once its file is gone.

It refuses a host that has VMs and still answers over SSH, and a move to a host that is not in the project, has no room for the VM, or has a VM of the same name, and moves that put a cluster on no vSwitch on two hosts. It also refuses to leave a cluster with no host or no VM: move one of its VMs to another host. Dropping a cluster's last control plane while it keeps another VM is allowed: `cluster sync` then fails until its file has a control plane again.

A run that was cut short is finished by the same command. It builds nothing: https://autark8s.org/docs/latest/runbooks/remove-a-host-that-is-gone-for-good/ has the steps that bring each cluster it changed back. It reads the state of every cluster of the project first, so it needs your age key, and stops at one it can't read.

```text
autark8s host remove <host> [flags]
```

**Examples**

```text
  autark8s host remove epyc-7502
  autark8s host remove xeon-e3-1275v6 --move ci/ci-cp-1=xeon-w2145 --destroy ci/ci-services
```

**Options**

```text
      --apply                 make the change without asking; outside a terminal the change is made only with it
      --destroy stringArray   a VM of the host to drop, as <cluster>/<vm>; repeat it for each VM
  -h, --help                  help for remove
      --move stringArray      a VM of the host and the host it moves to, as <cluster>/<vm>=<host>; repeat it for each VM
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host replace-drive

Replace a failed drive of a mirrored system

**Synopsis**

For a host whose `storage.system.on` names an array of two drives. With no flag it only looks: it prints the drives and arrays, and the next command.

`--old <drive id>` takes that drive out of every array, so that it can be swapped. The drive may already be gone from the server. First it shows which drive goes, which one stays and what would be done; in a terminal it then asks, outside one it changes the host only with `--apply`. It refuses unless the other drive has a whole copy of every array and can start the host. At the end it prints the serial of the drive to have swapped, and of the one that must stay.

`--new <drive id>` fills the drive that was put in: it erases it, whatever is on it, and copies everything from the drive that stayed. First it shows both drives and what would be erased, and asks in the same way. It refuses a drive that the server uses. It then waits for the copies and prints how far they are. Ctrl-C is safe: the copy goes on without it.

The command never picks a drive. Given again after an interruption, it goes on where it was, and erases nothing that was copied.

```text
autark8s host replace-drive <host> [flags]
```

**Examples**

```text
  autark8s host replace-drive host-1
  autark8s host replace-drive host-1 --old ata-EXAMPLE_HDD_6TB_S0000002
  autark8s host replace-drive host-1 --old ata-EXAMPLE_HDD_6TB_S0000002 --apply
  autark8s host replace-drive host-1 --new ata-EXAMPLE_HDD_6TB_S0000003 --apply
```

**Options**

```text
      --apply        make the change without asking; outside a terminal the change is made only with it
  -h, --help         help for replace-drive
      --new string   the drive to erase and fill, by its name in /dev/disk/by-id on the host
      --old string   the drive to take out, by its id in the host file
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host unlock

Unlock the encrypted root of rebooted hosts

**Synopsis**

Answers the passphrase prompt of each host's initramfs over SSH with `luks_passphrase` from `ansible/inventory/host_vars/<host>.sops.yaml`, one host after another. The passphrase is held in memory only, and is typed after the prompt appears: an initramfs that answers before it asks is waited for, up to four minutes, as one with a drive of its mirror gone asks only after about two. It fails when the initramfs still asks for a passphrase afterwards.

Once every host has its passphrase, it waits until each installed system answers over SSH, so that the next command can reach it. It fails for a host whose system does not answer within ten minutes.

The host must answer with a key in `known_hosts`: a host with an unknown key gets no passphrase. Options after `--` go to `ssh` as they are.

```text
autark8s host unlock <host>... [-- <ssh options>] [flags]
```

**Examples**

```text
  autark8s host unlock host-1
  autark8s host unlock host-1 host-2
```

**Options**

```text
  -h, --help   help for unlock
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host update

Update every package of hosts

**Synopsis**

Updates every package on each host to the newest its repositories have, and Alloy to the version the release names. An Alloy that runs is restarted when its version changed; one that is off stays off. The dry run lists each package it would install or remove; in a terminal it then asks, outside one it updates only with `--apply`.

Each host is named by its file in `topology/hosts/`.

`--trace <file>` records the run in a new file that only you can read: Ansible's own log, with each step and the commands that reached the host. Ansible leaves out what the steps mark as secret.

```text
autark8s host update <host>... [flags]
```

**Examples**

```text
  autark8s host update host-1
  autark8s host update host-1 host-2 --apply
```

**Options**

```text
      --apply          make the change without asking; outside a terminal the change is made only with it
  -h, --help           help for update
      --trace string   record the run in this new file: Ansible's own log, with each step and how it reached the host
      --verbose        also show what changes in each file, line by line
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s host wipe

Erase every drive of hosts and power them off, without asking

**Synopsis**

Erases every drive of each host, from whatever Linux it runs, its installed system or a provider's rescue system, and tells it to power off. Nothing is installed. **Nothing on the drives can be recovered.**

**It never asks,** unlike the other host commands. Without `--apply` it changes nothing: it lists, per host, every drive of the server, what it holds and the VMs that run there. With `--apply` it erases them at once, running VMs included.

Every drive the server has is overwritten from start to end, those its host file doesn't name too, which takes hours on a large hard disk.

It checks the server's SSH key only against the entry in your `~/.ssh/known_hosts` for the host file's address (`<ip>`, or `[<ip>]:<port>` on another port than 22), and refuses a server that answers with another key. It does not check against `/etc/ssh/ssh_known_hosts`, the files or host names your `~/.ssh/config` sets, or `@cert-authority` lines. **With no such entry, it trusts the first key the server presents, for that run only,** as it does with `--accept-changed-host-key` even when the entry holds another key. The key is not saved, so the run with `--apply` trusts whatever answers then: before it, check the fingerprint at the provider and put the server's key in `~/.ssh/known_hosts` under that address.

It also refuses when something the jump into the installer needs is missing, such as a kernel that allows `kexec`, the host file's uplink on the server, or an admin's SSH key, and says what. A host with a drive that could not be erased, or that the installer doesn't show, stays on, and the command fails and names the drive. A drive that only the host file names is a warning.

Each host is named by its file in `topology/hosts/`.

`--trace <file>` records the run in a new file that only you can read: Ansible's own log, with each step and the commands that reached the host. Ansible leaves out what the steps mark as secret.

```text
autark8s host wipe <host>... [flags]
```

**Examples**

```text
  autark8s host wipe host-1
  autark8s host wipe host-1 host-2 --apply
```

**Options**

```text
      --accept-changed-host-key   for this run, trust the SSH key the server answers with, even when known_hosts holds another; a server with no key there is trusted without this
      --apply                     make the change, without asking; without it nothing is changed
  -h, --help                      help for wipe
      --trace string              record the run in this new file: Ansible's own log, with each step and how it reached the host
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s host](#autark8s-host)	 - Describe, install and run the project's hosts

## autark8s init

Make a folder an autark8s project

**Synopsis**

Makes the folder a git repository if it is not in one, and writes:

- `autark8s.yaml`, which marks it as a project's root;
- `mise.toml`, which pins this command, and `.mise/autark8s.toml`, which pins the tools it runs;
- `.mise/conf.d/autark8s-completion.toml`, which has mise load the shell's Tab completion for this command in a project on a release;
- `AGENTS.md`, the rules for coding agents working in the project;
- `.gitignore`, `.editorconfig`, `.gitleaks.toml` and Prettier's two files;
- `talos/oidc.yaml`, `ansible/requirements.yml` and `kubernetes/settings/`, with placeholder values;
- `dashboards/`, with the dashboards for this CLI release.

The folder is created if it does not exist. A file already there is kept; a project file already there stops it.

```text
autark8s init [directory] [flags]
```

**Examples**

```text
  autark8s init infra
```

**Options**

```text
  -h, --help   help for init
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects

## autark8s observability

Say where the project's telemetry and its alerts go

**Options**

```text
  -h, --help   help for observability
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s observability retention](#autark8s-observability-retention)	 - Change how long telemetry is kept
* [autark8s observability set](#autark8s-observability-set)	 - Send the project's telemetry to a cluster of it, or to an address
* [autark8s observability slack](#autark8s-observability-slack)	 - Change which tenants' alerts go to Slack
* [autark8s observability unset](#autark8s-observability-unset)	 - Stop sending the project's telemetry

## autark8s observability retention

Change how long telemetry is kept

**Options**

```text
  -h, --help   help for retention
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability](#autark8s-observability)	 - Say where the project's telemetry and its alerts go
* [autark8s observability retention list](#autark8s-observability-retention-list)	 - Show how long each tenant's signals are kept, and who says so
* [autark8s observability retention set](#autark8s-observability-retention-set)	 - State how long signals are kept
* [autark8s observability retention unset](#autark8s-observability-retention-unset)	 - Take out how long signals are kept

## autark8s observability retention list

Show how long each tenant's signals are kept, and who says so

**Synopsis**

Shows how long each signal of every cluster and of the hosts is kept, or of one of them, and who states it: the `cluster` in its topology file, the `project` in `autark8s.yaml`, or else the `platform`. The line `clusters` has the periods of every tenant without its own, such as a writer from another project.

It shows what the project's files state. A patch of your own of Mimir, Loki or Tempo that sets a period wins over that, and is not shown. `autark8s check` names the files of an LGTM that do not follow yet. The command reads no cluster, and changes nothing.

```text
autark8s observability retention list [scope] [flags]
```

**Examples**

```text
  autark8s observability retention list
  autark8s observability retention list ci
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability retention](#autark8s-observability-retention)	 - Change how long telemetry is kept

## autark8s observability retention set

State how long signals are kept

**Synopsis**

States how long LGTM keeps the signals: in `observability.retention` of `autark8s.yaml` for `clusters` and `hosts`, and in `telemetry.retention` of its topology file for one cluster, whose comments and layout may change. The scope is `clusters` for every cluster of the project, `hosts` for its hosts, or the name of one cluster, whose own periods win over those of `clusters`. The signals are `metrics`, `logs`, `audit` and `traces`; the hosts have no traces.

A period is a Prometheus duration of `24h` or more, such as `48h`, `30d`, `4w` or `1y`. The scope's other periods stay. A period the scope states already is named and left. When one can't be set, none is.

It also writes the files that follow for every cluster of the project that runs LGTM, and nothing else `autark8s cluster sync` would bring. Where none runs it, the command says that the periods have no effect yet.

A period that becomes shorter is named first: once the change has reached the cluster, what is older is deleted for good. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.

```text
autark8s observability retention set <scope> <signal>=<period>... [flags]
```

**Examples**

```text
  autark8s observability retention set clusters metrics=60d traces=4w
  autark8s observability retention set hosts logs=2y
  autark8s observability retention set ci logs=14d --apply
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for set
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability retention](#autark8s-observability-retention)	 - Change how long telemetry is kept

## autark8s observability retention unset

Take out how long signals are kept

**Synopsis**

Takes the periods the scope states for the signals out, so that the next one holds: for one cluster that of `clusters`, and otherwise the platform's. The scope is `clusters` for every cluster of the project, `hosts` for its hosts, or the name of one cluster, whose own periods win over those of `clusters`. The signals are `metrics`, `logs`, `audit` and `traces`; the hosts have no traces.

A signal the scope states no period for is named and left.

It also writes the files that follow for every cluster of the project that runs LGTM, and nothing else `autark8s cluster sync` would bring. Where none runs it, the command says that the periods have no effect yet.

A period that becomes shorter is named first: once the change has reached the cluster, what is older is deleted for good. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.

```text
autark8s observability retention unset <scope> <signal>... [flags]
```

**Examples**

```text
  autark8s observability retention unset ci logs
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for unset
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability retention](#autark8s-observability-retention)	 - Change how long telemetry is kept

## autark8s observability set

Send the project's telemetry to a cluster of it, or to an address

**Synopsis**

Sets `observability.ingest` in `autark8s.yaml`, where every host and cluster of the project sends its metrics, logs and traces, and writes the files of every cluster that follow from it, as `autark8s cluster sync <cluster> --files-only` does.

`--cluster` names the cluster of the project that is the ingest; it need not exist yet. Its address is `https://<cluster>.<dns.infra.zone>`, unless `--url` gives another. `--url` alone is an ingest outside the project. The command states the whole ingest: a `--url` you leave out is taken out.

A cluster runs Alloy when its topology file lists what it sends in `telemetry.signals`, as `autark8s cluster add` writes it. The ingest's own cluster runs it with the local writer. Any other runs it with the remote writer and its credential file, `controllers/alloy/alloy-ingest.sops.yaml`. A cluster whose own kustomization lists Alloy is left as it is.

The cluster `--cluster` names gets LGTM: the command writes the starter files of its folder, and lists it once nothing it waits for is missing. Until then it names each missing thing, and so does `autark8s cluster sync <cluster>`, which adds LGTM once you have filled the files in. An LGTM that is not the platform's is stated by its address alone, with `--url`.

With `--cluster`, the command makes the password of every cluster that sends and has none, and of the hosts, and brings each into the list of users the ingest accepts. With `--url` alone you make them, and a cluster runs no Alloy until then. No password is printed.

When the address is new, it names every password the project has before it asks: the new address will be sent them.

It stops before it changes a file when a cluster would lose an Alloy that its own kustomization adds to. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. It ends with what is left for you.

```text
autark8s observability set [flags]
```

**Examples**

```text
  autark8s observability set --cluster observability
  autark8s observability set --cluster mon --url https://observability.infra.example.com
  autark8s observability set --url https://telemetry.example.com
```

**Options**

```text
      --apply            make the change without asking; outside a terminal the change is made only with it
      --cluster string   the cluster of the project that is the ingest
  -h, --help             help for set
      --url string       the ingest's address, https://<host>[/<path>]; with --cluster, in place of the cluster's own name
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability](#autark8s-observability)	 - Say where the project's telemetry and its alerts go

## autark8s observability slack

Change which tenants' alerts go to Slack

**Options**

```text
  -h, --help   help for slack
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability](#autark8s-observability)	 - Say where the project's telemetry and its alerts go
* [autark8s observability slack add](#autark8s-observability-slack-add)	 - Give tenants a place for their Slack webhook
* [autark8s observability slack list](#autark8s-observability-slack-list)	 - Show which tenants' alerts go to Slack
* [autark8s observability slack remove](#autark8s-observability-slack-remove)	 - Stop sending tenants' alerts to Slack

## autark8s observability slack add

Give tenants a place for their Slack webhook

**Synopsis**

Gives each tenant of the project's ingest an empty place in the Slack file, `kubernetes/<ingest>/apps/lgtm/alertmanager-slack.sops.yaml`, and makes and lists the file when there is none. A tenant is a cluster that sends, the ingest's own cluster, or `hosts`.

Fill in each webhook with the `sops edit` the command prints, and sync the ingest's cluster: from then on the tenant's alerts go to its webhook. Until then they are sent nowhere, and `autark8s check` fails on the empty value.

A tenant that has a place already is named and left. When one can't get a place, none does. The command refuses a name that is no tenant, and a tenant with an Alertmanager config of its own, which decides where its alerts go. It refuses every tenant until the ingest's cluster runs LGTM with its own `apps/lgtm/`.

Making the file needs no age key; adding to it needs an admin's. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.

```text
autark8s observability slack add <tenant>... [flags]
```

**Examples**

```text
  autark8s observability slack add production hosts
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for add
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability slack](#autark8s-observability-slack)	 - Change which tenants' alerts go to Slack

## autark8s observability slack list

Show which tenants' alerts go to Slack

**Synopsis**

Shows whether the alerts of each tenant of the project's ingest go to Slack, or those of one tenant, and why not. It names a webhook that is no tenant's. It reads the project's files and no cluster, needs no age key, prints no webhook, and changes nothing.

```text
autark8s observability slack list [tenant] [flags]
```

**Examples**

```text
  autark8s observability slack list
  autark8s observability slack list production
```

**Options**

```text
  -h, --help   help for list
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability slack](#autark8s-observability-slack)	 - Change which tenants' alerts go to Slack

## autark8s observability slack remove

Stop sending tenants' alerts to Slack

**Synopsis**

Takes each tenant's webhook out of the Slack file, `kubernetes/<ingest>/apps/lgtm/alertmanager-slack.sops.yaml`, and writes the tenants' Alertmanager configs that follow, so its alerts are sent nowhere and still show in Grafana. With the last webhook the file goes too. It also takes out the webhook of a cluster that has left the project.

A name without a place in the file is named and left. The command refuses a tenant with an Alertmanager config of its own, which may read the webhook: change that config first, and take the webhook out with `sops edit`. When it refuses one, it changes none.

Taking out the last webhook needs no age key; any other needs an admin's. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.

```text
autark8s observability slack remove <tenant>... [flags]
```

**Examples**

```text
  autark8s observability slack remove production
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability slack](#autark8s-observability-slack)	 - Change which tenants' alerts go to Slack

## autark8s observability unset

Stop sending the project's telemetry

**Synopsis**

Takes `observability.ingest` out of `autark8s.yaml`, and Alloy with its credential out of what every cluster applies. The credential files stay in the project, so stating the ingest again brings each cluster back as it was.

It stops before it changes a file while a cluster needs Alloy or the ingest's name, and says what to take out first: an addition of the cluster's own to Alloy, Alloy in the cluster's own kustomization, or LGTM. It changes no host: one that sends goes on sending until you run `autark8s host configure` on it, which stops its Alloy. The hosts' password stays in the project too.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.

```text
autark8s observability unset [flags]
```

**Examples**

```text
  autark8s observability unset
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for unset
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s observability](#autark8s-observability)	 - Say where the project's telemetry and its alerts go

## autark8s repo

Say where the project's repository is, and which SSH host keys its Git host has

**Options**

```text
  -h, --help   help for repo
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s repo host-keys](#autark8s-repo-host-keys)	 - Compare the Git host's SSH host keys with the project's, and renew them
* [autark8s repo set](#autark8s-repo-set)	 - Set the repository the clusters sync from

## autark8s repo host-keys

Compare the Git host's SSH host keys with the project's, and renew them

**Synopsis**

Fetches the SSH host keys of the host in `repo.url` again, as `autark8s repo set` does, and shows which differ from `repo.known_hosts` in `autark8s.yaml`. The list then holds exactly the keys of this host: every other line goes, such as one for another host, a pattern, a line with a marker such as `@cert-authority` or an entry that is only a `#` comment, and is listed before the question.

A repository on github.com with nothing in `repo.known_hosts` is compared with the keys this release ships, which the bootstrap then uses.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. A key that changed without its host's admin saying so can be someone else answering: ask before you take it. A cluster that runs already gets the new keys from `autark8s cluster bootstrap <cluster> --only flux`.

```text
autark8s repo host-keys [flags]
```

**Examples**

```text
  autark8s repo host-keys
  autark8s repo host-keys --check
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
      --check   only compare, and exit 1 when the list is not exactly the host's keys
  -h, --help    help for host-keys
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s repo](#autark8s-repo)	 - Say where the project's repository is, and which SSH host keys its Git host has

## autark8s repo set

Set the repository the clusters sync from

**Synopsis**

Sets `repo.url` in `autark8s.yaml` to the URL every cluster's Flux reads this repository at, and renders `kubernetes/settings/repo-vars.yaml` from it. Without a URL it takes the one of the git remote `origin`, or of the remote the branch follows when there is no `origin`. Flux reads a repository with the cluster's SSH deploy key, so a remote such as `git@host:org/project`, or a github.com one over HTTPS, becomes its `ssh://` URL. Any other remote over HTTPS is not taken: give the repository's `ssh://` URL.

For an `ssh://` URL it also fetches the SSH host keys of the Git host, prints their fingerprints and puts them in `repo.known_hosts`: GitHub's from its API over HTTPS, any other host's with `ssh-keyscan`, which takes the first answer it gets. Compare those with what the host's admin publishes before you agree. The list then holds exactly these keys: every other line goes, such as one for another host, a pattern or an entry that is only a `#` comment, and is listed before the question.

In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. A cluster that runs already needs its bootstrap again for new host keys: `autark8s cluster bootstrap <cluster> --only flux`.

```text
autark8s repo set [url] [flags]
```

**Examples**

```text
  autark8s repo set
  autark8s repo set ssh://git@github.com/example-org/example-project
```

**Options**

```text
      --apply   make the change without asking; outside a terminal the change is made only with it
  -h, --help    help for set
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s repo](#autark8s-repo)	 - Say where the project's repository is, and which SSH host keys its Git host has

## autark8s secret

Make the project's secrets files, and keep them encrypted to the right keys

**Options**

```text
  -h, --help   help for secret
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s secret new](#autark8s-secret-new)	 - Make an encrypted secrets file, its values empty to fill in or generated
* [autark8s secret sync](#autark8s-secret-sync)	 - Write .sops.yaml from autark8s.yaml, and re-encrypt the secrets to match

## autark8s secret new

Make an encrypted secrets file, its values empty to fill in or generated

**Synopsis**

Writes a new `*.sops.yaml` at `<path>`, relative to the project's root, encrypted by its rule in `.sops.yaml`. Each `<key>` gets an empty value, to fill in with the `sops edit` command it prints. Each `--generate <key>` gets a random value of its own, 64 characters of `0-9a-f`, which the command does not print. Name a key once, one way or the other; with `--generate`, a `<key>` is not needed.

Under `kubernetes/` the file is a Kubernetes Secret, named by `--k8s-secret`, with the keys under `stringData`, and it must sit in a cluster's own folder. Elsewhere the keys sit at the top of the file.

It refuses a file that exists, a path no rule in `.sops.yaml` matches, and a `--generate` key that SOPS would leave in plain text, such as one ending in `_unencrypted` outside `kubernetes/`. The `sops-encrypted` check fails on the file until every key has a value.

```text
autark8s secret new <path> [<key>...] [flags]
```

**Examples**

```text
  autark8s secret new kubernetes/production/apps/zot/s3.sops.yaml access_key secret_key --k8s-secret zot/s3
  autark8s secret new dns/main.sops.yaml access_key_id secret_access_key
  autark8s secret new --k8s-secret my-app/admin kubernetes/production/apps/my-app/admin.sops.yaml username --generate password
```

**Options**

```text
      --generate stringArray   a key that gets a random value, which is not printed; repeat it
  -h, --help                   help for new
      --k8s-secret string      the Kubernetes Secret's <namespace>/<name>; needed under kubernetes/, and only there
      --type string            the Kubernetes Secret's type, such as kubernetes.io/dockerconfigjson (Opaque)
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s secret](#autark8s-secret)	 - Make the project's secrets files, and keep them encrypted to the right keys

## autark8s secret sync

Write .sops.yaml from autark8s.yaml, and re-encrypt the secrets to match

**Synopsis**

Writes `.sops.yaml` from the admins' and the clusters' age keys in `autark8s.yaml`: a rule per cluster that has a key, and one for what only admins read. Then it re-encrypts each secret git lists whose recipients are not its rule's, with the age key of the admin who runs it. A secret that loses a recipient gets a new data key. It names each file it could not re-encrypt, and run again it does only what is left.

With `--check` it writes nothing, needs no age key, and fails naming what it would change.

```text
autark8s secret sync [flags]
```

**Examples**

```text
  autark8s secret sync
  autark8s secret sync --check
```

**Options**

```text
      --check   write nothing; fail when .sops.yaml or a secret's recipients are not current
  -h, --help    help for sync
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s secret](#autark8s-secret)	 - Make the project's secrets files, and keep them encrypted to the right keys

## autark8s tofu

Run OpenTofu in one of the project's roots

**Synopsis**

Runs `tofu` in `tofu/<root>`, any folder under `tofu/` that has a `state.sops.yaml`, with what its state needs:

- its state and plans encrypted with the passphrase in that file;
- the state bucket's credentials from the root's `backend.sops.yaml`, when it has one;
- for `clusters/<cluster>`, when the project has `topology/clusters/<cluster>.yaml`, a Talos client certificate, valid 2 hours, made for the run.

The arguments after `--` are tofu's, and a path in them is relative to the root's folder. Run `-- init` first in a new root. It exits with tofu's own code.

```text
autark8s tofu <root> -- <tofu args>... [flags]
```

**Examples**

```text
  autark8s tofu dns -- init
  autark8s tofu dns -- plan
  autark8s tofu clusters/ci -- state list
```

**Options**

```text
  -h, --help   help for tofu
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects

## autark8s update

Move the project to a newer release of autark8s

**Synopsis**

Moves the project from the release it pins to the newest full release GitHub lists, or to `--to`, one release at a time, on a new branch `deps/autark8s` (`deps/autark8s-1`, … when the name is taken) made from HEAD, with one commit per release: `chore(deps): update autark8s to vX.Y.Z`. It changes only files, never a cluster or a host, and pushes nothing.

It takes every full release between the two, in version order, patches of older lines too: from v0.1.0 to v0.3.0, it passes each patch of v0.1 and v0.2. A target before v0.2.1 updates by its own rules, and skips a patch of an older line made on that line's release branch.

Each commit moves every pin of the release: `mise.toml`, `.mise/autark8s.toml`, `ansible/requirements.yml`, each cluster's OpenTofu modules and each cluster's OCIRepository. A project without `ansible/requirements.yml` gets it written anew, as a new project has it. The target's commit also raises, and never lowers, the versions of the platform's core parts in your files, where yours are older than a new project's: the Ansible collections and Mimir's `mikefarah/yq` image with its digest. It moves a collection from Ansible Galaxy to its GitHub repository, pinned by the commit of its release. The versions of the apps you deploy are yours. It also sets the OpenTofu providers of the platform's modules (talos, libvirt and sops) to the versions the modules need, in `versions.tf` and `.terraform.lock.hcl` of each cluster; your other providers stay as they are. It names what it leaves because it is yours or can't be compared, and a file git does not track, unless the update already changed it for the release's pins.

It refuses a project with uncommitted changes to tracked files, with untracked files where an update writes, with a pin on a folder, or whose pins name different releases.

Before it makes the branch, it verifies each release's Kubernetes artifact and OpenTofu modules on `ghcr.io` with `cosign`: signed by the release workflow of a-h-i/autark8s, run on the release's tag at a commit on `main`, or on `release/vX.Y` for the release's own minor line; a release on any other branch is refused. It pins the digest it verified. For a cluster whose artifact is on a mirror, the digest the mirror's tag names must be the same, whether or not the cluster pins one; the cluster gets a warning: its Flux deploys the release unverified. The modules on `ghcr.io` are pinned by `?digest=` alone, as OpenTofu takes no tag with a digest: a source by digest must name the modules of the release the project pins, verified the same way, or `update` refuses it. A cluster whose modules are on a mirror keeps its `?tag=`, checked like a mirror of the Kubernetes artifact, and gets a warning: OpenTofu fetches them unverified. It also verifies the tools archive when the update ends on a release that requires one. A check that fails stops the update before it changes anything; no flag skips one.

When this is not the CLI of the release it moves to, it downloads that release's CLI, verifies its build attestation with `cosign` against the same workflow, and runs it from a temporary folder, removed once it exits, to do the update. A CLI that fails the check is not run.

A release whose notes say it must be deployed on its own ends the update: `update` commits it, stops, and says to merge the branch, deploy that release by its notes, and run `update` again for the rest. When targeting v0.3.0 or later while any cluster still uses v0.1 DNS entries or keeps `tofu/clusters/<cluster>/dns.tf` beside `dns.infra.provider` or `DNS_DOMAIN`/`ACME_EMAIL` in `kubernetes/settings/dns-vars.yaml`, `update` refuses before verifying or branching if v0.3.0 is the first release to take, or ends cleanly at the last v0.2 commit (clearing `.git/autark8s-update/`) when earlier releases were committed, naming the affected clusters and linking https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/. `--to` names a newer release GitHub lists, a release candidate too; an older one is refused. A release candidate makes the changes of its release, so from a candidate a later one, or the release, moves only the pins unless its changes differ.

A v0.0 project's CLI has no `update`: its first update is started by hand with v0.1's or a newer CLI, as https://autark8s.org/docs/latest/runbooks/update-a-project/ says.

A step of a release can stop the update, for a file it could not merge or something for you to do: the release is left uncommitted in the working tree, the releases before it committed on the branch, and `update` exits with status 1, printing each file to fix and why, and the two commands that follow. Fix the files, then `autark8s update --continue` refuses while a file the stop named still has conflict markers or, for a YAML file, does not parse; otherwise it commits the release, with every other change to a tracked file, and goes on. `autark8s update --abort` refuses while a tracked file no step changed differs from HEAD; otherwise it checks out where the update started, discards the release's changes, removes the files its steps created, and deletes the branch. Both run in the CLI of the release the update moves to, and print their commands naming the CLI you started it with. A step or a commit that fails leaves the update to `--continue` and `--abort` too, and `update` prints both: `--continue` runs the release's steps again, or only commits a release that had stopped. Before it runs the steps again it refuses, naming them, while tracked files that no step changed have unstaged changes: `git add` commits them with the release, `git stash push -- <file>` leaves them out. Another `update` is refused while one is stopped or has failed.

At the end it asks to run `mise install` and `mise run ansible-deps`, and prints each release's notes: what to run on clusters and hosts is there.

```text
autark8s update [flags]
```

**Examples**

```text
  autark8s update
  autark8s update --to v0.2.0 --apply
  MISE_MINIMUM_RELEASE_AGE=0 mise exec autark8s@<release> -- autark8s update
```

**Options**

```text
      --abort       give up a stopped update: back to where it started, its branch deleted
      --apply       run mise install and mise run ansible-deps without asking
      --continue    commit the stopped release, once the files it named are fixed, and go on
  -h, --help        help for update
      --to string   the release to move to, a release candidate too (default: the newest full release)
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects

## autark8s vswitch

Manage the project's vSwitches

**Options**

```text
  -h, --help   help for vswitch
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s](#autark8s)	 - Create and maintain autark8s projects
* [autark8s vswitch add](#autark8s-vswitch-add)	 - Add a vSwitch's starter file to the topology
* [autark8s vswitch address](#autark8s-vswitch-address)	 - Change which public addresses a cluster on a vSwitch may hand out
* [autark8s vswitch cluster](#autark8s-vswitch-cluster)	 - Change which clusters are on a vSwitch

## autark8s vswitch add

Add a vSwitch's starter file to the topology

**Synopsis**

Writes `topology/vswitches/<name>.yaml` with the clusters on it, the public subnets given with --subnet and no public addresses; add those with `autark8s vswitch address add`. Use --hetzner to import ID, VLAN and subnets from Robot without changing membership.

```text
autark8s vswitch add <name> [flags]
```

**Examples**

```text
  autark8s vswitch add ingress --cluster ci
  autark8s vswitch add public --cluster small --subnet 192.0.2.0/28=192.0.2.1
```

**Options**

```text
      --cluster strings      a cluster whose nodes are on the vSwitch; repeat it
  -h, --help                 help for add
      --hetzner              import an existing Robot vSwitch by name
      --subnet stringArray   a public subnet routed to the vSwitch, as <network>/<mask>=<gateway>; repeat it, the order sets the routing tables
      --vlan int             the vSwitch's VLAN ID, 4000 to 4091 (default: the lowest no vSwitch has)
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s vswitch](#autark8s-vswitch)	 - Manage the project's vSwitches

## autark8s vswitch address

Change which public addresses a cluster on a vSwitch may hand out

**Options**

```text
  -h, --help   help for address
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s vswitch](#autark8s-vswitch)	 - Manage the project's vSwitches
* [autark8s vswitch address add](#autark8s-vswitch-address-add)	 - Give a cluster on a vSwitch public address blocks
* [autark8s vswitch address remove](#autark8s-vswitch-address-remove)	 - Take public address blocks from a cluster on a vSwitch

## autark8s vswitch address add

Give a cluster on a vSwitch public address blocks

**Synopsis**

Appends each block to the cluster's `addresses` in `topology/vswitches/<vswitch>.yaml`. Write a block as <address>/<prefix>; a bare address is one address, /32. A block the cluster already has is named and left. A block is refused when it breaks an address rule, such as holding the gateway or overlapping another cluster's block, as is a cluster that is not on the vSwitch. It changes no server and nothing at a provider.

The file is written anew: its spacing, comments and order may change.

```text
autark8s vswitch address add <vswitch> <cluster> <address>... [flags]
```

**Examples**

```text
  autark8s vswitch address add public small 192.0.2.2/32 192.0.2.8/30
```

**Options**

```text
  -h, --help   help for add
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s vswitch address](#autark8s-vswitch-address)	 - Change which public addresses a cluster on a vSwitch may hand out

## autark8s vswitch address remove

Take public address blocks from a cluster on a vSwitch

**Synopsis**

Takes exactly the blocks named out of the cluster's `addresses` in `topology/vswitches/<vswitch>.yaml`. Write a block as <address>/<prefix>; a bare address is one address, /32. A block the cluster does not have is refused, and nothing is taken out. It changes no server and nothing at a provider.

The file is written anew: its spacing, comments and order may change.

```text
autark8s vswitch address remove <vswitch> <cluster> <address>... [flags]
```

**Examples**

```text
  autark8s vswitch address remove public small 192.0.2.8/30
```

**Options**

```text
  -h, --help   help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s vswitch address](#autark8s-vswitch-address)	 - Change which public addresses a cluster on a vSwitch may hand out

## autark8s vswitch cluster

Change which clusters are on a vSwitch

**Options**

```text
  -h, --help   help for cluster
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s vswitch](#autark8s-vswitch)	 - Manage the project's vSwitches
* [autark8s vswitch cluster add](#autark8s-vswitch-cluster-add)	 - Put clusters on a vSwitch
* [autark8s vswitch cluster remove](#autark8s-vswitch-cluster-remove)	 - Take clusters off a vSwitch

## autark8s vswitch cluster add

Put clusters on a vSwitch

**Synopsis**

Adds each cluster under `clusters` in `topology/vswitches/<vswitch>.yaml`, with no public addresses, which `autark8s vswitch address add` adds. It changes no server and nothing at a provider. A cluster already on the vSwitch is named and left, with its addresses. One the project does not have, or one on another vSwitch, is refused.

The file is written anew: its spacing, comments and order may change.

```text
autark8s vswitch cluster add <vswitch> <cluster>... [flags]
```

**Examples**

```text
  autark8s vswitch cluster add ingress staging
```

**Options**

```text
  -h, --help   help for add
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s vswitch cluster](#autark8s-vswitch-cluster)	 - Change which clusters are on a vSwitch

## autark8s vswitch cluster remove

Take clusters off a vSwitch

**Synopsis**

Takes each cluster out of `clusters` in `topology/vswitches/<vswitch>.yaml`, with the public addresses it had there, and names those. The vSwitch's subnets stay. It changes no server and nothing at a provider. A cluster the vSwitch does not list is named and left.

The file is written anew: its spacing, comments and order may change.

```text
autark8s vswitch cluster remove <vswitch> <cluster>... [flags]
```

**Examples**

```text
  autark8s vswitch cluster remove ingress staging
```

**Options**

```text
  -h, --help   help for remove
```

**Options inherited from parent commands**

```text
      --project string   a folder inside the project to work on (default ".")
```

**SEE ALSO**

* [autark8s vswitch cluster](#autark8s-vswitch-cluster)	 - Change which clusters are on a vSwitch
