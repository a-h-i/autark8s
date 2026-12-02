# Chimera Linux, and the tools on it (image of 2026-11-03)

What the Chimera Linux container image and mise's tools on musl do, for the BSD-userland job (`images/bsd-userland/`). Gathered on 2026-11-24.

## The image

- **`chimeralinux/chimera` publishes one tag, `latest`.** On 2026-11-24 it was the index `sha256:b58ec2b8c80561ba8f41d8852463585d22299b38737ce36d7d926cabf9c94174`, built 2026-11-03, for amd64 and arm64 among others. V: `crane ls chimeralinux/chimera`, `crane digest` and `crane config` on that day; https://hub.docker.com/r/chimeralinux/chimera
- **The userland is chimerautils, FreeBSD's tools ported to Linux.** `sed -i` needs an argument, `stat -f %Lp` and `date -j -f` work, `sleep` takes no `infinity`. V: https://chimera-linux.org/about/ and https://github.com/chimera-linux/chimerautils; seen in the image.
- **libc is musl** (`/lib/ld-musl-x86_64.so.1`); `/lib64` is a symlink to `lib`. Seen in the image.
- **The base image has no `bash`, `git`, `tar`, `pgrep`, `findmnt`, `ssh-keygen` or compiler.** It has `getent`, which macOS lacks, and OpenSSL 3 (`openssl3`), where macOS has LibreSSL. Seen in the image.
- **Packages** (apk, `repo.chimera-linux.org/current/main`), seen with `apk search` on 2026-11-24:
  - `findmnt` is in `util-linux-mount`;
  - `tar` is bsdtar, in `libarchive-progs`;
  - `bash` is 5.3; `python` is 3.14.6;
  - `gcompat` 1.1.0 exists.
- **Docker and podman mount `/dev/shm` as tmpfs** (64 MiB) in the container. Seen in `/proc/self/mountinfo`.

## mise's tools on musl

Seen with mise 2026.10.24's musl build (`mise-v2026.10.24-linux-x64-musl`, checksum from the release's `SHASUMS256.txt`) and the repo's `mise.toml`:

- **`mise install --locked` asks for the platform `linux-x64-musl`,** and fails for every tool when the lock has no entry for it.
- **`mise lock` with `linux-x64-musl` and `linux-arm64-musl` in `lockfile_platforms`** adds entries for every tool and changes no other line. For most tools the URL is the same as `linux-x64`'s, since they ship one static Linux build.
- **Python comes from python-build-standalone's musl build:** `python3` 3.13.18, dynamically linked to musl. `uv` 0.13.7 is its `x86_64-unknown-linux-musl` build. The pipx tools install from the existing `.mise/locks/` sidecars, whose `uv.lock` already lists musllinux wheels with hashes: ansible-core 2.22.0 and ansible-lint 26.11.0 run.
- **Every Go tool is static and runs,** except two that link glibc dynamically (`NEEDED libc.so.6`, interpreter `/lib64/ld-linux-x86-64.so.2`):
  - `alloy` 1.22.0 (Grafana ships no musl build): under `gcompat` it segfaults at start;
  - `jv` 6.0.3: runs under `gcompat`.
- **Both run with glibc's own loader and libraries** copied from Debian (`debian:trixie-20261123-slim`): `/lib/ld-linux-x86-64.so.2` and `libc.so.6`, `libdl.so.2`, `libpthread.so.0` in `/lib/x86_64-linux-gnu/`, the loader's default path. musl's loader never reads that folder.
