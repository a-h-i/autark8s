# SELinux policy for the host's collectors: plan

A plan, not a description of the repo: nothing here is built yet.

**Goal:** hosts enforce SELinux, set by the platform, and each collector Alloy scrapes on a host from outside AlmaLinux runs in a domain of its own with the access its job requires, on every system the platform supports.

**Tracked in:** [#142](https://github.com/a-h-i/autark8s/issues/142).

**State:** decided in outline (below); the open questions are at the end. Phase 1's iterations: [iterations.md](iterations.md).

## The problem

- **The mode is whatever the install left.** Neither the install's kickstart nor the host playbook sets it: a host installed by the install playbook gets Anaconda's default, enforcing; one installed with Hetzner's installimage is permissive. The fleet runs permissive.
- **The collectors run unconfined.** systemd starts anything whose binary has no policy as `unconfined_service_t`: the libvirt exporter and the smartctl exporter.
- **Unconfined breaks the libvirt exporter under enforcing.** It connects to `/run/libvirt/libvirt-sock-ro`, served by `virtproxyd`. virtproxyd reads the client's `/proc/<pid>/stat` to identify it, and the policy lets `virtproxyd_t` read that only for user sessions (`unconfined_t`, `userdomain`) and libvirt's own domains, not for `unconfined_service_t`. `libvirt_up` is `0` and `LibvirtExporterDown` fires. `dontaudit` hides the denial. Seen on a host, then confirmed on a lab VM ([troubleshooting/host-selinux.md](../../../docs/troubleshooting/host-selinux.md)).
- **Some of libvirt works only by accident.** AlmaLinux 10's policy ships `virtqemud_t`, `virtstoraged_t` and `virtsecretd_t` as permissive domains. A client of virtqemud running as `unconfined_service_t` is denied the same `/proc` read there, logged with `permissive=1` and allowed.
- **The policy moves.** Types appear, are renamed or leave the permissive list between releases, and other systems run libvirt as one daemon (`libvirtd`, `virtd_t`) instead of the modular ones.

## The design

The policy is written in the refpolicy language (`.te`, `.if`, `.fc`), built with `selinux-policy-devel` against each release's interfaces, and shipped as RPMs from an autark8s dnf repo, which every host gets, as it gets EPEL and Grafana's. The package loads the modules and relabels what they cover; removing it removes them. The host playbook installs the packages, and the install and host playbooks both set the mode.

- **The repo is used as the Alloy role uses Grafana's:** GPG checks on the packages and the repo's metadata, but the packages are not excluded: `update.yml` updates them with the rest of the system. They follow what libvirt, AlmaLinux and Fedora keep stable within a release, which moves less than autark8s itself.
- **The repo is our own:** packages built in our CI by `rpmbuild` in each release's build-tools image, which is that release's own toolchain; signed with our own key, packages and repo metadata both; every version kept, so a host can go back to an earlier one; served as a static tree from Cloudflare R2 (bucket `rpm`), at `rpm.autark8s.org/<almalinux|fedora>/$releasever/$basearch/`. `noarch` packages go into every architecture's tree. AlmaLinux's `$releasever` is the major release, `10`, so one tree serves every 10.x host, built in the newest minor's image.
- **The packages have their own version, in the spec's `Version:`,** decoupled from autark8s's releases. A new version on `main` is the decision to deploy it: on every push to `main`, CI builds the packages and publishes, signed, each name and version the bucket doesn't have yet, then regenerates and signs the repo's metadata; a name already there is skipped, never built over. Nothing forces a bump: changes to the policy can land without one, and `selinux/delta` shows what each pull request changes. `update.yml` moves hosts to the newest published version.
- **Published files are immutable,** so they are served with long cache times. A package's file name (its name, version, release and architecture) is never published twice: one already in the bucket is skipped, so a rebuild of the same version needs a new `Version` or `Release`. The repo's metadata files carry their checksum in their names (`createrepo_c`'s default); only `repodata/repomd.xml` and its signature change in place, and they get a short cache time.
- **The signing key** is the project's, not a person's, and separate from the tag-signing keys in `.github/release-signing-keys/`: Ed25519 (OpenPGP v4), primary `A734F363EC0E729E58E8C2650E4A66D49F2CE235`, signing subkey `17E389DFCBBF649E5D6BB4D5CD3E4E507C9804A9`, both expiring 2029-12-08. Its public certificate is in the host collection, `roles/autark8s_repo/files/RPM-GPG-KEY-autark8s`: hosts get it from there.
  - **Ed25519, not post-quantum:** on AlmaLinux 10 and Fedora 45, librepo rejects a post-quantum (ML-DSA-65+Ed25519) signature on `repomd.xml`, and RPM can carry one only in a v6-format package, which AlmaLinux's `rpmbuild` doesn't make. The move to post-quantum is a rotation, once librepo verifies those signatures.
  - **The primary** is kept in this repository, encrypted with age to the maintainers' post-quantum recipients only (`packaging/package-signing-key.asc.age`, to `packaging/maintainers.age.recipients`); never to CI. Adding or removing a maintainer is an edit to the recipients and a re-encryption by one who can decrypt.
  - **A signing subkey** is the CI's secret; the build signs the packages and the repo's metadata with it, through `gpg` and `rpmsign` in the build-tools images. The secret is `gpg --export-secret-subkeys`, a stub primary beside the secret subkey: `gpg` can't use the subkey-only export `sq` writes.
  - **Hosts get the public key from the host collection,** which the host playbook writes: it reaches them through the signed release tag, not from the server that serves the packages.
  - **Rotation:** a new subkey under the same primary needs nothing on hosts. A new primary comes in a release that ships both public keys, listed both in the repo file; the packages are rebuilt with a bumped `Release` and signed with the new key, never re-signed in place, and a later release drops the old key.
- **One package build per supported AlmaLinux release, and per Fedora release,** each requiring the `selinux-policy` version it was compiled against. Fedora's packages are published from the same repo; the interfaces should let the same sources build there unchanged, and `make check` runs against both systems' policy. Fedora gets no lab runs and no VM installs of the platform, locally or in CI: the platform's hosts run AlmaLinux.
- **A collector's port label ships as a module in CIL** (`<collector>_port.cil`, one `portcon`): a refpolicy module can't label a port, and in a module the label installs and erases with the package, with no `semanage` in a scriptlet.
- **A spec file built the way Fedora packages independent policy:** `BuildRequires: selinux-policy-devel`, `%{?selinux_requires}`, the modules installed with `%selinux_modules_install` and removed with `%selinux_modules_uninstall` on erase, and the relabel wrapped in `%selinux_relabel_pre` and `%selinux_relabel_post`, on install and upgrade (`%pre`, `%posttrans`) and on erase (`%preun`, `%postun`), since an erased package has no `%posttrans`. `rpmlint` checks it.

- **Flat names in the refpolicy style, prefixed `autark8s_`:** a collector's types are `autark8s_<collector>_t`, `_exec_t`, `_conf_t` and `_port_t`, such as `autark8s_libvirt_exporter_t`. They read like every other type on the system and work with every tool and with an adopter's own `.te` modules.
- **A base module and one module per collector,** as each service has its own module in the distribution's policy: `autark8s` holds the shared base and anything shared; `autark8s_libvirt_exporter` and `autark8s_smartctl_exporter` hold a collector each. `semodule -l` lists each, and `semodule -d <module>` switches one collector's policy off. The base loads first and stays while a collector module is loaded.
- **Rules through the distribution's interfaces,** such as `init_daemon_domain`, not raw `allow` rules on its types, wherever an interface exists: a release that renames or splits a type changes the interface with it. A raw rule, in a `gen_require`, only where no interface covers the access.
- **A shared base:** a template in `autark8s.if`, `autark8s_collector_template(<collector>)`, that declares a collector's four types and gives what every collector has:
  - a domain, its executable type and its config type;
  - its entry from systemd (`init_daemon_domain`);
  - reading its own config, writing to the journal through the socket systemd hands it, the usual reads every service makes (its libraries, locale, `/proc/self`);
  - a port type for its metrics port, bound on 127.0.0.1, and Alloy connecting to it.
- **One domain per collector,** each declaring its types, calling the base and adding the access its job requires, so a collector gets nothing another needs, and an AVC names the collector.
- **Rules come from the job, not from a run.** Each rule answers what the collector must do to do its job, on any system the platform supports, whether or not the lab happened to hit it. The lab checks that nothing is missing; it doesn't decide what is granted.
- **Rules on types a system may lack go in `optional_policy` blocks,** so one module loads everywhere.
- **The install and host playbooks set SELinux to enforcing explicitly,** so the mode no longer depends on how the host was installed. A problem on a host is met by making the one denied domain permissive (`semanage permissive -a <domain>`), which the playbooks leave alone. A per-host opt-out of enforcing is a later follow-up.
- **Each new domain starts permissive (`permissive <domain>;`)** in the lab, until a run under enforcing with `dontaudit` off shows it denied nothing; then it ships enforcing.
- **Tested in the existing host playbook runs** (`tests/host-vm/`), with no new run or variant: targeted asserts that the packages are installed and that no `autark8s_*` domain was denied.
- **Proven on a lab VM per AlmaLinux minor release:** install from the hosts' tree, run the roles, enforce, reboot with a guest running, and read the denials with `dontaudit` off. The checks are static and can't prove a policy.
- **Not a breaking change:** it fixes what adopters' hosts already have, a collector that fails under enforcing. Its release note is a minor fix, under `## Fixed`: the collectors no longer fail under enforcing.

### The libvirt exporter's job

Read libvirt's state, read-only, over its local socket.

- **Reach libvirt through any read-only entry point:** search `/run/libvirt`, write its sockets and `connectto` the daemon behind each: `virtproxyd_t` (`libvirt-sock-ro`, `virt_var_run_t`), `virtqemud_t` (`virtqemud-sock-ro`, `virtqemud_var_run_t`), and `virtd_t` where one `libvirtd` serves everything.
- **Be identified by the daemon:** each of those daemons may read its process state, as `ps` does: search its `/proc/<pid>`, read the files and links there, `getattr` on the process.
- **Through the distribution's interfaces:** `virt_stream_connect` reaches `virtd_t` and every modular daemon (the `virt_driver_domain` attribute), and `ps_process_pattern` lets them read the exporter's process state.
- **Read-only is libvirt's to enforce, not SELinux's:** a daemon's read-only and read-write sockets carry the same label, so the policy can't tell them apart. libvirt's socket permissions keep the exporter, a `DynamicUser`, to the read-only ones.
- **Nothing else of libvirt's:** not its images, or `virtlogd`, which only QEMU and the daemons talk to.

### The smartctl exporter's job

Run smartctl on every drive and read what it prints.

- **Run smartctl, and nothing else, in a domain of its own:** `autark8s_smartctl_t`, entered only through `autark8s_smartctl_exec_t`. It opens the drives read-only and sends SMART and NVMe commands by `ioctl`, with `sys_rawio` and `sys_admin`, and writes to the exporter's pipe.
- **Not the distribution's domain for disk tools:** `fsadm_t` is entered through `fsadm_exec_t`, which also labels `mkfs`, `fdisk` and `hdparm`, and may write to every drive.
- **smartctl's label is a local file context,** set by the policy package's scriptlets with `semanage fcontext`: the distribution's policy labels `/usr/bin/smartctl` `fsadm_exec_t`, and a module can't give the same path another label.
- **List the drives:** read `/dev/disk/by-id` and the block devices' attributes in `/sys`.
- **No device access of its own.**

## Maintainer tooling

For maintainers of autark8s developing the policy on a workstation, as a normal user. Not on hosts.

- **Build images, one per distribution, as `images/bsd-userland/` is built:** `images/alma-build-tools/` and `images/fedora-build-tools/`, each a `Dockerfile` from the distribution's pinned image and a `run` script that builds it locally with podman or docker and runs a tool in it. Not published. They are the bases the repo builds for each distribution from: the policy's tools now, the packages' builds. The distribution's version is a build argument, and the local image is tagged with it: `autark8s-alma-build-tools:<AlmaLinux version>`, `autark8s-fedora-build-tools:<Fedora version>`, so each version's image is kept beside the others. Rootless, and no SELinux needed on the workstation.
- **Native packages too:** most tools read a compiled policy file and don't care where it came from, so a maintainer can run them from their own system's packages. `selinux/README.md` lists them for Fedora and AlmaLinux only; on any other system the maintainer uses the image. The images and the native list carry the same set: the policy tools above, `selinux-policy-devel`, and `rpm-build` with `rpmlint` for the package.
- **Scanned, every image the repo builds;** the gate is for the images we release, so `bsd-userland`, which tests compatibility, is reported but never fails:
  - **issues in the Dockerfiles:** hadolint, pinned in `mise.toml`, as a check of the repo's own files (`scripts/check.d/`), so the pre-push hook and the check workflow run it;
  - **vulnerabilities in the built images:** Trivy, in a workflow that builds each image and scans it on pull requests that touch `images/**` and daily, since advisories appear for an unchanged image. Findings go to GitHub's code scanning as SARIF. A mise task runs the same scan locally. **Any finding that has a fixed version fails the job, whatever its severity;** findings without a fix are reported only. Renovate pins each `FROM` image by digest and opens the pull request when the distribution refreshes it; each `Dockerfile` upgrades its packages when it builds (`dnf -y upgrade --refresh`), so package fixes need no pull request, and a failing scan means a fix exists that didn't reach the image, for a person to look at; the images follow the distribution's errata, `selinux-policy-targeted` included, and `sediff` shows a change of base.
- **What needs AlmaLinux's policy, and so `alma-build-tools`:**
  - **the build:** the release's `selinux-policy-devel`, whose interfaces and `Makefile` the modules are compiled with, so a module for AlmaLinux is built in `alma-build-tools`;
  - **the base:** the release's policy store, that ours is loaded into for `sediff`;
  - **`semanage` and `matchpathcon`:** they act on a policy store and its file contexts, so in `alma-build-tools` they answer for AlmaLinux.
- **The tools and their jobs:**

| Tool                                        | Job                                                                                                                                                  | Kind                    |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `make -f /usr/share/selinux/devel/Makefile` | Compiles each module against the release's interfaces into a `.pp`                                                                                   | Build                   |
| `rpmbuild`, `rpmlint`                       | Builds the package from the spec and checks it                                                                                                       | Build                   |
| `sediff`                                    | The semantic difference between the base alone and the base with our module                                                                          | Report, never pass/fail |
| `sesearch`                                  | The rules the `autark8s` domains are granted, checked against what their jobs require                                                                | Check                   |
| `seinfo`                                    | Types, attributes, ports and modules of a policy                                                                                                     | Operator                |
| `sedta`                                     | Which domain transitions lead where                                                                                                                  | Operator                |
| `seinfoflow`                                | Which domains information can flow between                                                                                                           | Operator                |
| `matchpathcon`                              | The label a path gets                                                                                                                                | Operator                |
| `semanage`                                  | Ports, file contexts, permissive domains and modules in a store                                                                                      | Operator                |
| `sepolicy generate`                         | A skeleton for a new collector's module, read for the interfaces it picks; never shipped as it comes, since it starts permissive with broad defaults | Scaffold                |

- **A `Makefile` drives them, as SELinux policy is built elsewhere** (`selinux-policy-devel`'s own `Makefile`, refpolicy). It sits in `selinux/` with the `.te`, `.if` and `.fc` sources and the package's spec, and calls the devel `Makefile` for the modules. `DIST=alma` (the default) or `DIST=fedora` picks the system; the build runs in that system's image, against the release the image pins, into `build/<dist><release>/`. `make` compiles, `make diff` writes the `sediff` report and `make check` runs the `sesearch` checks. A target rebuilds only when its sources or the base changed. It is written for GNU make: the images and the policy's tooling are for maintainers on Linux, and are exempt from the BSD userland support that adopters' tools keep.
- **`make diff` loads the modules into a copy of the release's policy store** in the image and compares its compiled policy with the store's own.
- **The compiled policy and its `sediff` report are versioned with the release,** beside the modules.

## Phases

1. **The policy.** The autark8s repo, its signing and one build per AlmaLinux release, proven on the policy packages alone: `autark8s-selinux` (the base) and a subpackage per collector. The `autark8s-host` package requires them, so the install and the host playbook bring them ([hosts.md](../../hosts.md#3-what-runs-on-a-host)); the install and host playbooks set enforcing. The collectors stay where they are now, and the policy labels them there.
2. **Packaging the rest.** The software Ansible installs on a host from outside AlmaLinux's repos moves into the autark8s repo as signed packages: smartctl_exporter (a tarball copied to `/usr/local/bin`), the libvirt exporter (an unsigned upstream RPM), and the rest of that list, settled when the phase starts. Each package depends on its policy subpackage.

## Out of scope

- **Alloy stays `unconfined_service_t`.** It needs nothing it lacks there.
- **atop** runs as `initrc_t`, and is denied nothing.
- **libvirt's own clients,** such as `libvirt-guests`: their reads by `virtqemud_t` are the distribution's policy.

## Alternatives

- **One domain shared by all collectors** (`autark8s_collector_t`). Rejected (Ahmed): every collector would get the union of their access, and an AVC wouldn't name the collector.
- **Grant only what a lab run shows.** Rejected (Ahmed): it breaks on the first system or release where the job takes a path the lab didn't.
- **Leave the hosts permissive.** Rejected: it turns off sVirt's separation between VMs and every service's confinement.
- **`semanage permissive -a virtproxyd_t`.** The immediate fix for one host until the module ships. The troubleshooting page carries it.
- **Point the exporter at `virtqemud-sock-ro`.** Works only while `virtqemud_t` stays permissive.
- **One rule letting libvirt read `/proc` of all `unconfined_service_t`.** Small, but grants it for every unconfined service, and leaves ours unconfined.
- **Run the exporter as a type libvirt already trusts.** None fits: the trusted ones are user sessions and libvirt's own daemons.

- **CIL, with blocks and dotted names** (`autark8s.libvirt_exporter.process`), the base inherited with `blockinherit`. Rejected (Ahmed): we stick to the established norms. Raw rules on the distribution's types break when a release renames or splits one, and refpolicy has the tooling: `selinux-policy-devel`, `sepolicy`, `audit2allow -R` and the RPM macros all assume it.

- **One module for everything** (`autark8s`). Rejected (Ahmed): not the norm, and one collector's policy can't be switched off alone.

- **Load the modules from Ansible (`semodule -i`).** Rejected (Ahmed): policy is shipped in packages, as the distribution's is.

- **The collectors packaged with the policy from the start.** Rejected (Ahmed): the policy proves the repo and its builds on something small first; packaging everything is phase 2.

- **COPR.** Rejected (Ahmed): it keeps one build per package and project and deletes the rest after 14 days, so a release's pinned version disappears two weeks after the next build. COPR prunes per package name, so one project per release, or the version in the package's name (`autark8s-selinux-0.0.3`), would work around it; the second makes each version a separate package, so moving a release is an install and a removal with `Obsoletes`, not an upgrade.

- **A per-host setting for the mode.** Deferred (Ahmed): hosts enforce; a per-host opt-out is a later follow-up.

- **The packages excluded from `update.yml`, the exact version pinned per autark8s release.** Rejected (Ahmed): the policy follows what libvirt and the distribution keep stable within a release, which is stabler than autark8s; `update.yml` updates it.

- **Build in `mock`.** Rejected: the build-tools image already is the release's toolchain, rebuilt for every run, and `mock` needs a privileged container for its chroots.

- **Publish from the autark8s release workflow, the package taking autark8s's version.** Rejected (Ahmed): the packages are decoupled from autark8s's releases; a new package version is a new deployment.

- **Fail a pull request that changes the policy without bumping the version.** Rejected (Ahmed): changes may land in steps without being deployed; the bump on `main` is the decision to release.

- **The primary in SOPS, with a root `.sops.yaml`.** Rejected (Ahmed): SOPS wraps a single opaque file in a JSON document and needs a creation rule matched by the input's path; age encrypts the file as it is.

- **A post-quantum signing key now.** Rejected: repo metadata can't carry a post-quantum signature that dnf accepts on either system yet (tested 2026-12-08).

- **The primary kept offline by one person, or in a private repo.** Rejected (Ahmed): it stays in this public repo, encrypted; we practice what we preach.

- **An image named for SELinux, or published to `ghcr.io` now.** Rejected (Ahmed): the images are the build bases for each distribution, built locally for now.

- **Fail only on critical or high findings with a fix.** Rejected (Ahmed): any finding with a fix fails.

- **Every package pinned in the `Dockerfile`s, with Renovate opening a pull request per fix.** Rejected (Ahmed): a pull request for nearly every erratum; Renovate's reading of RPM repositories unverified.

- **mise tasks for the policy's build, diff and check.** Rejected (Ahmed): a `Makefile` is how SELinux policy is built, and it tracks which outputs are stale.

## Open questions

- **A published, ready-to-go variant of the build images:** to study later.
