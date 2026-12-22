# AlmaLinux's tools for building and inspecting what autark8s ships for AlmaLinux:
# the SELinux policy's tools, selinux-policy-devel, the RPM build tools and Go.
# Built and run by images/alma-build-tools/run.

# The release built when none is named.
ARG RELEASE=10
# A base for each release packaging/distributions.yaml lists; Renovate moves its tag and its digest.
FROM quay.io/almalinuxorg/almalinux:10.3@sha256:498b0b31dab82c3be22ac50efb8bf865adce85576495da20de8cedc48b29eec6 AS release-10

# Go at mise.lock's pin, not AlmaLinux's; CI=1 skips mise.toml's postinstall hook.
FROM ghcr.io/jdx/mise:2026.12.15-debian@sha256:e6f6997b8df5a28acc2038182023fe3c8e4f2662adca6364273dad9686f69690 AS go
WORKDIR /src
RUN --mount=type=bind,source=mise.toml,target=/src/mise.toml \
  --mount=type=bind,source=mise.lock,target=/src/mise.lock \
  --mount=type=bind,source=autark8s-tools/mise.toml,target=/src/autark8s-tools/mise.toml \
  mise trust && CI=1 mise install --locked go && mv "$(mise where go)" /usr/local/go

FROM release-${RELEASE}
ARG RELEASE
RUN . /etc/os-release && [ "${VERSION_ID%%.*}" = "${RELEASE}" ]
# EPEL: rpmlint, as on the hosts.
# Upgraded at build, so the image has the release's errata without a pin per package.
RUN dnf -y install epel-release \
  && dnf -y upgrade --refresh \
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
