# Ubuntu's tools for building and inspecting what autark8s ships for Ubuntu: the deb build tools, apt's archive
# tools and Go.
# Built and run by images/ubuntu-build-tools/run.

# The release built when none is named.
ARG RELEASE=resolute
# A base for each release packaging/distributions.yaml lists; Renovate moves its digest.
FROM public.ecr.aws/ubuntu/ubuntu:resolute@sha256:7087815535cf58d44cf9cfd89b7d24d51ed4b0e267216bae24cccef765598e96 AS release-resolute

# Go at mise.lock's pin, not Ubuntu's; CI=1 skips mise.toml's postinstall hook.
FROM ghcr.io/jdx/mise:2026.12.14-debian@sha256:a323a0b3e5dd11d9ac5c7002277136b5f84eed26718e726b51be2c3409cac8e7 AS go
WORKDIR /src
RUN --mount=type=bind,source=mise.toml,target=/src/mise.toml \
  --mount=type=bind,source=mise.lock,target=/src/mise.lock \
  --mount=type=bind,source=autark8s-tools/mise.toml,target=/src/autark8s-tools/mise.toml \
  mise trust && CI=1 mise install --locked go && mv "$(mise where go)" /usr/local/go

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
    ca-certificates \
    curl \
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
