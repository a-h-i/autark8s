# The dev platform: decisions

The decisions in force, by topic, each with why, who decided and what was rejected. [design.md](design.md) describes the design; this file says why it is so.

A changed decision is edited in place. Its old form goes under "Rejected" only when the reason it was dropped still matters. The history is in git. (Ahmed, 2026-12-13)

## Scope and principles

### A dev platform in `dev-platform/`, which is also the sandbox

- **Decided (Ahmed):** a development platform in the top-level folder `dev-platform/`, for end-to-end tests and dev environments on a workstation. Not for CI. (2026-12-06)
- **Decided (Ahmed):** it is also the way someone evaluating autark8s tries it. An evaluator writes a project of their own with small hosts; the fixture project is not the only target. (2026-12-08)
- **Why:** autark8s needs little memory or CPU, so a whole project fits a workstation.
- **Follows (lead):** a stranger installs and runs it, not only the team. See Q12 and Q13.

### Small tools, and one root daemon

- **Decided (Ahmed):** the dev platform is a collection of small tools that each do one thing. The engine is operated through a CLI. A web server shows the platform's state through the same interface the CLI uses. (2026-12-06)
- **Decided (Ahmed):** privileged work on the workstation is acceptable, and it goes in one small daemon that runs as root on a Unix domain socket open to the group `autark8s-dev`. No other part runs as root. (2026-12-06)
  - **Why:** one place to enforce limits and safety.
  - **Rejected:** staying rootless like the VM tests, which can't give hosts real addresses or a real VLAN between them.
