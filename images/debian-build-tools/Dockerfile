# syntax=docker/dockerfile:1.29
# Debian's tools for building and inspecting what autark8s ships for Debian: the deb build tools, apt's archive
# tools and Go.
# Built and run by images/debian-build-tools/run.

# The release built when none is named.
ARG RELEASE=trixie
# A base for each release packaging/distributions.yaml lists; Renovate moves its digest.
FROM docker.io/library/debian:trixie@sha256:3cda3ca472ce45507a5109c6a3907093e24d9ae67d55954c9a07a45665dafba2 AS release-trixie
# Go at mise.toml's version, not Debian's; Renovate moves both.
FROM docker.io/library/golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS go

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
    debhelper \
    gnupg \
    gpgv \
    lintian \
    xz-utils \
  && rm -rf /var/lib/apt/lists/*
# Not COPY: podman reads the whole tree again at every build to find that in its cache.
RUN --mount=type=bind,from=go,source=/usr/local/go,target=/mnt/go cp -a /mnt/go /usr/local/go
# The image's Go alone builds: it fetches no other toolchain.
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local
