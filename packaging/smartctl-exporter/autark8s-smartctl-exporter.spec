# The release binary upstream publishes, repackaged: a static Go binary, shipped as upstream built it.
%global debug_package %{nil}
%global __strip /bin/true
%global _build_id_links none
%global upstream smartctl_exporter
# upstream's release tag, and the sha256 of its linux-amd64 tarball; Version is the tag without its v.
%global tag v0.15.0
%global tarball_sha256 32ff269f2ca5708e2aa8209c715192efcc32f87bd575cae50a76d391a484976e

Name:           autark8s-smartctl-exporter
Version:        %{lua: print((rpm.expand("%{tag}"):gsub("^v", "")))}
Release:        1%{?dist}
Summary:        Prometheus exporter for drives' SMART health, as its upstream builds it
License:        Apache-2.0
URL:            https://github.com/prometheus-community/smartctl_exporter
VCS:            git:https://github.com/a-h-i/autark8s.git
BugURL:         https://github.com/a-h-i/autark8s/issues
Source0:        %{url}/releases/download/%{tag}/%{upstream}-%{version}.linux-amd64.tar.gz
ExclusiveArch:  x86_64
# It runs smartctl.
Requires:       smartmontools
# The policy labels /usr/bin/smartctl_exporter from 0.1.2 on: an older one is upgraded with it.
Conflicts:      autark8s-selinux-smartctl-exporter < 0.1.2

%description
The smartctl exporter for Prometheus, as its upstream releases it:
each drive's SMART and NVMe health, read with smartctl. The binary
only; autark8s's host collection writes and runs its unit.

%prep
echo '%{tarball_sha256}  %{SOURCE0}' | sha256sum --check --strict
%setup -q -n %{upstream}-%{version}.linux-amd64

%build

%install
install -D -p -m 0755 %{upstream} %{buildroot}%{_bindir}/%{upstream}

%files
%license LICENSE
%{_bindir}/%{upstream}

%changelog
* Fri Dec 11 2026 autark8s maintainers <maintainers@autark8s.org> - 0.15.0-1
- Upstream's 0.15.0.
