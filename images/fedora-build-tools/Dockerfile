# Fedora's tools for building and inspecting what autark8s ships for Fedora:
# the SELinux policy's tools, selinux-policy-devel, the RPM build tools and Go.
# Built and run by images/fedora-build-tools/run.

# The release built when none is named.
ARG RELEASE=45
# A base for each release packaging/distributions.yaml lists; Renovate moves its tag and its digest.
# Fedora's own registry keeps a digest after the tag moves on; quay.io drops it within a day.
FROM registry.fedoraproject.org/fedora:45@sha256:16145613663a5e031a1c63d18496399a5a3479833d306c039d8f8c337cae66e3 AS release-45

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
# Go from go.dev at mise.lock's pin, not Fedora's.
RUN --mount=type=bind,source=mise.toml,target=/mnt/mise.toml \
  --mount=type=bind,source=mise.lock,target=/mnt/mise.lock \
  --mount=type=bind,source=images/install-go,target=/mnt/install-go \
  bash /mnt/install-go /mnt/mise.toml /mnt/mise.lock /usr/local
# The image's Go alone builds: it fetches no other toolchain.
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local
