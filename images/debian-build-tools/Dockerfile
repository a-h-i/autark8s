# Debian's tools for building and inspecting what autark8s ships for Debian: the deb build tools, apt's archive
# tools and Go.
# Built and run by images/debian-build-tools/run.

# The release built when none is named.
ARG RELEASE=trixie
# A base for each release packaging/distributions.yaml lists; Renovate moves its digest.
FROM docker.io/library/debian:trixie@sha256:3cda3ca472ce45507a5109c6a3907093e24d9ae67d55954c9a07a45665dafba2 AS release-trixie

FROM release-${RELEASE}
ARG RELEASE
RUN . /etc/os-release && [ "${VERSION_CODENAME}" = "${RELEASE}" ]
# Upgraded at build, so the image has the release's fixes without a pin per package.
RUN export DEBIAN_FRONTEND=noninteractive \
  && apt-get update \
  && apt-get -y upgrade \
  && apt-get -y install --no-install-recommends \
    apt-utils \
    build-essential \
    ca-certificates \
    curl \
    debhelper \
    gnupg \
    gpgv \
    lintian \
    xz-utils \
  && rm -rf /var/lib/apt/lists/*
# Go from go.dev at mise.lock's pin, not Debian's.
RUN --mount=type=bind,source=mise.toml,target=/mnt/mise.toml \
  --mount=type=bind,source=mise.lock,target=/mnt/mise.lock \
  --mount=type=bind,source=images/install-go,target=/mnt/install-go \
  bash /mnt/install-go /mnt/mise.toml /mnt/mise.lock /usr/local
# The image's Go alone builds: it fetches no other toolchain.
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local
