# syntax=docker/dockerfile:1.29
# Fedora's tools for building and inspecting what autark8s ships for Fedora:
# the SELinux policy's tools, selinux-policy-devel, the RPM build tools and Go.
# Built and run by images/fedora-build-tools/run.

# The release built when none is named.
ARG RELEASE=45
# A base for each release packaging/distributions.yaml lists; Renovate moves its tag and its digest.
# Fedora's own registry keeps a digest after the tag moves on; quay.io drops it within a day.
FROM registry.fedoraproject.org/fedora:45@sha256:0005c3654f184a2d37d45c1e9d9ab9e036b810af02b02d689aef0949bcf73b4a AS release-45
# Go at mise.toml's version, not Fedora's; Renovate moves both.
FROM docker.io/library/golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS go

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
COPY --from=go /usr/local/go /usr/local/go
# The image's Go alone builds: it fetches no other toolchain.
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local
