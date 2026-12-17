# Ubuntu's tools for building and inspecting what autark8s ships for Ubuntu: the deb build tools, apt's archive
# tools and Go.
# Built and run by images/ubuntu-build-tools/run.

# The release built when none is named.
ARG RELEASE=resolute
# A base for each release packaging/distributions.yaml lists; Renovate moves its digest.
FROM public.ecr.aws/ubuntu/ubuntu:resolute@sha256:b9cc851925f944293bc482b65ac026c8aac7cb8deec319604f62bf1d4728a43f AS release-resolute
# Go at mise.toml's version, not Ubuntu's; Renovate moves both.
FROM docker.io/library/golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS go

FROM release-${RELEASE}
ARG RELEASE
RUN . /etc/os-release && [ "${VERSION_CODENAME}" = "${RELEASE}" ]
# Upgraded at build, so the image has the release's fixes without a pin per package. The base has dpkg leave
# documentation out; here a package is installed whole, as on a workstation. Pebble, Canonical's service manager
# outside dpkg, is not used here.
RUN rm -r /etc/dpkg/dpkg.cfg.d/excludes /usr/bin/pebble /var/lib/pebble \
  && export DEBIAN_FRONTEND=noninteractive \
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
