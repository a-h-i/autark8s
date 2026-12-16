# The release binary upstream publishes, repackaged: a static Go binary, shipped as upstream built it.
%global debug_package %{nil}
%global __strip /bin/true
%global _build_id_links none
%global upstream prometheus-libvirt-exporter
# upstream's release tag, and the sha256 of its linux-amd64 tarball; Version is the tag without its v.
%global tag v2.7.0
%global tarball_sha256 5541d2f142dfe782a101a7d24948e9e39c8cff1275fb9e125b794fef0fc0a627

Name:           autark8s-libvirt-exporter
Version:        %{lua: print((rpm.expand("%{tag}"):gsub("^v", "")))}
Release:        1%{?dist}
Summary:        Prometheus exporter for libvirt, as its upstream builds it
License:        MIT
URL:            https://github.com/inovex/prometheus-libvirt-exporter
VCS:            git:https://github.com/a-h-i/autark8s.git
BugURL:         https://github.com/a-h-i/autark8s/issues
Source0:        %{url}/releases/download/%{tag}/%{upstream}-%{version}.linux-amd64.tar.gz
ExclusiveArch:  x86_64
# Upstream's own RPM owns the same binary. 2.7.0 is the last version the host collection installed.
Obsoletes:      %{upstream} < 2.7.1

%description
The libvirt exporter for Prometheus, as its upstream releases it: VM
state, per-VM disk and network, and storage pools. The binary only;
autark8s's host collection writes and runs its unit.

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
* Fri Dec 11 2026 autark8s maintainers <maintainers@autark8s.org> - 2.7.0-1
- Upstream's 2.7.0.