- **Decided (Ahmed, on the lead's proposal):** narrow verbs checked by the root daemon itself, sockets owned by systemd, and one versioned protocol that the CLI and the web server both speak, with the engine side a daemon. As in design.md section 6. (2026-12-06)
  - **Cost accepted:** more processes, and a protocol to keep compatible between them.

### The protocol and the module

- **Decided (Ahmed, on the lead's recommendation):** the protocol is HTTP with JSON over the Unix domain socket, versioned by path (`/v1/…`), with its types in one Go package. The dev platform is a Go module of its own in `dev-platform/`; the adopters' `autark8s` CLI does not carry it. (2026-12-10, #208)
- **Why HTTP with JSON:** Go's standard library is enough, `curl --unix-socket` debugs it, and the web server can speak it.
- **Rejected:** gRPC, which brings a code generator and a dependency into a daemon that runs as root, for streaming the requests do not need.

### Where the plan lives

- **Decided (Ahmed):** the plan is tracked, in `design/plans/dev-platform/`, and `design/plans/` stays off the website. (2026-12-06)

### The first target, and the size of hosts

- **Decided (Ahmed):** the first thing the dev platform must do is bring up the whole fixture project, with any number of clusters. Every cluster uses the same mechanisms, so the number does not change the scope. (2026-12-06)
- **Decided (Ahmed):** the dev platform presents the hardware a host file declares and overcommits the workstation. (2026-12-06)
  - **Rejected as the platform's rule:** sizing every project to the workstation.
- **Decided (Ahmed):** the fixtures and end-to-end tests the dev platform runs declare small hosts. Maintainers do not run 128 GiB hosts on a workstation. (2026-12-08)
  - **Why:** a host's size matters little, as long as it fits a couple of nodes. What a test must exercise is the mechanisms in the next line, not the size of production hardware.
- **Decided (Ahmed):** fidelity matters most where autark8s has mechanisms of its own: the vSwitch; HAProxy routing to the Kubernetes and Talos APIs; mismatched hardware, with SSD, NVMe and HDD drives that autark8s turns into arrays and encrypts; every remote writer reaching a central observability cluster. (2026-12-06)

## What the dev platform stands in for, and what it leaves to autark8s

### The engine is a local provider, driven by a CLI as Docker is

- **Decided (Ahmed):** the engine is a local provider of namespaces, servers, vSwitches and services that knows nothing of autark8s projects. A person drives it through a CLI as they drive Docker. Nothing in the dev platform reads a project or describes an environment; an end-to-end test is a script of CLI commands. As in design.md sections 1, 2 and 6. (2026-12-11)
- **Why per namespace:** removal stops a namespace's processes and deletes its data with nothing shared left behind; two copies of one project use the same zone, bucket and repository names; and hosts reach the workstation only on their own network's gateway.
- **Cost accepted, and since removed:** the script and the host files could drift apart, such as a drive's model or serial that the installer matches on. The probe now writes the host files' hardware ("A server is ordered from a buyer's description, and autark8s probes it").
- **Rejected:** an ordinary project as the dev platform's interface, applied to an engine (2026-12-06), and the lead's "something outside the engine reads a project and turns its topology into the engine's calls" (2026-12-11), withdrawn by the decision that nothing in the dev platform reads a project.

### No Robot stand-in, now or later

- **Decided (Ahmed):** the dev platform is provider-neutral, as autark8s is meant to be. It has no stand-in for Hetzner's Robot API. What a project needs from a provider, the engine offers directly. (2026-12-10)
- **Decided (Ahmed, on the lead's recommendation):** none is planned as a later adapter. `autark8s-robot` is covered by its own tests. (2026-12-10; closed Q17)
- **Why:** a stand-in is a second implementation of the Robot API that we would maintain, and it proves only that our two halves agree. The client's calls are covered at less cost by its own tests, and a Hetzner-shaped piece on the dev platform works against the provider-neutral flow.
- **Follows (lead):** attaching a host to a vSwitch is an engine verb.
- **Cost:** the Hetzner-specific sequence never runs end to end on a workstation. Only a real server proves it.
- **Changes when (lead):** `autark8s-robot` grows logic around Robot's behaviour, such as retries or recovery from a half-finished order, and that logic breaks in practice.
- **Rejected:** a Robot stand-in, one more daemon speaking the calls `autark8s-robot` makes, backed by the engine (Ahmed, 2026-12-06), with a Hetzner flow through it beside the provider-neutral one (2026-12-08). Replaced for the reasons above.

### Recovery is a force reboot or a new server; no rescue system

- **Decided (Ahmed):** no rescue system on the dev platform in the first iteration. A server is installed over SSH from the ordinary Linux it boots (the provider-neutral flow, below). A stuck server is force-rebooted, or removed and created again with its base OS. (2026-12-11; narrowed Q23)
- **Cost (lead):** a recovery that starts from a rescue system cannot be tried on the dev platform.
- **Rejected:** a stand-in for the provider's rescue (Ahmed, 2026-12-08). The install no longer starts from rescue, so rescue is needed only to recover a stuck server or a failed install (2026-12-08), and the dev platform recovers by force reboot or a new server instead (2026-12-11).

### autark8s needs a flow that assumes no provider

- **Decided (Ahmed):** autark8s needs a flow for describing, installing, recreating and retiring a host that assumes no provider specifics, only SSH to whatever Linux a server runs. Rescue is needed only for recovery. The dev platform runs this flow only. As in design.md section 7. (2026-12-08, issue #76)
- **Why:** the runbooks reach rescue only through Robot, so an adopter outside Hetzner has no documented path (findings.md, "The rescue step in the documented path"). The install required a system running from memory only because it was first built around Hetzner's rescue. Starting from the installed system leaves it untouched until the installer writes, so a power cycle brings it back.
- **Rejected:** shrinking a partition to bootstrap a second OS, and a distribution's rescue kernel entry (issue #76).
- **Still open:** which providers get a convenience like `autark8s-robot`. See Q14.

### Cluster DNS and certificates are additions to autark8s, not a modified chart

- **Decided (Ahmed, on the lead's finding):** clusters reach the local DNS server and CA through a DNS provider variant `rfc2136` and an issuer whose ACME server and CA bundle are settings. (2026-12-06)
- **Decided (Ahmed):** the `rfc2136` variant, the issuer's ACME server and CA bundle as settings, and trust for a private CA are additions to autark8s, not parts of the dev platform. They are tracked as the platform's own issues. (2026-12-12)
- **Proven (lead, from spikes):** the pinned cert-manager and external-dns do what design.md section 5 assumes (findings.md, "RFC 2136 and `caBundle` at the pinned versions, tried"). (2026-12-10)
- **Rejected:** a local Helm repository serving a cert-manager chart with the root certificate patched in. `caBundle` is a field of the ClusterIssuer, not of the chart.

### The issuer is `acme-dns01` in every project

- **Decided (Ahmed, on the lead's recommendation):** the platform's issuer is named `acme-dns01`, the same in every project, with its ACME server and CA bundle as settings. (2026-12-10; closed Q18)
- **Decided (Ahmed):** the old name `letsencrypt-dns01` stays as an alias for a couple of releases, so an adopter's Certificates keep working while they rename. (2026-12-10)
- **Why:** the name says how ownership is proven, which holds whichever CA is behind it. One name keeps the apps' manifests the same on the dev platform and in production, and serves an adopter with a private CA.
- **Cost:** a breaking change. An adopter's own Certificates that name `letsencrypt-dns01` must be renamed. The platform names it in about 42 places over 20 files.
- **Rejected:** keeping `letsencrypt-dns01` with a settable server, because the name is then wrong for any other CA; an issuer on the dev platform only (`autark8s-dev-issuer`), because the apps would need an issuer setting per cluster and the dev platform would stop matching production.

### The OIDC stand-in is a ready-made mock server, in the first iteration

- **Decided (Ahmed):** sign-in cannot wait. Observability and Kubernetes ship with OIDC, and it is how the first downstream uses them, so a dev platform without an issuer would leave the default path untested. (2026-12-06)
  - **Rejected:** the lead's proposal to defer it because a project can leave `issuer_url` empty.
- **Decided (Ahmed, taking the lead's option after a spike):** the stand-in is `navikt/mock-oauth2-server`, with one config file per claim shape. What it must do is in design.md section 7. (2026-12-06)
  - **Why:** its spike passed: HTTPS with our certificate, kubelogin, claims per user from a config file, userinfo, PKCE. A Kubernetes API server and Grafana accept its tokens (2026-12-10). See findings.md, "The mock OIDC server, tried" and "The mock OIDC server against an API server and Grafana, tried".
  - **Rejected:** an issuer of our own on `zitadel/oidc`, which failed Ahmed's rule of small effort and little code (about 22 storage methods and a login page to write; findings.md, "The OIDC stand-in"). Keycloak, the fallback had the mock server not been accepted, is not needed (2026-12-10).
- **Decided (Ahmed):** the mock server is taken as it is, also where it gives a token for a name that is no user. No filter is put before it. (2026-12-16; "Security findings known and left")
- **The build's calls (#556, 2026-12-16), for Ahmed's review:**
  - **Port 8444 of the first gateway,** beside the ACME service's 8443.
  - **The issuer is `https://oidc.<suffix>:8444/default`,** usable unchanged as a project's `issuer_url`. The mock server names an issuer by the first part of its path, so the URL cannot end at the port.
  - **The keystore is a PKCS#12 file the engine writes,** with `software.sslmate.com/src/go-pkcs12`, a small library that depends only on `golang.org/x/crypto`. Its password is derived from the certificate's key, so the record holds nothing new, and it is only in the configuration, a file of the user's alone.
    - **Rejected:** `openssl pkcs12`, a program the engine would need on every workstation; a password in the environment, which Podman shows.
  - **A new certificate or a change of users writes the files and restarts the server,** which reads them only as it starts. The signing key stays. **Cost:** a sign-in under way and refresh tokens are lost. An ID token is not, also one of a user just removed: it lasts until its end, which the sign-in page lets anyone set ("Security findings known and left").
  - **An unknown name is refused by the last rule of the issuer's configuration,** whose claims hold an end the server cannot read, so its token request fails with HTTP 500. The server has no setting that refuses a name. It holds at the issuer's own path only ("Security findings known and left").
  - **Every grant but the code flow and its refresh is refused,** by the first rule, in the same way.
  - **A start checks the key set:** a server that holds another key than the engine's is stopped. The server gives the engine's key to the first issuer it is asked for, so the engine asks for its own first. A restart that systemd makes after a crash is not checked ("Security findings known and left").
  - **`email_verified` is true with an email address, and both are absent without one.** `sub` is the user's name.
  - **Users are in the engine's record,** and `user add` needs the service to have been started, as a Git key needs its service. A stopped service takes the change at its start.
  - **`user add` does not change a user:** other roles or another address are refused, naming `user rm`.
- **Not proven (#556):** Ubuntu, a restart of the workstation itself, a certificate that ends by time, and the sign-in of kubelogin, Grafana, Radar, OpenBao and Forgejo against this service.

### A local Git service and an OCI registry

- **Decided (Ahmed):** the dev platform has a local Git service, in the first iteration, so that Flux syncs each cluster from the project's repository. (2026-12-10)
- **Decided (Ahmed, on the lead's recommendation):** the Git service is one per namespace, as DNS is, and it is Soft Serve. (2026-12-13; closed Q16)
  - **Why per namespace:** the reasons under "The engine is a local provider" hold for Git too.
  - **Why Soft Serve:** read and write access per key is built in, it is one small upstream image (60.7 MB, 14 to 17 MB of memory at rest), and Flux read from it and pushed to it in a spike (findings.md, "Soft Serve as the Git service").
  - **Rejected:**
    - One service shared by every namespace: it needs an access model of which namespace reads which repository.
    - sshd with `git-shell` and a forced-command wrapper: it passed the same access checks, but needs an image of our own to build and keep current.
    - Forgejo: heavier, with an admin user and an HTTP API to set up.
    - Gitolite: configured by pushes to an admin repository, and its images are stale.
- **Decided (Ahmed):** a person pushes a repository to the service as to any remote. The engine mirrors no working tree. (2026-12-13)
  - **Why:** it is what an adopter does with their Git host, a deploy stays a commit, and the engine reads no project.
- **Decided (Ahmed):** the service holds repositories a person adds by name, and nothing maps a namespace to one project: a project may have two namespaces set up differently. (2026-12-13)
  - **Rejected:** one repository with a fixed name per namespace, made by the engine (the lead's proposal).
  - **Why a repository is added, not made by a push:** Soft Serve grants access per repository, so the engine must know a repository to give the namespace's keys access to it.
- **Decided (Ahmed, on the lead's recommendation):** a key is registered for a namespace, as read or write, and applies to every repository of that namespace. (2026-12-13)
  - **Why:** a namespace's repositories belong together, so access per repository is bookkeeping with nothing to protect.
- **Decided (Ahmed, on the lead's recommendation):** the service listens on port 2222 of the namespace's first gateway. (2026-12-13; part of Q10)
  - **Why:** a user cannot bind port 22 and the workstation's own SSH server may hold it. An SSH URL carries a port.
- **Decided (Ahmed):** the Git service starts on demand, by `service start git --namespace <ns>`, not with every namespace. `service rm git` removes the service and its repositories. (2026-12-13, #432)
  - **Why:** not every namespace needs a Git host, and creating a namespace should not pull a second image.
  - **Rejected:** a Git service with every namespace, as the DNS service is.
- **Decided (the lead, in the build of #432):** how the engine runs the Git service, as in dev-platform/README.md, "The Git service". (2026-12-13)
  - **Closed from its first start:** Soft Serve v0.12.4 takes anonymous access and keyless access from its environment, over its own settings on every check, so the engine starts it with `no-access` and keyless off and no one reaches it open. Soft Serve's `settings` command cannot open it.
  - **The admin key:** an ed25519 key the engine makes and keeps in its record, as the TSIG secret is; it drives Soft Serve over SSH in-process, checking the host key the engine made, and is never served, logged or written to a file.
  - **The SSH client is `golang.org/x/crypto/ssh`,** a direct dependency of the engine alone. Why: the engine must check the host key it made and keep the admin key in memory, and Go's standard library has no SSH client. Rejected: running the `ssh` command, which would need the private key in a file.
  - **Kept in line with the record:** each request and each start reads what Soft Serve holds over one connection and changes only what differs, since Soft Serve refuses to make what exists. The engine knows a key's user by the key the record holds, not by its name, which the user may change: every other user loses every key and is deleted, or kept without a key when it owns a repository it pushed, since Soft Serve will not delete it. Each repository the engine made has its collaborators set to the record's keys and access on every sync. A repository being removed stays in the record until Soft Serve has deleted it; a repository the record never held is left alone.
  - **A repository is added to a running service only,** and a name a key made by pushing is refused: only a running Soft Serve says which names a push took. A repository is recorded as being added until the sync has made it: a name still being added that Soft Serve holds as public was taken by a push, since the engine makes its own private, and is given up. One the engine has made stays the record's whatever a key does to it; each sync makes it private again.
  - **Rejected:** opening a window and closing it with `settings` after the first start (the spike's way); a second admin path through Soft Serve's database; deleting a removed key's user only, which Soft Serve refuses while it owns a repository.
- **Needs from autark8s:** a Git host that is not GitHub, for the bootstrap's host keys and for image automation's push (#429).
- **Decided (Ahmed):** one of the services is an OCI registry, which serves the platform to Flux. (2026-12-12; closed Q15) Which software and how it runs: "The registry is zot, open to pull, and mirrors the public registries".

### The registry is zot, open to pull, and mirrors the public registries

- **Decided (Ahmed, on the lead's proposal after a spike):** the registry is zot, one per namespace, started on demand as the kind `registry`, at `registry.<suffix>` with a certificate from the namespace's ACME service. (2026-12-16; closed Q10)
  - **Why zot:** a user who may only read, from a file; a new certificate served with no restart; signatures kept as referrers; deleted images cleaned up by itself; one instance mirrors every upstream. A cluster's Flux took the platform's artifact from it and verified its signature. The platform already has zot as a component (findings.md, "zot as the registry, tried").
  - **Rejected:** CNCF distribution. It is smaller, and its users all read and write; its mirror takes one upstream each, and ends at its start when the upstream cannot be reached.
- **Decided (Ahmed, on the lead's proposal):** anyone who reaches it pulls, and a push needs the namespace's one credential, which the engine makes and `service show registry` prints. (2026-12-16)
  - **Why:** the platform's artifacts are published so, open to read. autark8s gives Flux no credential for the artifact, and `autark8s update` cannot sign in to a registry; with open reads only the private root is left for a cluster to trust (#456).
  - **Cost:** another user of the workstation pulls what is pushed there.
- **Decided (Ahmed):** it mirrors `docker.io`, `ghcr.io`, `quay.io` and `registry.k8s.io` from its first start, each under its own path, filled only when an image is asked for. No one pushes under a mirror's path. (2026-12-16)
  - **Why:** a dev platform builds the same cluster again and again, and each build pulls the same images. The platform's own zot component is such a cache.
  - **Rejected:** no mirror in the first build (the spike's and the lead's first proposal): its cost is zot's full image, 253 MB and about 53 MB at rest against 111 MB and 28 MB, and nothing until a cluster is pointed at it.
  - **Cost:** a cluster uses it only with a Talos patch for the mirrors and the root, which a project adds by hand until autark8s has a setting (#456). The cache grows, so it has a rule for what it drops, and `service rm registry` removes it.
- **The build's calls (#557, 2026-12-16), for Ahmed's review:**
  - **Port 5000,** where a person expects a registry. zot's own default, 8080, is one a person's own programs often take.
  - **The password is 26 random characters, kept in the engine's record** as the S3 service's secret key is, since `service show registry` prints it. zot reads its bcrypt hash from a file of mode 0600. The user is `autark8s-dev-<namespace>`, no secret.
  - **Without a credential** it answers pulls, the list of repositories and tags, and its health paths. zot's only extension in use is the mirrors: search, metrics, management and the web console are off. Its profiles (`/v2/_zot/pprof/`) are part of the binary, and closed to everyone, the credential included, because the configuration names no admin (`adminPolicy`).
    - **The list is open because pulls are:** it names only what anyone may pull. zot can ask for the credential there (`disableAnonymousCatalog`), and the tags of a repository whose name is known would stay open.
  - **Under a mirror's path no rule names a user who writes,** so there the credential may only read.
  - **A mirror keeps an image 30 days after its last pull,** by tag or by digest, and zot looks every hour. A cluster built once a month still finds its images, and a version no one builds with goes.
    - **Each mirror is a store of its own in zot** (`subPaths`), so that its `gcDelay` is 30 days too. zot drops an index none of whose platforms was pulled, as after a lookup of a tag, at the age of `gcDelay`, whatever the retention says; at an hour, such an image went at the next sweep. What is pushed keeps the delay of an hour, so a deleted artifact's space comes back.
    - **Cost:** another lookup does not lengthen the 30 days of an image only looked up. It is fetched again at the next one.
    - **Rejected:** a limit on the size. zot has none on the total, only on one repository's size and on the count of repositories (`maxRepoBytes`, `maxRepos`; not tried). A count of tags, which says nothing of what a build needs.
  - **A mirror waits 30 seconds for its public registry to say what a tag is,** then serves what it holds. Without that limit, zot waited over four minutes on a connection that had gone silent, before it served an image it held.
    - **The same limit holds for an image it does not hold,** whose pull then fails. At 10 seconds, a first pull failed from a round trip of about a second on; at 30 seconds it works at two seconds, and fails at three.
    - **Cost:** while a public registry is silent, each pull by tag of a held image takes 30 seconds.
    - **Rejected:** no limit, with one retry in place of zot's three. It bounds only silence, but took up to 50 seconds for a held image, failed at three seconds too, and lets a layer's download fail sooner.
  - **One request may take an hour,** where zot's own limit is a minute. A first pull is answered once the whole image was fetched, so with a minute an image that takes longer to fetch was cut off.
  - **Outside the mirrors, an image no tag names is dropped after an hour,** and a signature goes with its image. Without that rule, a deleted artifact's signature stayed.
  - **A new certificate is written in place and the running zot serves it.** The start then checks the certificate the registry sends, and restarts zot when it is not the new one.
  - **It is in the namespace's network, as every service is** (2026-12-16, #546), and its mirrors go out through the namespace's pasta. It listens on the gateway alone: on every address it would also answer at the way to the internet's.
  - **It looks the public registries up at the workstation's resolver,** where the other services ask the namespace's DNS service. Why: a mirror works while that one is stopped, and a zone the user adds, such as one for `ghcr.io`, does not change where a mirror goes.
- **Not proven (#557):** a Talos node pulling through the mirrors (the patch in dev-platform/README.md is checked with `talosctl validate` only); the cache at its real times and over many builds, as the live proof shortens them; Ubuntu; a restart of the workstation itself; a certificate that ends by time.

### A private CA: a root the root daemon makes and keeps no key of, and the engine's intermediate

- **Decided (Ahmed):** the workstation trusts the root automatically. Using the dev platform needs no trust step by the user. (2026-12-14)
- **Decided (Ahmed, changed 2026-12-14, "let's do c"):** the root daemon makes each user's root, signs one intermediate CA with it for the engine's public key, installs the root in the system trust store and answers both certificates. The root's key exists only in the daemon's memory during the request, and is never written. The engine's CA is that intermediate: the engine makes its own key, keeps it in its record as it keeps the TSIG secret, and never holds a root key. (2026-12-14)
  - **Why:** Java ignores a name constraint on a trusted root and enforces it on an intermediate, and GnuTLS ignores a root's purpose. With the limits on an intermediate, the gaps found in the review of #455 cannot come back later as a vulnerability. What every user of the workstation trusts then has no key.
  - **Why the engine still holds a CA:** a service's certificate must exist before the service starts, and the engine is what starts it. No container, image or API is added.
  - **Rejected:** the engine holding the root's key (the form built first, in #455). A JVM that reads the system store then accepted a leaf of the root for any name, and GnuTLS a client certificate for any subject.
  - **Rejected:** deleting the root from Java's store after each rebuild. Fedora rebuilds that store on every `update-ca-trust`, and on Debian it needs a JVM under the daemon's sandbox, so the root would come back.
  - **Rejected:** step-ca as the CA of everything, which would run in every namespace from the start to sign one certificate.
- **Decided (Ahmed, on the lead's recommendation):** the CA is shared by all of a user's namespaces. (2026-12-14)
  - **Why:** a running program keeps the roots it loaded, so a root per namespace would leave each new namespace untrusted by whatever already runs. A shared root is installed once.
  - **Cost:** one user's namespaces trust each other's certificates.
  - **Rejected:** a root per namespace, removed with it (the lead's proposal before the spike).
- **Decided (Ahmed):** the root is removed only by an explicit command or by removing the dev platform, never with a namespace. (2026-12-14)
- **Decided (Ahmed, on the lead's recommendation; changed 2026-12-14 and 2026-12-16):** the limits sit on the intermediate, and on the root too: a critical name constraint to names under `u<uid>.autark8s.internal` and to no address (email addresses and URIs closed but under that name), server authentication only, and a path length that lets the engine sign one more CA below it and no deeper. (2026-12-14)
  - **Why:** the intermediate's key sits in a user's record. Without the limits a member of the group could sign for any site, for every user of the workstation, which is more than the group gives.
  - **Proven (lead, from a spike):** every client tried enforces the name limit, and both address families must be in it (findings.md, "A private root in the system trust store, tried"). With the chain of two, Java enforces it too (findings.md, "The chain of two, tried").
- **Decided (Ahmed):** the allowed ranges and the names' domain are written once in the module, in the `protocol` package, and the rule for the CA lives once, in one package: the root daemon builds the root and the intermediate with it, and the engine checks what it received with it. (2026-12-14)
- **Decided (Ahmed, changed 2026-12-14):** the ACME service is step-ca, one per namespace, started on demand. It sits one level below the engine's intermediate: the engine signs a CA for it, and it never holds the engine's key. (2026-12-14; part of Q10)
  - **Tried:** findings.md, "step-ca below the engine's intermediate, tried". How it runs and who it serves: "The ACME service is step-ca, and every HTTPS service takes its certificate from it", below.
- **Decided (Ahmed, changed 2026-12-15):** the engine signs CA certificates only: one for each namespace's ACME service. Its HTTPS services take their certificates from that service, and serve a chain of three: the certificate, the ACME service's CA, then the intermediate. (2026-12-15)
  - **Rejected:** the engine signing its services' certificates itself, with its intermediate (the form of 2026-12-14, never built), and before that straight from a root.
- **Decided (Ahmed, on the lead's proposal):** `autark8s-dev ca show` prints the root, and `autark8s-dev ca rm` removes the engine's CA and the root from the trust store. The CA is made and the root installed when the first HTTPS service needs it, by no command. (2026-12-14)
- **Decided (Ahmed):** the first build covers the system trust store only. Browsers on Debian and Ubuntu, which do not read it, wait until someone reports the need or we want it. (2026-12-14)
  - **Cost:** there a browser warns on a cluster's pages until the user trusts the root in it by hand.
- **Decided (Ahmed):** until an HTTPS service needs the CA, `ca show` makes it when there is none. (2026-12-14, #450)
- **Decided (Ahmed, on the lead's recommendation):** the root and the engine's intermediate keep their long lifetime and are not rotated in this build. Short lifetimes belong to what the engine signs below its CA. (2026-12-14, #455)
  - **Why:** the root's key is gone, so the pair can only be replaced together, and a new root must be handed again to everything that trusts it. The workstation's store takes it automatically; a cluster does not, until autark8s has one place where a project names its private root (#456).
  - **Short lifetimes:** a service's certificate, and later the ACME service's intermediate. The engine reissues those itself, and nobody notices, since the root stays. Each comes with the service that needs it, not with this build.
  - **Rotating the pair** is a later step that #456 makes possible: the store holds a user's old and new root during an overlap, the engine reissues under the new one, and the project's one setting is updated. Nothing in this build blocks it.
  - **What a rotation would protect against:** a leaked engine record, whose key is useful only where its root is trusted (the same workstation and the clusters given it) and only within the limits.
  - **Rejected:** the root daemon keeping the root's key to sign short-lived intermediates on request. It keeps the root stable for clusters, but puts a long-lived key that Java treats as unlimited on disk, makes the daemon a permanent signing service, and breaks the rule that the daemon keeps no state.
- **The build's calls (#450, 2026-12-14), for Ahmed's review:**
  - **The rule** is the package `dev-platform/internal/rootca`. It writes the name constraint once, as bytes: the DNS name it is for, email addresses and URIs at hosts under it, and every address excluded. The name is the user's, `u<uid>.autark8s.internal`, on the root and the intermediate, and the namespace's suffix on an ACME service's CA (changed 2026-12-16). `Issue` puts those bytes in the root and the intermediate; `CheckIssued`, the engine's check, requires them byte for byte, critical, on both, with server authentication only and the path lengths, the intermediate for the engine's key and signed by the root, and the root the caller's and self-signed.
  - **The root's key is a local of `rootca.Issue`,** which answers only the two certificates' DER. Nothing encodes, writes or answers it, and the daemon writes nothing but the root's certificate. A reviewer sees it in `Issue`'s signature and body; Go cannot wipe the key's memory, which the garbage collector frees after the request, and the daemon exits when idle.
  - **What the daemon judges is a public key:** one ECDSA P-256 key, as a DER SubjectPublicKeyInfo, nothing after it. Anything that is not one key is `invalid`; an RSA, Ed25519 or other curve's key is `refused`. One key type, since the engine makes the key itself and every client the spike tried takes P-256. No proof of possession: a member who asks for an intermediate of a key they do not hold gets a certificate they cannot sign with, under a root that replaced their own.
  - **The daemon no longer takes a certificate from a member,** and its check of one is removed with its tests: less code that judges hostile input.
  - **Root and intermediate are both valid 10 years, in the same window.** An intermediate cannot outlive its root, and a new intermediate needs a new root, since the root's key is gone; a shorter intermediate would only replace the root sooner. This build does not rotate them (see the decision on lifetimes above); `ca rm` and `ca show` make a new pair.
  - **Path lengths:** root 2, intermediate 1, so the engine can sign one CA below it (a namespace's ACME service) and that CA none.
  - **Subjects:** `O=autark8s-dev, CN=autark8s-dev root CA of uid <uid>` for the root, `CN=autark8s-dev CA of uid <uid>` for the intermediate. The root's file is `autark8s-dev-uid-<uid>.pem` in Fedora's anchors, `.crt` in Debian's. Whose a root is, is in its file's name and its subject: no state file.
  - **The requests:** `PUT /v1/trusted-root` with `{"public_key"}` makes the caller's root, in place of their last one, and answers the root and the intermediate; `GET` answers the caller's root in the store; `DELETE` removes it. At the engine, `PUT` and `DELETE /v1/ca`, for `ca show` and `ca rm`.
  - **One request on a user's root at a time:** a second, while one makes or removes it, is refused as `conflict`. The engine sends one at a time, so only a member calling the daemon directly meets it.
  - **A request cut off converges without a person.** The daemon finishes a request whose caller left, so a root may be in the store whose intermediate never reached the engine. No one can sign under it. The engine asks only when it holds no CA, or the store does not hold its root, so its next `ca show` asks again and the new root replaces that one. Two `ca show` at once make one CA: the engine handles one CA request at a time, and the second finds the first's CA and the store holding its root.
  - **A CA that is not working is replaced by `ca show`:** one the rule refuses, or one whose root the store no longer holds, as after a root taken out behind the engine or the daemon removed and installed again. The engine no longer puts its root back at its start: the daemon takes no certificate.
  - **A lost engine record:** the next `ca show` makes a new CA, whose root replaces the old one in the store. `ca rm` with no CA held still has the daemon take the user's root out of the store, such as one a cut-off request left.
  - **The store family** is told by its tool and its folder: `update-ca-trust` and `/etc/pki/ca-trust/source/anchors` for Fedora, `update-ca-certificates` and `/usr/local/share/ca-certificates` for Debian and Ubuntu. Neither or both is refused as unsupported, with nothing changed. Fedora uses the anchors folder and `update-ca-trust extract`, not `trust anchor`, so the file's name says whose it is.
  - **A removal repeated finishes one cut off:** the daemon rebuilds when it deleted the anchor, or the bundle still holds the user's root, and checks the bundle after. The record marks a CA being removed before the daemon is asked, so a `ca rm` cut off is finished by the same command, the next `ca show` or the next start.
  - **`ca rm` with a CA held is refused while a namespace exists.** Nothing uses the CA yet; once services do, removing it under a namespace would leave their certificates untrusted.
  - **Of the ways to close other purposes,** the build uses the CAs' own purpose (server authentication only), which Go, GnuTLS and NSS hold a leaf to, OpenSSL for every purpose but code signing, and Fedora's store reads to keep the root out of its email and code-signing bundles, and the email and URI limits. **Not used:** trust for server authentication set in the store, which Debian's store cannot hold; a subject limit, since a directory-name limit makes Go refuse every certificate under the CA.
  - **If a later service needs client certificates** under the CA, this rule changes then.
  - **No IPv6 address (review of #455, 2026-12-14):** the limit excludes `::/0`. With IPv4 ranges only, Debian's and Ubuntu's GnuTLS read IPv6 as unlimited and accepted a server certificate for any IPv6 address, IPv4-mapped ones included. With all of IPv6 excluded, every client on all three systems refuses every IPv6 address, and Java alone takes the IPv4-mapped form of an allowed address as that IPv4 address, within the limit; a permitted IPv6 range would leave its own addresses open (findings.md, "IPv6 under the limit, tried"). The exclusion is the rule's own, in `internal/rootca`: the platform is IPv4 only, so `protocol` holds no IPv6 range.
  - **Why exact and not "no wider":** exact is one comparison to get right. `ca show` checks the CA it holds with the rule again, so a release that changes the rule replaces the CA at the next `ca show`.
  - **The engine's record** changes the table of #455's first form in place (`ca`: the engine's key, the intermediate, the root, the state). That form was never released or merged, so a record from it is not supported; a record from `main` and a new one both reach the `ca` table.
  - **Removing the dev platform** runs `autark8s-dev-netd --remove-roots` as root before the daemon is removed: it deletes every user's anchor and rebuilds the store. Removing the engine runs `ca rm` first.
  - **The unit:** the root daemon may write the trust store's folders only (`ReadWritePaths`), and its `UMask` is `0022`, since Debian's tool writes the bundle with the process's umask and every user must read it.
- **Needs from autark8s:** a way to hand a private root to each part of a cluster that calls an HTTPS stand-in (#456, Q19; findings.md, "Which parts of autark8s need a private root").

### The ACME service is step-ca, and every HTTPS service takes its certificate from it

- **Decided (Ahmed):** the ACME service is built before object storage, and the engine's HTTPS services take their certificates from their namespace's ACME service, through ACME with the DNS-01 challenge, as cert-manager in a cluster does. (2026-12-15)
  - **Why:** the services then prove the path a cluster takes.
  - **Cost (the lead's objection, recorded):** an HTTPS service cannot start without its namespace's ACME service; the engine carries an ACME client; a service serves a chain of three.
  - **Rejected:** the engine signing its services' certificates itself (the lead's recommendation).
- **Decided (Ahmed, on the lead's recommendation):** (2026-12-15)
  - **A certificate carries names only, no address.** An address needs a challenge on port 80 or 443 of that address, which a user's service cannot hold. A service is reached by a name under its namespace's suffix.
  - **The ACME service's CA repeats the limit,** so step-ca itself refuses a name outside it. Changed 2026-12-16: it is narrower, the namespace's suffix, and step-ca itself holds only to the widest of its chain ("Names are under the user and the namespace").
  - **A certificate lasts 30 days,** step-ca's default and its most. cert-manager renews its own. The engine asks again when a service starts with under 10 days left; a service that runs past its certificate's end without a start shows so in `service ls`.
  - **Names:** the kind `acme`, started on demand by `service start acme --namespace <ns>`, on port 8443 of the namespace's first gateway.
- **Proven (lead, from a spike):** step-ca with a handed CA below a root with no key, the limits through three levels, cert-manager at the pinned version, and the DNS-01 challenge against BIND with TSIG (findings.md, "step-ca below the engine's intermediate, tried").
- **The build's calls (#516, 2026-12-15), for Ahmed's review:**
  - **How step-ca finds the challenge's record:** it and the DNS service are in the namespace's network, and BIND listens on port 53 of its loopback, where it answers from the namespace's zones alone.
    - **Why:** the lookups decide who gets a certificate the whole workstation trusts, so no other user may answer or read them, at any time. Only the user's own processes can enter that network, so this holds while BIND runs, while it is down, and before it first starts.
    - **step-ca's resolver is pinned** to port 53 of the loopback (`--resolver`), whatever its container's says.
    - **Rejected, for the same port:** lookups over TCP alone, with a check of who owns the listener. It leaves the moments when BIND is down, and rests on step-ca's resolver honouring `use-vc`, which was not tried.
    - **step-ca runs on when BIND crashes,** and issues nothing until BIND is back: its lookups fail, inside the namespace.
    - **Rejected:** the workstation's resolver: it also answers other namespaces' zones, so a name there could be proven, and it caches. A relay in step-ca's container, or a second BIND beside it: one more thing to run and to fail.
  - **step-ca signs for names under the namespace's suffix alone** (review of #519; changed 2026-12-16): the template of its certificates fails for any other name. It listed the namespace's zones before, and a zone added or removed started the service again.
    - **Why a template, not step-ca's name policy:** the policy's `*.<suffix>` holds one label only, so it refuses `*.s3.<suffix>`. The template holds any depth.
    - **Cost:** step-ca refuses at the end of an order, with the answer `serverInternal`; the reason is in its log.
  - **The two services run together:** `service stop dns` stops the ACME service first, and whatever starts the DNS service starts a recorded ACME service after it.
  - **The ACME service's CA** is made by `rootca.IssueACME` and checked by `rootca.CheckACME`, with the rule's name constraint for the namespace's suffix and path length 0. Its subject is `O=autark8s-dev, OU=<namespace>, CN=autark8s-dev ACME CA of uid <uid>`.
  - **It lasts a year, and never longer than the engine's CA.** A start with under 90 days left signs it again for the same key, as does a start after the engine's CA was replaced. No one gives this CA to a client, so nothing has to follow it. In the last 90 days of the engine's CA, which lasts 10 years, every start signs it again, since it cannot outlast the engine's. This is meant: it costs a restart of step-ca, and a rule for it would cost more.
  - **Its key is in the record,** as the TSIG secret is, and in the file step-ca reads, mode 0600. **No ACME account key is kept:** the engine makes one for each order and forgets it, since a certificate is ordered about every 20 days.
  - **The engine's certificates** are kept in the record, one per service, with their key and chain. The function that answers one is called by a service's start, under the engine's lock. It answers the recorded one while it is for the same names, chains to the current root and has 10 days left, and otherwise orders another, starting the ACME service when it is stopped.
  - **step-ca's renewal without a challenge is off** (`disableRenewal`). It would be refused anyway, since it needs a certificate for client authentication and the CAs allow servers only.
  - **No new request:** `acme` is a kind in the requests every service has. `service show acme` adds the directory's URL and the root.
  - **`service rm acme` removes the CA and the accounts,** and what was issued is accepted until it ends: nothing revokes it. dev-platform/README.md says so.
  - **`ca rm` is unchanged:** it is refused while a namespace exists, so no ACME service can be there. When `ca show` replaces a broken CA, a running ACME service issues under the old one until its next start.
- **Proven once, with lifetimes of 5 minutes (#516):** step-ca renews its own endpoint's certificate, and the engine replaces a certificate that expired, both in real time (findings.md, "step-ca below the engine's intermediate, tried"). The live proof in the repository moves the engine's clock instead.
- **Not proven (#516):** Ubuntu.
- **Needs from autark8s:** the issuer's ACME server and CA bundle as settings (#147), the `rfc2136` variant (#146), and trust for a private root in a cluster (#456).

### Object storage is RustFS, with its certificate from the ACME service

- **Decided (Ahmed):** the S3 stand-in is RustFS, with no spike to compare it first. (2026-12-15)
  - **Why:** it has versioning and object lock, so a user tests those without a second stand-in. That it is young (1.0 in September 2026) is accepted.
  - **Rejected:** versitygw, which the cluster spike ran. Its versioning is marked experimental, and its documentation shows no object lock. MinIO's images can no longer be pulled.
  - **Cost, accepted then:** nothing of RustFS had been tried here. The build tried it first, and every point held (findings.md, "RustFS as the S3 service, tried").
- **Proposed (the lead), for Ahmed's review:**
  - **One per namespace, on demand:** the kind `s3`, started by `service start s3 --namespace <ns>`, on port 9000 of the namespace's first gateway, in RustFS's mode of one node and one disk. `service rm s3` removes it with its buckets.
  - **Names:** `s3.<suffix>` and `*.s3.<suffix>`, as records the engine adds (changed 2026-12-16: they were in the namespace's first zone). Loki, Mimir and Tempo address a bucket as `<bucket>.<endpoint>`, so an address alone is not enough.
  - **Its certificate** is for those two names and no address, from the namespace's ACME service. It is the first service to take one.
  - **`service start s3` starts the ACME service,** and makes one when the namespace has none, saying so.
    - **Rejected:** refusing, with the command to run first. It costs a step every time.
    - **Cost:** the first start of `acme` starts the namespace's DNS service again.
  - **Buckets:** `bucket add|rm|ls --namespace <ns>`.
  - **One access key pair per namespace,** made by the engine and shown by `service show s3`, with the endpoint `https://s3.<suffix>:9000`.
  - **RustFS's console stays closed:** its port is not published.
- **Decided (Ahmed):** a bucket's versioning and object lock are set through the CLI too: `bucket add --object-lock`, which turns versioning on, and `bucket set <bucket> --versioning on|suspended`, refused for a bucket with object lock when it suspends. A client may still set them through S3. (2026-12-15)
- **The build's calls (#535, 2026-12-15), for Ahmed's review:**
  - **The engine makes and sets buckets through plain S3,** with about 200 lines of its own, the request signature included. No dependency is added, and nothing of RustFS's own API is used.
    - **Rejected:** an AWS or MinIO client library, for five requests; RustFS's admin API, which would tie the engine to it.
  - **Buckets are not in the engine's record:** RustFS is the truth, so `bucket ls` shows what a client made too. **Cost:** the bucket commands need the service running.
  - **The key pair:** the ID is `autark8s-dev-<namespace>`, no secret; the secret key is made at the first start and kept in the record, as the TSIG secret is. RustFS reads both from files of mode 0600, since a container's environment and command line are shown by Podman and systemd.
  - **A new certificate restarts RustFS.** One is taken only as the service starts, so nothing is lost by it.
    - **Rejected:** RustFS's reload of the file, which checks it on a timer for a change that only a start makes.
  - **In the namespace's network,** as every service. It listens on port 9000 of the gateway alone, and its console is off.
  - **The engine adds the two records at every start,** by a signed update as any client's, so a record someone removed comes back. `service rm s3` takes them out first, and needs the DNS service running.
  - **`service rm acme` is allowed while an S3 service exists.** It runs on with the certificate it has, and its next `service start s3` makes an ACME service again. `namespace up` makes none: with a certificate near its end, the S3 service is then `failed` and the start says why.
  - **`service ls` says when a service's certificate has ended,** as decided with the ACME service.
  - **`bucket rm` removes only an empty bucket,** so no command but `service rm s3` and `namespace rm` deletes data. Those two remove locked objects too: the lock holds against S3 clients, not against the user whose files they are.
  - **A bucket's name in the CLI has no dot,** since the wildcard certificate covers one label.
  - **`bucket add` gives no object lock to a bucket that exists,** though a client can through S3 when its versioning is on.
- **Not proven (#535):** Ubuntu, a restart of the workstation itself, a certificate that ends by time, and Loki, Mimir and Tempo as clients.
- **Needs from autark8s:** trust for a private root in the clients of object storage (#456).

### A project names its private root once, and an optional component hands it to the pods

- **Decided (Ahmed):** a project names its private roots once, for every cluster and host: a setting in `autark8s.yaml` that lists PEM files in the project. Not once for each cluster, and not once for each caller. (2026-12-17)
  - **Its name (Ahmed, 2026-12-17):** the key `trust.roots`, such as `trust.roots: [trust/company-root.pem]`. The CLI gets no `trust` command; the word is kept for CA roots, and the command that reads a Git host's SSH keys is `autark8s repo host-keys` (#440).
  - **Why once:** about fifteen callers need the root (#456), and an adopter with a company CA has one answer for all of them.
  - **Rejected:** a fixed path with no setting, which `autark8s.yaml` would not show; the PEM text inline in `autark8s.yaml`, which is long and awkward to compare.
- **Decided (Ahmed):** the pods get the root through an optional component that a cluster takes when its project names a root. A project that names none runs as it does today. (2026-12-17)
  - **Its name (Ahmed, 2026-12-17):** `trust-roots`.
  - **What it holds:** trust-manager, with one bundle of its public roots and the project's, written as a ConfigMap into each namespace that has a caller; and for each caller the patch that points its CA setting at that bundle.
  - **Why a bundle with the public roots:** twelve of the callers replace their roots when given a CA (findings.md, "Which callers add a root, and which replace their roots"). Given the private root alone, a caller whose party has a public certificate would refuse it: an internal identity provider beside a provider's object storage.
  - **Rejected, always on:** every cluster running trust-manager and every caller reading its bundle. It is one shape to test, and it changes which public roots every adopter's callers trust, for a setting most never use.
  - **Cost accepted:** each caller has two shapes, and the dev platform always runs the one fewer adopters do.
- **Outside the component:**
  - **The nodes and the API server:** the Talos module renders a trusted roots document from the same setting. It adds to the node's roots, and the API server's pod reads the node's (findings.md, "A node's trusted roots reach the API server on Talos, tried"), so the authenticator needs no `certificateAuthority`.
  - **Hosts:** a role puts the roots in the host's trust store, which Alloy reads.
  - **The workstation's tools** read the workstation's store. That stays the adopter's to set; on the dev platform the root daemon does it.
- **The first version covers every caller a project meets,** not the three that stand before a first cluster: a host's Alloy sends to the cluster's ingest, whose certificate comes from the cluster's issuer, so any project on the dev platform needs it (Ahmed, 2026-12-17).
- **Left for later:** OpenBao's sign-in on a cluster that already runs, whose settings are written only when a cluster is new.
- **A cluster that already runs** takes a root only once its API server pods are replaced: a running one does not read a root added to its node.
- **Why it is built at all:** the dev platform stands in for every outside party behind one private root, so no cluster there has sign-in, certificates or object storage without it. For an adopter it serves a company CA, and a setup with no public names; no adopter has asked.

## The root daemon

### Names

| Name                         | What                            | Decided                                    |
| ---------------------------- | ------------------------------- | ------------------------------------------ |
| `autark8s-dev-netd`          | The root daemon                 | Ahmed, on the lead's recommendation (#208) |
| `/run/autark8s-dev/net.sock` | Its socket                      | Ahmed, on the lead's recommendation (#208) |
| `autark8s-dev`               | The group the socket is open to | Ahmed (2026-12-06)                         |

### Its surface: narrow requests, each checking its own limit

- **Decided (Ahmed, on the lead's proposal):** the root daemon takes a fixed set of narrow requests and no others. Each checks its own limit and touches only what the daemon made for the caller. (2026-12-10, closed Q2; removals 2026-12-11; DNS redirect 2026-12-12)
- **The set, as design.md section 4's table:** (changed 2026-12-16, by "A namespace is a network namespace of its user, and root keeps one link to it")
  - make a namespace's link, which a repeat sets to other ranges, and remove it;
  - make, read and untrust the caller's root CA (see "A private CA: a root the root daemon makes and keeps no key of, and the engine's intermediate").
- **Why a repeat changes the ranges (Ahmed, on the lead's recommendation):** a namespace's vSwitches come and go over its life, and its link has to follow them. (2026-12-11)

### Its rules from the reviews of #211

- **Decided (Ahmed, on the lead's recommendation):** (2026-12-10)
  - Every request checks the caller. A user makes and removes only their own links.
  - The overlap check ignores routes that cover everything, such as a default route or a VPN's two half-default routes.
  - The daemon does not turn forwarding on, and does not need it. It does not turn it off either ("The workstation's firewall").
  - A repeated request finishes a link left half made.

### Whose a link is

- **Decided (the build of #546, for Ahmed's review):** the link's alias holds its owner, its namespace and the network namespace it leads into. A request reaches only a link whose alias names its caller, root's requests included. Where nothing is there to remove, the answer is success. (2026-12-16)
- **Why:** no interface of a user's but the link is on the workstation, so one question is left: whose link it is.

### The group is one trust domain

- **Decided (Ahmed):** the dev platform is a local development tool. The security boundary is between the group `autark8s-dev` and root. (2026-12-11, 2026-12-12)
  - Membership must give less than membership of the `libvirt` group does, which amounts to root.
  - Members are not guarded from each other, as with the `docker` and `libvirt` groups.
- **What ownership by user is for:** it keeps two users, or two engines, from taking or removing each other's link by accident. That a link leads only into a network namespace of the caller's is a security rule.
- **How to apply:**
  - A finding that gives a member root, or the whole workstation's traffic, is fixed (lead).
  - A member changing something the root daemon did not make, or gaining what only root has, is a security finding.
  - One member affecting what another member made is not a security finding. Judge it as a fault only if it can happen by accident.
  - A live proof does not need a second unprivileged user.
- **Decided (Ahmed, on the lead's recommendation):** a gateway's prefix is capped at about /20. A member could otherwise ask for a network as wide as `10.0.0.0/8` and, on a workstation that reaches private addresses through a default route or a full-tunnel VPN, take that traffic from every user. Found by the nightly security audit. (2026-12-11, #247)
- **Still open:** whether a workstation's administrator sets the ranges it allows. See Q25.
- **Accepted, within the group:**
  - The cap on connections is one for all users, so one member can lock out the others. (2026-12-10)
  - A caller who disconnects keeps a connection slot until the request ends, up to a minute. (2026-12-11)

### The workstation's filter for every interface is its owner's

- **Decided (Ahmed):** the network daemon sets each link's own reverse-path filter strict, and leaves the workstation's filter for every interface, `net.ipv4.conf.all.rp_filter`, as its owner set it, on every distribution. A loose one, as Ubuntu ships it, is the owner's choice: the daemon makes the link, and the package ships no sysctl setting. (2026-12-17)
  - **Cost:** where that filter is loose, the kernel applies it to the link too, and a member of the group can send the workstation packets from a namespace with a source address that is not the namespace's, as long as it is routed somewhere.
  - **Rejected:** refusing a link while that filter is loose, and shipping a sysctl file that turns it off: either overrides a setting that is the owner's.
  - **Lead's objection, recorded:** this drops the source check on such workstations; a root-side packet filter on the link would keep it without touching the setting, not built.

### Security findings known and left

From the nightly security audit of 2026-12-11. Each was recorded as known and left; where no reason was recorded, none is given.

- **The root daemon runs unconfined under SELinux.** Concerns: the workstation as a whole. No reason recorded.
- **A key registered with a namespace's Git service, a read key too, can make a repository there and push to the one it made** (findings.md, "Soft Serve as the Git service"). It owns that repository, which every registered key of the namespace reads; removing the key ends its access, and the repository stays. It cannot make a user or change a setting; what else a key can do until the engine's next sync is in dev-platform/README.md, "The Git service". Concerns: a namespace's own clusters, which hold read keys. Accepted (Ahmed, 2026-12-13): a namespace's clusters are its user's own.
- **A write key registered with a namespace's Git service can raise a read key to write, or lower another key, on a repository the engine made,** with Soft Serve's `repo collab` commands, until the engine's next sync sets every key's level back to the record's. Concerns: the keys a namespace's user registered. Accepted (Ahmed, 2026-12-13): see the rule below.
- **A member of the group can have every user of the workstation trust a root,** whose one intermediate signs for the member's own names, `u<uid>.autark8s.internal`, and no address. Client: every one that reads the system store. Systems: Fedora, Debian and Ubuntu. What a member could sign: a server certificate for a name of their own namespaces, accepted by the other users. Who it could hurt: no one at a name that is not the member's. Left: it is what the CA is for. Until 2026-12-16 the limit was every name under `.internal` and the private and documentation addresses; a root from then that its user never replaced keeps it, until `ca rm` or the daemon's `--remove-roots`.
- **The intermediate's key sits in the user's record unencrypted,** as the TSIG secret and the Git admin key do: any process of the user can read it, and sign what the entry above allows. Who it could hurt: the user's own namespaces, and through the trust store the workstation's users, within that limit. Left (#450), by the proportion below: a local test platform.
- **NSS's own TLS name check takes the common name when the alternative names hold no DNS name, and does not hold it to the limit.** Client: a program that leaves the server check to NSS's libssl, as NSS's `tstclnt` does (NSS 3.135), on Fedora, where NSS reads the system store. What a member could sign before 2026-12-16: a server certificate with `CN=example.com` and an allowed address as its only alternative name, accepted for that name. Closed by the limit that allows no address: the live proof shows NSS refusing a certificate with any address, and a common name with no alternative name, or with a DNS, email, URI or other name beside it, was refused before (review of #455). `tstclnt` was not run again.
- **Java does not check a CA's purpose,** and holds a subject to the DNS limit only when it reads as a DNS name. Client: Java's PKIX validation (Fedora's OpenJDK 27, Debian's 21, Ubuntu's 25, Temurin 27). Systems: all three. What a member could sign: a code-signing certificate for any publisher, and a client certificate for a name of their own or a subject such as `CN=Example Admin`. Java holds server certificates to the name limit. Who it could hurt: a Java service that takes client CAs from the system store and trusts a subject, and `jarsigner -verify` against Java's store where it holds the root. Left (review of #455's rework): nothing in a CA closes it.
- **OpenSSL does not check a CA's purpose for code signing.** Client: OpenSSL's verification for code signing (4.0.3 and 4.0.4 on Fedora, 3.5.10 on Debian, 3.5.5 on Ubuntu). Systems: all three: Debian's and Ubuntu's single bundle holds the root for every purpose, and on Fedora OpenSSL's default paths are the TLS certificates; only a check given Fedora's code-signing bundle refuses it. What a member could sign: a code-signing certificate for any publisher. Who it could hurt: a user or tool that checks a signature with OpenSSL against the system's default roots. Left (review of #455): nothing in a CA closes it.
- **Debian's and Ubuntu's GnuTLS ignores the URI limit.** Client: GnuTLS 3.8.9 (Debian) and 3.8.12 (Ubuntu); Fedora's 3.8.14 enforces it. What a member could sign: a server certificate whose only name is a URI at a public host. Who it could hurt: a GnuTLS client that takes a server's identity from a URI, which no TLS client tried does. Left (review of #455's rework).
- **On Debian and Ubuntu with `ca-certificates-java`, Java's store lags the system store:** the daemon's sandbox stops Java's hook and the update goes on without it, so Java's store takes the root at the next update outside the daemon (apt, or by hand). On Debian that update also keeps a root that was removed. What a member could sign: nothing more: a removed root has no key, and `ca rm` deleted the intermediate's. Who it could hurt: Java users, by a root that comes late or stays. Left (#455).
- **Each trust request runs the store's tool,** about 2 seconds, one request at a time, so a member can slow other members' requests. Concerns: members of the group, as with the shared cap on connections. Left (#450).
- **The user's own processes can answer an ACME service's lookups,** and no other user's can: they go to port 53 of the loopback of the namespace's network, which only the user can enter. Concerns: the user alone, whose processes can read the key of the engine's CA anyway. Closed for every other user (review of #519), and tried by the live proof with another user ID. Were a lookup ever answered wrongly, step-ca would still sign only for names under the namespace's suffix.
- **Anyone who reaches an ACME service's port can make accounts and orders there,** which fill its database. Concerns: the workstation's users and the namespace's servers. They get no certificate without the namespace's TSIG key. Left (#516): `service rm acme` starts it afresh.
- **A member of the group can take a private or documentation range,** of /20 at most each, for every user of the workstation, while no route but a default one covers it. Left (Ahmed, 2026-12-16; review of #561, F2).
  - **The resolver:** where the workstation's DNS server is at such an address behind the default route, the member's namespace gets every user's lookups and can answer them. So with any service at such an address, as on a company's network. A server on a network the workstation is itself on has a route, and is refused.
  - **The cap does not bound the total:** it holds for each range, and one member may have 256 ranges on a link and all 100 links, which is enough for every private range without a route.
  - Concerns: the workstation's users.
- **A member of the group can take another member's range while that one's network is down,** as after a logout, a restart of the workstation or the end of what holds it: the route is what holds a range, and it goes with the network. Concerns: the first member, whose `namespace up` is then refused as a conflict, and whose programs that use a raw address reach the other member's namespace. Names do not follow: a suffix is routed with its owner's link alone. Left (review of #561): the daemon keeps no state to hold a range with.
- **A member of the group can appear to the daemon as any of their subordinate user IDs,** from Podman's user namespace. Concerns: the workstation's users. They get links and trusted roots under the suffixes of those IDs, and more of each than one user may have; no other user's, unless `/etc/subuid` gives them an ID of a real account. Left (review of #561): it is clutter and denial of service.
- **Where the workstation forwards, as with Docker or libvirt, its links do too,** in both directions. Concerns: the namespaces' services and servers, which containers and guests behind NAT reach, and to which the local network can send packets that get no answer. Not a fault (Ahmed, 2026-12-16; review of #561, F1): a container or guest that uses a namespace's services is a use of the dev platform.
- **A link's reverse-path filter can turn loose until the link's next request,** when the workstation's sysctl files are applied again: Fedora's set the loose filter for every interface, and its packages apply them when one brings a sysctl file. A member of the group can then send the workstation packets with a forged source from their own namespace. Concerns: the workstation's users. Left (2026-12-16; review of #561): the daemon sets the strict filter at each request, and a sysctl file for it is one more thing installed as root.
- **A route for a range a link has already, with a higher metric, is not seen by the kernel as the same route,** so one that appears between the daemon's check and its own route stays beside it and loses to it. Concerns: the workstation's users, for that range. Left (review of #561): it is the same as a route that appears after the link, and the moment is short. The same route is refused as a conflict.
- **A namespace's servers reach what its user reaches from the workstation,** but the workstation's own addresses: the local network, another user's namespace, and a container of the workstation's at its own address. Concerns: those. Left (2026-12-16): pasta opens each connection as the user, who can open it anyway.
- **A namespace's services are not held to the rules its servers are:** a container in the namespace's network reaches the workstation's link address. Concerns: the user alone, whose containers they are. Left (2026-12-16).
- **A holder of a namespace's TSIG key can delete or change the record `acme.<suffix>`,** and clients then do not find the ACME service by name until it is put back with an update. Concerns: the namespace's own clusters and projects, which its user gave the key. The engine is not affected: it dials the gateway. Left (2026-12-16): it protects a user from themselves alone.
- **A bucket command holds the engine's lock while RustFS answers,** up to 20 seconds a request, so a RustFS that hangs has the user's other commands that change something wait. Concerns: the user alone. Left (review of #536).
- **Anyone who reaches an S3 service's port can ask, without a key, whether it is healthy and for its sign-in providers,** an empty list. Concerns: the workstation's users and the namespace's servers. They see no bucket and no key. Left (#535): they tell nothing, and a script can wait on `/health/ready`, as any S3 stand-in offers. `RUSTFS_HEALTH_ENDPOINT_ENABLE=false` closes the health paths, read in its source and not tried.
- **A holder of the key pair has all of the S3 service,** its admin API and what it can send over the network included. Concerns: the namespace's own clusters and projects, which its user gave the pair. Left (#535): one key pair per namespace is the decision above.
- **Anyone who reaches a registry's port pulls what it holds,** and lists its repositories and tags. Concerns: the workstation's users and the servers of every namespace, of any user. They push and delete nothing. Left (Ahmed, 2026-12-16): the platform's artifacts are public, and what is private does not belong there.
- **Anyone who reaches a registry's port can fill the user's disk** by pulling large images through its mirrors, and use up the workstation's allowance of anonymous pulls at Docker Hub. Concerns: the workstation's users and the servers of every namespace, of any user. They get a denial of service only. Left (#557): `service rm registry` empties it.
- **A registry's container reaches what its user reaches from the workstation,** but the workstation's loopback, though zot calls only the four public registries. It shares the namespace's network, and its loopback, with the other services. Concerns: the user alone, were zot itself taken over. Left (#557).
- **Anyone who reaches an OIDC service's port can sign in as any of its users,** with no password. Concerns: the workstation's users, and the servers of every namespace, of any user. Left (#556): it is what a stand-in without passwords is, and dev-platform/README.md says so first.
- **They can also get a token for a name its owner never added, with any role.** A request that spells the issuer's path another way, as `/default%2F/token` does, is another issuer to the mock server: the rules that refuse an unknown name do not apply to it, its token is signed with the engine's key, and it can name the real issuer (findings.md, "mock-oauth2-server as the OIDC service, tried"). The sign-in page's field for claims gives a listed user's token any role too, and any end, client and issuer (`exp`, `aud`, `iss`). Concerns: what signs in against the issuer, as the entry above. Left (Ahmed, 2026-12-16): the mock server is taken as it is, and no filter is put before it.
- **Anyone who reaches an OIDC service's port can make its start fail,** by asking the server for another issuer before the engine asks for its own, which takes the engine's key. Denial of service only, and the next start has the same chance. Left (#556).
- **After a crash, an OIDC service can sign with another key than the engine's.** systemd restarts the server without the engine, so nothing checks the key. Whoever then asks for another issuer's path first has that issuer take the engine's key, and `/default` signs with a new key the server makes, never one that comes with it. Tokens from before stop verifying, and a client that reads the key set again accepts the new key. The service still shows as running, until `service stop oidc` and `service start oidc`. Concerns: whoever reaches the port, as above. Nobody can read either key, and it gives no token the entries above do not. Left (review of #559).
- **A token outlives `user rm`,** by an hour or, when the sign-in page was given another `exp`, by years. It outlives a restart too, since the key stays; `service rm oidc` ends it, as the next start makes another key. Concerns: what signs in against the issuer. Left (review of #559): the server takes the claims, and has no list of the tokens it made.
- **The rule for the Git service's hardening (Ahmed, 2026-12-13):** the Git service is a private stand-in for someone testing their own autark8s project, on their own workstation or at most on a server a platform team shares for testing. It is not deployed on the Internet or offered to teams at large, and its hardening goes as far as that use needs and no further: `git-key rm` ends a key's access, and what a registered key can do beyond its access is recorded rather than defended against in code.

### The workstation's firewall

- **Decided (Ahmed):** the root daemon touches no firewall, and the install binds no firewalld zone. (2026-12-16)
  - **Why:** the workstation opens the connections to a namespace, and servers go out through pasta, so no zone, no masquerade and no exception in Docker's chain is needed.
- **Decided (Ahmed):** the daemon turns forwarding neither on nor off, for the workstation or for a link. (2026-12-16)
  - **Why:** where the workstation forwards, for Docker or libvirt, a container or a guest can use a namespace's services. Limiting that costs real uses and protects nothing that matters here.
  - **Tried:** a container on Docker's bridge reaches a namespace's DNS service with the strict filter on the link (`engine-live`). On a real kernel, a guest behind NAT is answered, and one without is not: the namespace's answer leaves through pasta.
  - **Rejected:** forwarding off on each link, and an nftables table of the daemon's that drops what is forwarded to or from one.
- **Not proven:** a workstation with `ufw`, or with no firewall. Everything proven is on Fedora with firewalld, whose default zone is `FedoraServer`.

## The network

### A namespace is a network namespace of its user, and root keeps one link to it

- **Decided (Ahmed):** a namespace's whole network is in a network namespace its user owns. The engine makes the bridges, the servers' taps, the vSwitches and the services there, with no root. (2026-12-16)
  - **Why:** only root can make an interface on the workstation or attach one to a bridge there. So the services, which are rootless containers, sat beside the bridge and not on it, on ports of the workstation: another user can share such a port (#521), and a bridge without a running server loses its carrier, and with it the workstation's names for the namespace (review of #536). Inside a namespace of the user's own, none of that needs root, and no other user can enter it.
  - **Cost:** the network layer that is built and proven moves. Most of it moves as it is: the commands for a bridge, a tap and a VLAN are the same there.
  - **Rejected:**
    - A permanent dummy port on each bridge. It keeps the carrier and leaves the services where they are.
    - A tap for the services with a relay of the engine's: a new part that must always run, in the path of every service.
    - No root at all, with every tool run inside the namespace: a browser on the workstation then reaches nothing without a proxy or a published port.
- **Decided (Ahmed):** root makes one link for a namespace, when the namespace is made, and removes it with the namespace. There is no request for it alone. (2026-12-16)
  - The daemon makes a veth, checks that the network namespace the engine names is its caller's, and moves one end into it.
  - On its own end it sets an address, the route to the namespace's subnets, and the rule that sends the namespace's names to its DNS service.
  - The gateway's address is inside the namespace, on the engine's bridge.
- **Decided (Ahmed, on the lead's proposal):** servers reach the internet through pasta, as a rootless container does. The daemon adds no NAT and no rule, and turns no forwarding on; the link has strict reverse-path filtering, which a loose filter for every interface overrides ("The workstation's filter for every interface is its owner's"). (2026-12-16)
- **Decided (Ahmed):** each service has its own address in the namespace and its natural port. (2026-12-16) Not built: every service is on the namespace's first gateway, on the ports in "Services and DNS".
- **What goes from the daemon:** a tap for each server, the vSwitch's interfaces and attachments, the DNS redirect, the rules for Docker's forward chain, and the checks of whose an interface is. The trusted root, the socket and the group stay.
- **Tried (lead, from a spike):** the namespace held by a unit of the user's, root's link and the route over it, the rule for names on the link, a server with KVM inside, pasta as the way out, and two services on their own addresses (findings.md, "A namespace's network in a network namespace of its user, tried"). Podman joins only a network namespace made through its own user namespace.
- **From the spike, for the build:**
  - **The link needs no firewalld zone of its own,** so the install's binding of `a8s+` to the trusted zone goes.
  - **pasta is given the namespace's own addresses,** not the workstation's, which it copies by default.
  - **Another user of the workstation reaches a service over the route,** as they reach a gateway's port today, and cannot enter the namespace or bind an address of it.
- **The build's calls (2026-12-16, #546), for Ahmed's review:**
  - **The holder is the engine's own program,** `autark8s-dev-engined hold`, started through `podman unshare` in the unit `autark8s-dev-net-<namespace>`. It tells systemd its process ID, and the engine finds it by the unit. It also keeps the namespace's rules in line with the workstation's addresses.
    - **Rejected:** a container that holds the namespace, which needs an image before any service does; a namespace bound to a file, which outlives the user's session and has no unit to ask.
  - **Everything in the namespace is bound to the holder's unit,** and stops with it. `namespace up`, or a server's start, makes all of it again.
    - **Why:** what is left running in the old namespace keeps it and its link alive, where no one reaches it, beside a new one.
  - **The link's request carries the network namespace as an open descriptor,** not a process ID, so no reused ID can name another. The daemon makes the other end directly in it.
  - **The link is routed, not a port of the bridge.** Its name is `a8s<n>` on the workstation and `workstation` inside; its addresses are the lowest free /30 of `198.18.0.0/15`, which no namespace may use.
  - **Networks by number are gone,** from the daemon, the record and `namespace ls`. The allowed ranges and the overlap check stay in both: the engine's names the namespace or vSwitch that holds a range, and the daemon's refuses any route of the workstation's, another user's link included.
  - **A vSwitch's subnets are routed over the link too,** by the same request repeated with every gateway.
  - **pasta gets link-local addresses of its own** and forwards no port and no loopback. Public names resolve through it, at the workstation's resolver.
  - **A server is refused every address the workstation holds,** by a rule in the namespace. Without it pasta carries a server's connection to any service that listens on the workstation's own addresses, as the user's own connection.
  - **The namespace's rules pass only what comes by the link or from the internet;** any other interface, such as a tap that did not join the bridge, is held to what a server is (review of #561).
  - **Two namespaces reach each other,** of one user or of two, as before and as design.md section 4 says: through pasta and the other's link, with the link's address as the source. So another namespace's server that asks a DNS service is answered, as any user of the workstation is.
  - **The DNS and ACME services' own network is gone:** they and every other service join the namespace's.
  - **An earlier build's record is refused,** with what to remove. Only one workstation ever ran one (Ahmed): nothing cleans up an earlier build's networks, and it is uninstalled first.
- **Another user, tried (2026-12-16):** listening on the DNS and S3 services' addresses with `IP_FREEBIND`, and on every address of the workstation, beside a healthy service and while it was down, they received nothing sent to it. The live proofs `acme-live` and `s3-live` count it, and `registry-live` does for the registry. Closes #521.
- **Not proven (2026-12-16):** `br_netfilter` loaded, whose rule is written and not run; `podman system migrate` while a namespace is held, after which Podman may make another user namespace and join no network made before it: stopping the holder's unit and `namespace up` would make the network again; Ubuntu.

### Names are under the user and the namespace

- **Decided (Ahmed):** every name of a namespace is under its suffix, `<namespace>.u<uid>.autark8s.internal`. The daemon derives the suffix and routes only it: it takes no domain from its caller. (2026-12-16)
  - **Why:** a member could route any domain under `.internal`, also one inside another user's zone (review of #536). A suffix the daemon derives cannot overlap another's.
  - **Cost:** long names, and a project cannot fix its zone's name: it takes it from the namespace.
- **Decided (Ahmed, on the lead's proposal):** the user's root and CA are limited to `u<uid>.autark8s.internal`, so a member cannot sign for another member's names. (2026-12-16)
  - **The root stays without a key, with the limit on it and on the CA below:** Java ignores a limit on a root it trusts, and keeps one a level down ("A private CA").
- **Decided (Ahmed, on the lead's proposal):** the limit allows no address. The ranges it allowed were shared by every user, and a certificate carries names only. (2026-12-16)
- **Decided (Ahmed, on the lead's proposal):** the ACME service is reached by the name `acme.<suffix>`, since its own certificate can no longer carry the gateway's address. The engine dials the gateway and checks the certificate for the name. (2026-12-16)
  - **Rejected:** keeping the address in the service's certificate, and the address ranges in the limit. A member could still sign for an address another member uses. Allowing addresses in the ACME service's CA alone does not work: the CAs above it must allow them too.
- **Proposed (the lead), for Ahmed's review:**
  - **A namespace's ACME CA is limited to its own suffix.** Built, and it does not replace the template of its certificates, as was proposed: see the next list.
  - **A zone is the suffix or a name under it,** so adding or removing one needs nothing from the daemon. One rule for the suffix is made with the namespace's DNS and removed with it.
- **The build's calls (2026-12-16), for Ahmed's review:**
  - **step-ca's template stays, and refuses every name outside the suffix.** It names the suffix in place of the zones, so it never changes and a zone starts no service again.
    - **Why:** step-ca holds a certificate to the limits of its whole chain added together, not to the narrowest (`authority/internal/constraints`, v0.30.2). With the limit alone it signed `web.<other namespace>.u<uid>…` and `web.u<uid>…` after a valid challenge, as the live proof showed. Every client tried refuses such a certificate, by the limit on the namespace's CA; the template has step-ca refuse to sign it.
    - The template also keeps a certificate to server authentication.
  - **The daemon derives the suffix** from the namespace's name, checked as one label, and the UID of the caller, from the kernel.
  - **The suffix is a zone from the start,** and cannot be removed. It holds one record of the engine's, `acme`, whether or not the service exists: simpler than a record that comes and goes with it. A holder of the namespace's key can delete it, and the next start of the DNS service does not bring it back.
  - **What a user types for a zone:** a name relative to the suffix, such as `lab`, or the full name. A name that ends in `.internal` is a full one, and refused outside the suffix.
    - **Rejected:** full names alone, which are long to type; relative names alone, which refuse what `zone ls` prints.
  - **`acme` and `s3` right under the suffix are the services',** and no zone takes them or a name below them. So a zone can no longer take over the S3 service's names.
  - **S3 is always at `s3.<suffix>`.** It needs no zone, and the pinning to its first zone is gone.
  - **A namespace's name keeps its limits:** up to 32 characters, one label that starts with a letter.
  - **BIND answers every other name under `.internal` as not existing,** as before, those of other users and namespaces under `autark8s.internal` included.
  - **`namespace ls` shows the suffix,** since a project takes its domain from it.
- **Two users at once** are proven with a second user ID that has no account: its own network namespace, link and suffix beside the first's (`net-live`).

### The engine plays the provider on one bridge

- **Decided (Ahmed):** the engine plays the provider on one bridge, as in design.md section 4. (2026-12-06)
- **Proven (lead and Ahmed, from a spike):** the model works, with a VLAN-aware bridge, so attaching a host to a vSwitch is one request (findings.md, "The network model, tried"). (2026-12-10)
- **Changed (Ahmed, 2026-12-16):** the bridge is in a network namespace of the user's, above. An isolated one was first rejected for the forwarding it would need to reach an ingress from the workstation; a route over the link needs none.

### A vSwitch's subnets are public, and the namespace's network routes them

- **Decided (Ahmed):** the namespace's network routes a vSwitch's subnets as a provider routes a public subnet: to and from a host's public address, another vSwitch, another namespace and the internet. No rule makes a vSwitch private. What is private on a vSwitch has no gateway. See design.md section 4. (2026-12-12)
- **Why:** in a project a vSwitch's subnets are the public subnets the provider routes to it, each with the provider's gateway, and a cluster's public addresses are blocks inside them (`docs/project/topology.md`, `vswitches/<name>.yaml`; `design/research/hetzner.md`). With a rule against it, a host or a cluster off a vSwitch could not reach a public ingress on it, such as a remote writer reaching the central observability cluster. That works on real hardware.
- **How to apply:** before a rule that makes the dev platform's network stricter "as a provider is", read what a project declares for that part (`docs/project/`) and the provider research (`design/research/`), and name the page in the decision.
- **Not observed:** no cluster's ingress has run on the dev platform yet.
- **Not a fault:** a vSwitch's subnet reaching the internet, or another namespace reaching a vSwitch (#287). No issue is filed for either.
- **Rejected:** not routing between a namespace's bridge and its vSwitches, or between two vSwitches (#289, 2026-12-12). It took a vSwitch's subnets for private ones; the topology page was not read before it was recommended.

### The engine does not configure a guest for a vSwitch

- **Decided (the lead, in the brief for #281; from design.md section 4):** a server tags the VLAN itself, as on real hardware. (2026-12-11)

### Only traffic that leaves a network is checked

- **Decided (Ahmed, on the lead's recommendation):** a packet that would leave a network, with a source outside that network's ranges, goes no further. (2026-12-11; from #211, 2026-12-10)
- **Decided (Ahmed, confirming the worker's choice on #218):** between the VMs of one network, every source address and both IP families pass, whether or not `br_netfilter` is loaded. (2026-12-11)
- **Decided (Ahmed, on the lead's recommendation, after a review of #234):** what is routed from a network back into the same network, between two of its subnets or between a vSwitch and its bridge, is not checked either. (2026-12-11)
- **Why:** a provider's switch does not filter between two servers on it. A cluster's nodes talk from pod addresses, and DHCP starts from `0.0.0.0`. A packet routed back into its network never leaves it, and a network belongs to one user; a stricter rule would protect an environment from itself.
- **Cost:** one VM can use another's address inside its own network, as on a real switch.
- **Rejected:** checking everything that passes through the workstation (2026-12-10), which with `br_netfilter` loaded also caught traffic between the VMs of one network: for the reasons above.

### A namespace that holds a cluster takes a documentation range

- **Decided (Ahmed):** the network daemon keeps accepting private ranges, and dev-platform/README.md says that a namespace that will hold a cluster takes a documentation range. Nothing refuses or warns. (2026-12-13, #413)
- **Why:** a host's firewall keeps a cluster's nodes off private addresses, and that rule stays (findings.md, "A cluster on two dev platform hosts"). The three documentation ranges are enough: most workstations cannot hold several namespaces at once, and one namespace holds several clusters and their VMs.
- **Comes back when:** someone needs more namespaces with clusters at once than the documentation ranges hold.
- **Rejected for now:** adding the benchmarking range `198.18.0.0/15` to the allowed ranges (the lead's proposal), and refusing private ranges.

### IPv4 only

- **Decided (Ahmed):** the dev platform stays IPv4 only. No IPv6 leaves a namespace's network. (2026-12-11; the drop confirmed from the lead's brief on #211, 2026-12-10; IPv4 only on the lead's recommendation, 2026-12-13)
- **Why:** autark8s configures no IPv6 on hosts or clusters, so nothing would use it.
- **Decided (Ahmed):** no IPv6 is a limit of scope, not a security rule. (2026-12-12)
  - **How to apply (the lead's reading):** a gap or an asymmetry in what the workstation does with a network's IPv6 is not a security finding. It is judged by whether it confuses someone or breaks IPv4. Forged IPv4 sources stay a security rule.
- **Revisit when:** autark8s gains IPv6 for hosts or clusters.

## The engine

### Names

| Name                                                                                       | What                                       | Decided                                                                           |
| ------------------------------------------------------------------------------------------ | ------------------------------------------ | --------------------------------------------------------------------------------- |
| `autark8s-dev`, with the nouns `namespace`, `server`, `vswitch`, `service`, `zone`         | The CLI                                    | Ahmed, from the lead's sketch (Q22); `zone`: Ahmed, on the lead's proposal (#377) |
| `autark8s-dev-engined`                                                                     | The engine daemon                          | The lead, in the brief for #254; Ahmed merged it                                  |
| A kind and a short random part: `srv-7f3a`, `vsw-91c2`                                     | Provider IDs of servers and vSwitches      | Ahmed, from the lead's sketch                                                     |
| `--gateway 198.51.100.1/24`                                                                | A namespace's addresses, given as gateways | The lead, in the brief for #254; Ahmed merged it                                  |
| `server create\|ls\|show\|stop\|start\|rm`                                                 | Server commands                            | Ahmed (#263)                                                                      |
| `--namespace`, `--name`, `--image`, `--address`, `--ssh-key`, `--resolver`                 | `server create`'s flags                    | Ahmed (#263)                                                                      |
| `--description <file>`, in place of `--memory-mib`, `--cpus`, `--mac` and `--drive` (#263) | The server's hardware                      | Ahmed, on the worker's proposal (#632)                                            |
| `cpu`, `memory_gib`, `drives`; `type` and `capacity_gib` of a drive                        | A description's fields                     | Ahmed, on the worker's proposal (#632)                                            |
| `server.schema.json`, installed as `/usr/share/autark8s-dev/server.schema.json`            | The description's JSON Schema              | Ahmed, on the worker's proposal (#632)                                            |
| `~/.local/state/autark8s-dev/servers/<id>/`                                                | A server's files                           | Ahmed (#263)                                                                      |
| `server reset <id>`, `POST /v1/servers/{id}/reset`                                         | Force reboot                               | Ahmed, on the worker's proposal (#269)                                            |
| `vswitch create\|ls\|show\|attach\|detach\|rm`                                             | vSwitch commands                           | Ahmed (#281)                                                                      |
| `--namespace`, `--name`, `--vlan`, `--gateway`                                             | `vswitch create`'s flags                   | Ahmed (#281)                                                                      |
| `vswitch attach\|detach <vSwitch ID> <server ID>`                                          | Attach and detach                          | Ahmed (#281)                                                                      |

- **Why `reset`:** it is a provider's word for a hardware reset and QEMU's own. `restart` would suggest a clean reboot.

**Decided (Ahmed):** every `autark8s-dev` command is a noun, then a verb, as in the `autark8s` CLI: `ca show`, `ca rm`. (2026-12-14)

### The engine's shape

- **Decided (Ahmed):** the engine's record is durable and lightweight, such as SQLite, not a folder of files per namespace. (2026-12-11)
- **Decided (Ahmed):** the SQLite driver is whichever is more convenient. The lead picks one in pure Go, so the engine builds without a C compiler. (2026-12-11; Q24)
- **Decided (the lead, in briefs for #254; Ahmed merged it):** (2026-12-11)
  - A repeated `namespace create` succeeds when the namespace already holds every gateway asked for.
  - Servers and vSwitches live at flat paths by provider ID, with the namespace as a field and a filter.
  - An error says whether the engine or the root daemon raised it.
  - The engine answers its version.

### systemd keeps the engine's VMs and services running

- **Decided (Ahmed, on the lead's recommendation):** the engine keeps its record and starts each server's VM and each service as a unit of the user's systemd session. systemd owns the processes. (2026-12-11)
- **Why:** a server must exist apart from the daemon that lists it, so an engine restart or upgrade stops nothing. Logs, stopping and killing are systemd's.
- **Rejected:** the engine supervising child processes itself, which means writing a supervisor; libvirt, which brings a network model beside ours, resists the raw QEMU arguments the drive identities need, and does nothing for the services.
- **Changes when (lead):** the engine has to run on a workstation without systemd.

### Servers

- **Decided (Ahmed):** a user's last logout stops their servers unless lingering is on, and the dev platform does not turn it on. The README says so at the install, and the CLI says so when it starts a server, as information and not a warning. (2026-12-17)
  - **When the CLI says it (the coordinator's reading):** only in a remote session, where a person disconnects and expects the servers to go on. It says nothing when lingering is on, or when systemd-logind does not tell.
  - **The order matters:** the group first, then a new login, then lingering. With lingering on, a logout does not restart the user's systemd manager, so a later group does not reach the engine until `user@<uid>.service` is restarted (#386).
- **Decided (Ahmed, on the lead's recommendation):** `server create` takes the base OS image as a path. The engine fetches and keeps no images in the first iteration. (2026-12-11; closed Q23)
  - **Cost (lead):** whoever calls the engine has an image on disk first. The repository's host tests already build one.
  - **Left open (lead):** an image store can be added later beside the path form.
- **Decided (the lead, in the brief for #263):** an image is a cloud disk image that carries cloud-init, as design.md section 7's "ordinary Linux image with the admins' SSH keys" needs. (2026-12-11)
- **Decided (the lead, in the brief and after review of #269):** a reset is QEMU's reset in place, and a power cut and a start when QEMU's control socket does not answer within 5 seconds. A stop asks the guest to shut down and cuts the power after 30 seconds, or at once when the socket does not answer within 5 seconds (dev-platform/README.md, "Servers"). (2026-12-11)
- **Decided (Ahmed):** the cloud-init seed a server keeps attached is a minor difference from a provider's server. Nothing detaches it for now. (2026-12-12)
  - **Revisit when:** a system installed on a server runs cloud-init and is changed by the seed.

- **Decided (Ahmed):** a server's drives are of the types the workstation's QEMU can make. The engine asks QEMU which it makes; `server create` refuses a description with another type before it records anything, and `server start` refuses a server with one, saying why and what QEMU makes. Nothing names a distribution: AlmaLinux's QEMU is one that makes no NVMe drive. The engine runs `qemu-system-x86_64` from the `PATH`, and otherwise `/usr/libexec/qemu-kvm`. The live proofs order an SSD where QEMU has no NVMe drive, and say so. (2026-12-17)
  - **Rejected:** requiring the CentOS Hyperscale SIG's QEMU on AlmaLinux, a repository outside the distribution and EPEL; making an `nvme` drive a SATA one there, which gives a server other than the one ordered.

### A server is ordered from a buyer's description, and autark8s probes it

- **Decided (Ahmed):** `server create` takes the server's hardware from a description file, written as a buyer would order it: a CPU by its model, memory in GiB, and each drive by kind (`nvme`, `ssd`, `hdd`) and capacity. No drive model, no serial and no MAC address: the engine makes them, as a provider's hardware comes with its own. (2026-12-17)
  - **The file replaces the `--drive`, `--memory-mib`, `--cpus` and `--mac` flags:** one way to describe a server.
  - **A JSON Schema is published for the file,** and the engine refuses a file that does not follow it.
  - **What an order still chooses stays a flag:** the namespace, the name, the image, the SSH keys, the address and the resolver.
  - **The names (Ahmed, on the worker's proposal):** the flag `--description <file>`; the fields `cpu`, `memory_gib` and `drives`, with `type` and `capacity_gib` for each drive, all required and no others; the schema `server.schema.json`. (2026-12-17)
  - **The engine enforces the rules itself** (the worker): the schema is for editors and scripts. The engine would need a JSON Schema library to run it, for five fields. A test runs the same files through both.
- **Decided (Ahmed):** the hardware in a host file comes from autark8s's probe of the server, as in a real project: `autark8s host add --read-hardware` and `autark8s host pull`. Nothing writes it by hand to match the engine. (2026-12-17)
  - **Why:** every adopter buys a server and probes it; a test that sets each drive's model and serial and writes the host file to match skips that step, and the two can drift, the cost accepted under "The engine is a local provider". This removes that cost.
  - **The probe needs no provider:** SSH as root to any Linux (findings.md, "What the probe reads, and what uses it").
  - **What it means for the end-to-end script:** a host's file is made by the probe, and its `storage` names the drives the probe found.
  - **Also gone with it:** trixie's QEMU cannot set an NVMe drive's model; with no model to set, that limit does not matter.
- **Kept:** a server's drives and uplink keep the serials and the MAC address the engine made for as long as the server exists, so a host's probed names hold across stops, starts and resets.
- **Decided (Ahmed):** memory is 4, 8, 16 or 32, a number of GiB. (2026-12-17)
  - **Why 4 at the least:** a smaller server does not work as an autark8s host, whose nodes are VMs; a control plane alone needs 6 GiB or more, beyond what the host itself takes.
- **Decided (Ahmed):** a CPU is named by its model, such as an i7-6700 or a Ryzen, from a table the engine holds: the model's name, its cores and its threads for each core. The server shows that name and that layout, and its features stay the workstation's. A model the table lacks is refused. (2026-12-17)
  - **Why the layout:** it is what autark8s reads. A host file's CPU lists come from the server's CPU numbers, and the nodes' pinning from those lists, so a fixture can test pinning on cores with two threads.
  - **Rejected, the model's own features:** QEMU can hide what an older model lacks, and refuses a model the workstation cannot give. Nothing in autark8s reads a CPU's features or its vendor (searched 2026-12-17), so it would test the guest's system and not autark8s. A model of the other vendor has none of the workstation's virtualisation, so such a server could not run its nodes.
  - **The models (Ahmed, on the worker's proposal):** Intel Core i5-9600K, i7-6700 and i7-8700; AMD Ryzen 5 3600, Ryzen 7 7700 and Ryzen 9 7950X3D. Providers rent or rented each. The i5 has one thread a core, so pinning is tested on that layout too. (2026-12-17)
  - **Left out:** a CPU with two kinds of core, such as the i5-13500, which a count of cores and threads cannot describe.
  - **More threads than the workstation has are allowed** (the worker): the workstation is overcommitted already, and QEMU only warns.
  - **Not tried on an AMD workstation** (findings.md, "A CPU sold under another name, tried").
- **Decided (the worker):** a server made by version 0.1.0 is brought to the new record once, with the hardware it was made with: its drives' models and serials, its MAC address, and its CPUs as cores of one thread. It has no CPU model, and shows the workstation's. An older engine does not open the record afterwards. (2026-12-17)
- **Later (Ahmed):** a catalogue of ready-made descriptions, as a provider has server types.
- **Rejected:** the engine refusing or dropping a model where QEMU cannot set one, and the package requiring a newer QEMU from backports: both keep an option no adopter has.

### A host install on the dev platform uses the serial console

- **Decided (Ahmed, through the host work's coordinator, and confirmed to the lead):** a host install on a dev platform server passes the serial console to the installer and to the installed system, so the install and every boot, the passphrase prompt included, show in the server's console log. The second argument is given as JSON: (2026-12-12; form corrected 2026-12-13)

  ```sh
  autark8s-ansible install <host> --apply -- \
    -e 'install_installer_args=console=ttyS0,115200n8' \
    -e '{"install_system_args": "console=tty0 console=ttyS0,115200n8"}'
  ```

- **Scope:** the dev platform only. It is not a default of the platform.
- **Rejected:** `-e 'install_system_args=console=tty0 console=ttyS0,115200n8'`: Ansible splits the value at its space, and the installed system gets `console=tty0` only. Found by the rc.4 trial (findings.md, "A fourth release candidate on a server").

## Services and DNS

### Names

| Name                                                                                                                               | What                                                                    | Decided                                          |
| ---------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- | ------------------------------------------------ |
| `autark8s-dev service start\|stop\|ls\|rm\|show <service> --namespace <ns>`                                                        | Services: one set of verbs for every service, not a command per service | Ahmed, on the lead's proposal (#377)             |
| `<namespace>.u<uid>.autark8s.internal`, a namespace's suffix                                                                       | What every name of a namespace is under                                 | Ahmed (2026-12-16)                               |
| `acme.<suffix>`                                                                                                                    | The ACME service's name                                                 | Ahmed, on the lead's proposal (2026-12-16)       |
| `autark8s-dev zone add\|rm\|ls <name> --namespace <ns>`                                                                            | Zones                                                                   | Ahmed, on the lead's proposal (#377)             |
| A service is named by its namespace and kind, with no ID                                                                           | Addressing a service                                                    | The lead (2026-12-13)                            |
| `git`                                                                                                                              | The Git service's kind, beside `dns`                                    | Ahmed, on the lead's proposal (2026-12-13)       |
| `acme`, on port 8443 of the namespace's first gateway                                                                              | The ACME service's kind                                                 | Ahmed, on the lead's recommendation (2026-12-15) |
| `s3`, on port 9000 of the namespace's first gateway, at `s3.<suffix>` and `*.s3.<suffix>`                                          | The S3 service's kind                                                   | Ahmed, on the lead's proposal (2026-12-15)       |
| `autark8s-dev bucket add <name> --namespace <ns> [--object-lock]`, `bucket rm\|ls`, `bucket set <name> --versioning on\|suspended` | Buckets of a namespace's S3 service                                     | Ahmed (2026-12-15)                               |
| `autark8s-dev repo add\|rm\|ls <name> --namespace <ns>`                                                                            | Repositories of a namespace's Git service                               | Ahmed, on the lead's proposal (2026-12-13)       |
| `autark8s-dev git-key add\|rm\|ls <name> --namespace <ns> --key <public key file> --access read\|write`                            | Keys of a namespace's Git service                                       | Ahmed, on the lead's proposal (2026-12-13)       |

### A service is a rootless Podman container

- **Decided (Ahmed, on the lead's recommendation):** each service is a rootless Podman container in its namespace's network, run as a unit of the user's systemd session, with its image pinned by digest. The DNS service is BIND 9.20, which the spike proved with the pinned external-dns and cert-manager. (2026-12-12; closed the "how" of Q10)
- **Why:** one way to run every service, the same version for everyone, and a digest that changes only with a commit. Renovate does not update the digests, which are constants in the engine's Go code: they are changed by hand.
- **Cost:** Podman becomes a requirement of the dev platform.
- **Rejected:**
  - The distro's packages: versions differ per distro, and some services are packaged nowhere.
  - Our own Go code for each: fine for DNS alone, not for an ACME CA or S3.

### Every namespace has its DNS service, as its resolver

- **Decided (Ahmed):** the engine always starts the DNS service for a namespace, and every server's seed names the namespace's gateway as its resolver. The service is made and removed with its namespace, so Podman and the pinned BIND image are needed to create one. (2026-12-13)
  - **Why:** the order of commands does not matter.
  - **Rejected:** choosing the resolver by whether the service existed when the server was created (the lead's proposal): that made the order of commands matter.
- **Decided (Ahmed, on the lead's recommendation):** servers and clusters use the gateway as an ordinary resolver, on port 53. (2026-12-12; closed Q11)
  - The service listens there itself, with the one capability that takes in a network of the user's own. (2026-12-16)
  - **Why:** a host's `resolv.conf` and a Talos node's nameservers take no port.
  - **Rejected:** giving everything an address and a port, since nodes could not resolve the names at all.
- **Decided (the lead):** how BIND forwards, keeps namespaces apart, reloads and keeps zones unique, and that only `service show` shows the TSIG secret, as in design.md section 7 and dev-platform/README.md, "Services". (2026-12-13)
- **Decided (Ahmed, on the lead's proposal):** the engine generates a namespace's TSIG key. `service show dns` prints it. (2026-12-13, #377)
- **On the workstation:** the DNS server needs no privileged port and runs as the user; systemd-resolved takes a resolver's address and port (findings.md, "The network model, tried"). (2026-12-10)

## The build order, and what is postponed

### The engine's design and its steps

- **Decided (Ahmed):** the design of the engine and its steps are approved. (2026-12-11, #240) The steps as they stand are design.md section 8; the order of the services after step 7 follows the cluster spike, below.
- **Decided (Ahmed):** the engine is built in more and smaller steps than "servers, then services". (2026-12-11)

### Step 6 waits until it is needed

- **Decided (Ahmed, on the lead's recommendation):** adding and removing a namespace's ranges after it exists is not built now. (2026-12-12)
- **Why:** a namespace takes every range at create, and removing and creating it again is cheap. Nothing coming up needs more: the first host install of a release candidate uses one range.
- **Comes back when:** someone grows a running environment across subnets.

### Architecture reviews

- **Decided (Ahmed):** an architecture review of `dev-platform/` runs on `main` every Monday and Thursday. (2026-12-13)

### A cluster spike after DNS, then the remaining services

- **Decided (Ahmed, on the lead's recommendation):** after step 7 (services and DNS), a spike brings up two hosts and one small cluster on the dev platform, with a real outside party wherever a service does not exist yet. The remaining services are built in the order the spike shows. (2026-12-12)
- **Why:** nothing above the host layer has run on the dev platform: Talos nodes nested in host VMs, the cluster's network, the size of a fixture. A services-first order met these last.
- **Decided (Ahmed, on the lead's recommendation), for the spike (#403):** (2026-12-13)
  - **No real credentials.** The Git host is a throwaway repository served over SSH from the workstation. OpenTofu's state is on local disk, if the roots allow it. The platform comes from the public registry.
  - **No certificates.** A public CA issues nothing for an `.internal` name, and a real domain would bring in a real DNS provider in place of the dev platform's DNS service. The spike runs without certificates and records what breaks.
- **The lead's call:** the spike's project is a new one made by `autark8s init`, as a stranger's would be, with two hosts and one cluster. (2026-12-13)

## How the work is run

### The shared test laptop, commits and hooks

- **How to apply (lead):** one worker at a time has the test laptop for a live proof, from the install of its build to the proof's end: `dev-platform/tests/with-lock` holds the one lock for both. The proof runs on the installed package and leaves it installed; whoever is first installs their build over what is there. A run that reloads or restarts firewalld, restarts Docker, loads `br_netfilter` or reboots is cleared with the laptop's other users first. (2026-12-11, 2026-12-16)
- **Decided (Ahmed):** a hook is never skipped with `--no-verify`. On the shared test laptop the pre-push hook is turned off for the user by the git config key `autark8s.prePush`, value `off` (#396), and CI is relied on: workers there run the check that covers their change, push, and read the pull request's checks before they report. Commits are not rewritten, unpushed ones included. (2026-12-13)
- **Why:** see findings.md, "The shared test laptop". CI runs the same checks on every pull request.

### A Linux workstation is the only supported platform

- **Decided (Ahmed):** the dev platform runs on a Linux workstation and nowhere else. macOS is not supported, though an autark8s project's workstation may be one. (2026-12-16)
- **Why:** it is built from what only Linux has: a network namespace for each user and a veth link to it, rootless Podman with pasta, QEMU with KVM, and systemd for the daemon, each user's engine and every server and service. A port would be a second implementation.
- **Rejected:**
  - **A Linux VM on the Mac that holds the whole dev platform:** its servers need nested virtualisation, and Apple Silicon needs arm64 builds of the package and of every pinned image, which are x86_64.
  - **The CLI on the Mac, the engine on a Linux machine:** the namespace's names and addresses are not reachable from the Mac, so its clusters are used from the Linux machine anyway.

### The dev platform is installed from an RPM, or from source

- **Decided (Ahmed):** the dev platform gets a package installer: an RPM, and a method from source. Where it is installed from the package, the system keeps it up to date. (2026-12-14; part of Q12)
- **Decided (Ahmed):** the shared test laptop may always have the dev platform installed, for testing. Once the package exists, the laptop's install comes from it. (2026-12-14)
- **Decided (Ahmed):** the RPM is made after the implementation is done. From then on the build to prove is installed with `dnf`, and a live proof runs on what is installed, and installs and removes none of it. (2026-12-14, 2026-12-16)

### One package, `autark8s-dev`, as an RPM and a deb, published by the packages' own flow

Built for Fedora, AlmaLinux, Debian and Ubuntu: [packaging/autark8s-dev/](../../../packaging/autark8s-dev/).

- **Decided (Ahmed, on the lead's recommendation):** the dev platform is one package, `autark8s-dev`: the three programs, the root daemon's units, the engine's user units and the group. (2026-12-16)
  - **Rejected:** a second package for the root daemon. No one installs one without the other.
- **Decided (Ahmed):** it is an RPM and a deb. The RPM is built for Fedora and for AlmaLinux and published at `rpm.autark8s.org`; the deb is published at a repository of its own beside it. (2026-12-16; part of Q12)
- **Decided (Ahmed):** it is released as the repository's other packages are: a new version in its spec, merged to `main`, is built, signed with the packages' key and published, apart from an autark8s release. A package whose file name the repository holds is never replaced. (2026-12-16)
- **Decided (Ahmed):** on AlmaLinux, which leaves systemd-resolved off, the README's install turns it on; the package does not. (2026-12-17)
  - **Rejected:** the package turning it on, which changes the whole workstation's DNS against the distribution's preset.
- **Decided (Ahmed, on the lead's recommendation):** its RPM is built from a spec, as the others are, and its deb with Debian's own tools, not by a tool that writes both formats from one definition. (2026-12-16)
  - **Why:** the distributions' own tools proved better for support and for what a package can do (Ahmed, from the RPMs). Lint, the install test and publishing are shared with the other packages.
- **Decided (Ahmed):** a package is published when the version in its spec changes, not at each change to what it holds. This is the rule for every package of the repository. (2026-12-16)
- **Decided (Ahmed):** a package's check also runs on a change to what the package is built from: the dev platform's on a change to `dev-platform/`, but for its live proofs and its README. (2026-12-16)
  - **Why:** a publish builds every unit each time, so a change that breaks one package's build would stop the publishing of the others.
  - **Cost:** a pull request that changes the dev platform's code also builds and tests its package.

- **Decided (Ahmed, on the lead's recommendation):** the package turns the engine's socket on for every user: its user units are the system's, and a user's first `autark8s-dev` command starts their engine. (2026-12-16)
  - **Cost:** a socket at rest in the session of a user who never uses the dev platform. No process runs for them.
- **Decided (Ahmed):** the package makes the group `autark8s-dev` and never removes it, so a user is put in it once: a removal, a new install or a new version leaves its members. Putting a user in stays a step of the machine's administrator, with a new login after it. (2026-12-16)

### The packages' flow is made one before the dev platform joins it

Built for the RPMs and for the deb repository: [packaging/README.md](../../../packaging/README.md) says how it works.

- **Decided (Ahmed):** each unit that is packaged has a folder under `packaging/`, with its spec, its sources and its tests. `selinux/` becomes `packaging/selinux/`; the host's package and the two exporters get `packaging/host/`, `packaging/libvirt-exporter/` and `packaging/smartctl-exporter/`; the dev platform's is `packaging/autark8s-dev/`. What serves every package stays in `packaging/` itself: `publish`, `sign-repo`, `verify-repo`, the lint settings and the key. (2026-12-16)
- **Decided (Ahmed):** each unit has a workflow of its own, `<name>-pkg-check.yaml`, which only another workflow calls. It builds, lints and tests that unit's packages. (2026-12-16)
  - **It is called from two places:** `ci.yaml`, for a pull request that changes the unit's paths, and `rpm-publish.yaml`, on `main`, which then publishes what the repository lacks. `deb-publish.yaml` does the same for the deb.
  - **Why:** a check knows nothing of publishing, and a change to one unit runs that unit's check alone. Today the policy's workflow builds every package, and so it runs for each of their paths.
  - **One unit needs others:** the host's package requires the policy's packages and the exporters, and its install test installs them. Its check builds them, and its paths hold theirs.
- **Decided (Ahmed):** a check's paths are in its own workflow file, as the top-level `env` value `PKG_CHECK_TRIGGER_PATHS`, one pattern a line, read by `ci.yaml` and by the publishing workflows. (2026-12-16)
  - **Why there:** a workflow that is only called takes no `paths`, and a `push` trigger to hold them would run the check a second time on `main`.
  - **Rejected:** a file of paths beside the spec (a second place); each unit's workflow calling the publishing at its end (Ahmed); one workflow for every package with the policy's checks as a job (it keeps every unit's paths in one list).
- **Decided (Ahmed):** every unit is built in the one build-tools image of its distribution, `images/<distro>-build-tools`, as the packages are today, and no unit has an image of its own. They then all build alike. (2026-12-16)
  - **What the dev platform adds to them:** Go, at the version the repository pins and not the distribution's: every distribution builds with the one Go the repository tests with. The deb needs such an image for its distribution.
- **Decided (Ahmed):** the releases the packages are built for are named in one file, `packaging/distributions.yaml`: each distribution with its list of major versions, such as `fedora: [45]` and `debian: [trixie]`. Each check and each publishing workflow builds for every release the file lists. (2026-12-16)
  - **Why:** when a distribution publishes a new release, it is added beside the old one, and the old one is kept for a limited time and then taken out.
  - **The first list (Ahmed, on the lead's proposal):** `alma: [10]`, `fedora: [45]`, `debian: [trixie]`, `ubuntu: [resolute]`.
  - **A release taken out of the file gets no new package, and what was published for it stays:** nothing removes a release's tree from the bucket.
  - **What it changes:** a build-tools image today pins one release in its Dockerfile. It is built once for each release the file lists, each base pinned by its digest.
- **Decided (Ahmed):** the deb's repository has one suite for each major version, named by its codename, as the RPMs' has a folder for each. (2026-12-16)
  - **Rejected:** one suite for every Debian and Ubuntu release (the lead's proposal: the programs are static, so one build runs on all). A release that needs a build of its own would then need a second repository.
- **An adopter's machine sees no change:** the packages' names, the repository's layout and the key stay.
