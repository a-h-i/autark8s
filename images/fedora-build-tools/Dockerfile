# Fedora's tools for building and inspecting what autark8s ships for Fedora:
# the SELinux policy's tools, selinux-policy-devel, the RPM build tools and Go.
# Built and run by images/fedora-build-tools/run.

# The release built when none is named.
ARG RELEASE=45
# A base for each release packaging/distributions.yaml lists; Renovate moves its tag and its digest.
# Fedora's own registry keeps a digest after the tag moves on; quay.io drops it within a day.
FROM registry.fedoraproject.org/fedora:45@sha256:fb43adac0dba253d719715aa2fe34f7067c2cc90e6d259066f48a50849f28d6f AS release-45

# Go at mise.lock's pin, not Fedora's; CI=1 skips mise.toml's postinstall hook.
FROM ghcr.io/jdx/mise:2026.12.14-debian@sha256:a323a0b3e5dd11d9ac5c7002277136b5f84eed26718e726b51be2c3409cac8e7 AS go
WORKDIR /src
RUN --mount=type=bind,source=mise.toml,target=/src/mise.toml \
  --mount=type=bind,source=mise.lock,target=/src/mise.lock \
  --mount=type=bind,source=autark8s-tools/mise.toml,target=/src/autark8s-tools/mise.toml \
  mise trust && CI=1 mise install --locked go && mv "$(mise where go)" /usr/local/go

FROM release-${RELEASE}
ARG RELEASE
RUN . /etc/os-release && [ "${VERSION_ID%%.*}" = "${RELEASE}" ]
# Upgraded at build, so the image has the release's errata without a pin per package.
RUN dnf -y upgrade --refresh \
  && dnf -y install \
    createrepo_c \
    gnupg2 \
    libselinux-utils \
    make \
    policycoreutils-python-utils \
    rpm-build \
    rpm-sign \
    rpmlint \
    selinux-policy-devel \
    selinux-policy-targeted \
    setools-console \
    setools-console-analyses \
    systemd-devel \
  && dnf clean all
# The policy store, readable by the caller the tools run as, so `make diff` can copy it.
RUN chmod -R a+rX /var/lib/selinux
# Not COPY: podman reads the whole tree again at every build to find that in its cache.
RUN --mount=type=bind,from=go,source=/usr/local/go,target=/mnt/go cp -a /mnt/go /usr/local/go
# The image's Go alone builds: it fetches no other toolchain.
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local
