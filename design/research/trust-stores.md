# Private CA roots in a workstation's trust store

How TLS clients treat a private root in the system store and the limits on it: a name constraint, no address, server authentication only. Gathered 2026-12-14 to 2026-12-16 in rootless Podman containers of Fedora 45, Debian 13 and Ubuntu 26.04 and on a Fedora 45 workstation, with roots made by Go's `crypto/x509`. The wildcard common name was tried 2026-12-31. Clients: curl, Go, OpenTofu 1.13.11, git, Python, Podman, OpenSSL (4.0.3/4.0.4 Fedora, 3.5.10 Debian, 3.5.5 Ubuntu), GnuTLS (3.8.14, 3.8.9, 3.8.12), NSS (3.134, 3.135), Java (OpenJDK 27, 21, 25, Temurin 27). **L** means tried.

## How a store is rebuilt

- **Fedora:** a file in `/etc/pki/ca-trust/source/anchors/` and `update-ca-trust`, or `trust anchor`. **Debian and Ubuntu:** a file in `/usr/local/share/ca-certificates/` and `update-ca-certificates`, with `--fresh` on removal; `trust anchor` fails there. About 2 seconds each. **L.**
- **A running Go or Python program keeps the roots it loaded** until it restarts; a Go program also misses an added root until then. **L.**
- **Debian's tool writes the bundle with the process's umask,** so a sandboxed caller needs `0022`. **Debian and Ubuntu keep one bundle for every purpose;** Fedora keeps separate ones for TLS, email and code signing. V (code): `update-ca-trust`, `update-ca-certificates`.
- **Java's store on Debian keeps a removed root:** `update-ca-certificates --fresh` does not take it out of `/etc/ssl/certs/java/cacerts`; Ubuntu's does. A sandbox that stops `ca-certificates-java`'s hook leaves Java's store lagging until the next update outside it. **L.**
- **Browsers:** Firefox and Chromium trust the system store on Fedora, and not [on Debian and Ubuntu](#browsers-on-debian-and-ubuntu). **L.**
- **On Debian and Ubuntu `libnss3`'s `libnssckbi.so` is Mozilla's built-in roots, not p11-kit,** so NSS there does not trust the system root.

## Browsers on Debian and Ubuntu

Tried on 2026-12-31 in VMs of Debian 13 (Firefox ESR 153.9, Chromium 156, Google Chrome 159, `certutil` of NSS 3.110) and Ubuntu 26.04.1 (the snaps of Firefox 162 and Chromium 159, `certutil` of NSS 3.120), on a virtual X display, against the sign-in service of `autark8s-dev` 0.3.2. All **L**.

| Browser                         | Its store, `cert9.db`, is in                                                                 |
| ------------------------------- | -------------------------------------------------------------------------------------------- |
| Firefox ESR, Debian             | `~/.config/mozilla/firefox/<profile>/`                                                       |
| Chromium and Chrome, Debian     | `~/.local/share/pki/nssdb/`; `~/.pki/nssdb/` if there                                        |
| Firefox, Ubuntu's snap          | `~/snap/firefox/common/.mozilla/firefox/<profile>/`                                          |
| Chromium, Ubuntu's snap         | `.local/share/pki/nssdb/` in `~/snap/chromium/<revision>/`; `.pki/nssdb/` there if it exists |
| Firefox ESR, `~/.mozilla` there | `~/.mozilla/firefox/<profile>/`                                                              |

- **None trusts the system store,** and Firefox's enterprise-roots switch did not work on Debian. With the root added by `certutil -A -t C,,` each opens the site with no warning, and with it deleted each warns again.
- **Never started:** there is no store to write to. Each makes its own at its first start.
- **Running:** Firefox trusts an added root in the next tab. Chromium trusts it, or stops trusting a deleted one, only after a restart. Deleted under a running Firefox, the root still held on Debian until a restart. `certutil` wrote while each ran, and SQLite's integrity check passed after.
- **Several profiles:** each Firefox profile has a store. Chromium's profiles share one.
- **A refresh of Chromium's snap copies the store to the new revision,** and leaves the old revision's copy, root included.
- **A Firefox primary password:** `certutil` asks for it on the terminal. Without it, it fails and leaves the root in the store untrusted.
- **Two roots of one name are both kept,** and `certutil -D` deletes one at a time.
- **A name constraint on the added root is enforced:** `nc.example.com` was refused with the limit on the root alone and through an intermediate, and so was `127.0.0.1`.
- **A Firefox policy, `Certificates.Install`,** works for the package and the snap, and the site stays trusted after the policy file is gone.

## What is enforced

- **Every client tried enforces a name constraint on a DNS name,** on a root and through an intermediate: `x.dev.internal` accepted, `example.com` refused. A wildcard common name is [not held to it](#what-is-not-enforced) by all. No client refused a root for the critical extension. **L.**
- **Java ignores the constraint on a root it trusts and enforces it on an intermediate** ("name constraints check failed"). **GnuTLS ignores a root's purpose and checks an intermediate's.** So the limits sit on both. **L.**
- **An address must be excluded explicitly.** With the name limit alone a certificate for any address is accepted; with IPv4 ranges alone, Debian's and Ubuntu's GnuTLS accept every IPv6 address (`::1`, `::`, IPv4-mapped, NAT64, 6to4). Excluding `::/0` has every client refuse every IPv6 address, except that Java reads an IPv4-mapped address as its IPv4 address. A limit that allows no address is enforced by all, Java too. **L.**
- **A certificate's subject must be empty or a DNS name** under the limit: GnuTLS refused another common name. A leaf with only a hand-made alternative name and no subject needs that name marked critical, or Java refuses it as malformed. **L.**
- **A directory-name limit makes Go refuse every certificate** under the CA, so none is used. **L.**
- **Other names on a server leaf are refused** by every client on all three systems: an address as a DNS name, an outside address or public name only in the common name, an upper-case public name, a URI at an address, an SRV name, a directory name. A wildcard common name is the exception, below. **L.**

## What is not enforced

| Leaf                                             | Go      | NSS (Fedora) | OpenSSL                                                                                                                              | GnuTLS                                                                | Java                                         |
| ------------------------------------------------ | ------- | ------------ | ------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------- | -------------------------------------------- |
| Code signing, `O=Example Corp`                   | refused | refused      | **accepted** through OpenSSL's default paths on Fedora (4.0.3), and on Debian and Ubuntu; refused given Fedora's code-signing bundle | refused                                                               | **accepted**                                 |
| Client `CN=Example Admin`                        | refused | refused      | refused                                                                                                                              | refused                                                               | **accepted**                                 |
| Client for `x.ca-live.internal`                  | refused | refused      | refused                                                                                                                              | refused                                                               | **accepted**                                 |
| Server with only `https://example.com/`          | refused | refused      | refused                                                                                                                              | **accepted** on Debian (3.8.9) and Ubuntu (3.8.12); refused on Fedora | refused                                      |
| Server, common name `*.example.com`, no DNS name | refused | refused      | **accepted** (4.0.4, 3.5.10, 3.5.5)                                                                                                  | refused                                                               | **accepted** on 17; refused on 21, 25 and 27 |

- **A wildcard common name with no DNS name passes OpenSSL's name limit.** The leaf was signed by an intermediate and checked for `www.example.com`. OpenSSL refuses `www.example.com` as the common name, or as a DNS name, for the limit, and accepts `*.example.com`, also when an ACME service's CA below the intermediate signed it. `example.com` itself is not matched, and a leaf that also has a DNS name under the limit is refused for the outside name. Over TLS on Fedora 45, curl 8.21.0, Python 3.15.3, git 2.98.0 and Node 26.15.1 accepted it. Java 17.0.12 accepted it; OpenJDK 21.0.13, 25.0.5 and 27.0.1, Go 1.27.5 and GnuTLS refused it, as did NSS 3.135. Browsers were not tried. **L.**
- **Java checks no CA's purpose,** and holds a subject to the DNS limit only when it reads as a DNS name (`CN=admin` was refused, `CN=Example Admin` was not). **L.**
- **NSS's own TLS name check** (`tstclnt`, NSS 3.135, Fedora) took a common name `example.com` when the alternative names held no DNS name, and did not hold it to the limit. With no address allowed in the limit it refuses. `certutil -V` accepted the chain. Programs that use NSS's libssl rather than Gecko's verifier were found from package dependencies, not run. **L.**
- **Browsers refuse such a leaf:** Firefox 162 with `SSL_ERROR_BAD_CERT_DOMAIN`, Chromium 159 with `ERR_CERT_COMMON_NAME_INVALID`. **L.**
