# syntax=docker/dockerfile:1.29
# Fedora's tools for building and inspecting what autark8s ships for Fedora:
# the SELinux policy's tools, selinux-policy-devel and the RPM build tools.
# Built and run by images/fedora-build-tools/run.

# The release the image builds for; Renovate moves the tag and the digest.
# Fedora's own registry keeps a digest after the tag moves on; quay.io drops it within a day.
ARG BASE=registry.fedoraproject.org/fedora:46@sha256:04cbd8d3411463ee8ee8f394393b4790f9d9004efb86b2eca7f4335b378a608b

FROM ${BASE}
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
