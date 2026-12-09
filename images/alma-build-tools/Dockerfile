# syntax=docker/dockerfile:1.29
# AlmaLinux's tools for building and inspecting what autark8s ships for AlmaLinux:
# the SELinux policy's tools, selinux-policy-devel and the RPM build tools.
# Built and run by images/alma-build-tools/run.

# The release the image builds for; Renovate moves the tag and the digest.
ARG BASE=quay.io/almalinuxorg/almalinux:10.3@sha256:498b0b31dab82c3be22ac50efb8bf865adce85576495da20de8cedc48b29eec6

FROM ${BASE}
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
