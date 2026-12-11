%global selinuxtype targeted
%global modulesdir %{_datadir}/selinux/packages/%{selinuxtype}
# smartctl's path in the distribution's file contexts; /usr/sbin is the same path there.
%global smartctl /usr/bin/smartctl

Name:           autark8s-selinux
Version:        0.1.2
Release:        1%{?dist}
Summary:        SELinux policy for the collectors autark8s runs on a host
License:        MPL-2.0
URL:            https://autark8s.org
VCS:            git:https://github.com/a-h-i/autark8s.git
BugURL:         https://github.com/a-h-i/autark8s/issues
Source0:        LICENSE
Source1:        autark8s.te
Source2:        autark8s.if
Source3:        autark8s_libvirt_exporter.te
Source4:        autark8s_libvirt_exporter.fc
Source5:        autark8s_libvirt_exporter_port.cil
Source6:        autark8s_smartctl_exporter.te
Source7:        autark8s_smartctl_exporter.fc
Source8:        autark8s_smartctl_exporter_port.cil
BuildArch:      noarch
BuildRequires:  bzip2
BuildRequires:  make
%{?selinux_requires}

%description
The base SELinux module for the collectors autark8s runs on a host: what every
collector does, and the template each collector's module is made with.

%package libvirt-exporter
Summary:        SELinux policy for the libvirt exporter on an autark8s host
Requires:       %{name} = %{version}-%{release}
%{?selinux_requires}

%description libvirt-exporter
The libvirt exporter's SELinux domain: it reads libvirt's state over its local
sockets, and binds its metrics port.

%package smartctl-exporter
Summary:        SELinux policy for the smartctl exporter on an autark8s host
Requires:       %{name} = %{version}-%{release}
%{?selinux_requires}
Requires(post): policycoreutils-python-utils
# %post labels smartctl, so the package that ships it is installed first.
Requires(post): smartmontools
Requires(postun): policycoreutils
Requires(postun): policycoreutils-python-utils

%description smartctl-exporter
The smartctl exporter's SELinux domain: it runs smartctl, and only smartctl, in
a domain that reads the drives' health, and binds its metrics port.

%prep
%setup -q -c -T
cp -p %{SOURCE0} %{SOURCE1} %{SOURCE2} %{SOURCE3} %{SOURCE4} %{SOURCE5} %{SOURCE6} %{SOURCE7} %{SOURCE8} .

%build
make -f %{_datadir}/selinux/devel/Makefile NAME=%{selinuxtype} \
  autark8s.pp autark8s_libvirt_exporter.pp autark8s_smartctl_exporter.pp
bzip2 -9 autark8s.pp autark8s_libvirt_exporter.pp autark8s_smartctl_exporter.pp

%install
install -d %{buildroot}%{modulesdir}
install -p -m 0644 *.pp.bz2 *.cil %{buildroot}%{modulesdir}/

%pre
%selinux_relabel_pre -s %{selinuxtype}

%post
%selinux_modules_install -s %{selinuxtype} %{modulesdir}/autark8s.pp.bz2

%preun
if [ $1 -eq 0 ]; then
    %selinux_relabel_pre -s %{selinuxtype}
fi

%postun
if [ $1 -eq 0 ]; then
    %selinux_modules_uninstall -s %{selinuxtype} autark8s
    %selinux_relabel_post -s %{selinuxtype}
fi

%posttrans
%selinux_relabel_post -s %{selinuxtype}

%pre libvirt-exporter
%selinux_relabel_pre -s %{selinuxtype}

%post libvirt-exporter
%selinux_modules_install -s %{selinuxtype} %{modulesdir}/autark8s_libvirt_exporter.pp.bz2 %{modulesdir}/autark8s_libvirt_exporter_port.cil

%preun libvirt-exporter
if [ $1 -eq 0 ]; then
    %selinux_relabel_pre -s %{selinuxtype}
fi

%postun libvirt-exporter
if [ $1 -eq 0 ]; then
    %selinux_modules_uninstall -s %{selinuxtype} autark8s_libvirt_exporter autark8s_libvirt_exporter_port
    %selinux_relabel_post -s %{selinuxtype}
fi

%posttrans libvirt-exporter
%selinux_relabel_post -s %{selinuxtype}

%pre smartctl-exporter
%selinux_relabel_pre -s %{selinuxtype}

%post smartctl-exporter
%selinux_modules_install -s %{selinuxtype} %{modulesdir}/autark8s_smartctl_exporter.pp.bz2 %{modulesdir}/autark8s_smartctl_exporter_port.cil
# The distribution's policy labels smartctl as a disk tool, which a module can't override.
semanage fcontext -S %{selinuxtype} -a -f f -t autark8s_smartctl_exec_t %{smartctl} 2>/dev/null || :
restorecon -i %{smartctl} /usr/sbin/smartctl || :

%preun smartctl-exporter
if [ $1 -eq 0 ]; then
    %selinux_relabel_pre -s %{selinuxtype}
fi

%postun smartctl-exporter
if [ $1 -eq 0 ]; then
    semanage fcontext -S %{selinuxtype} -d -f f %{smartctl} 2>/dev/null || :
    %selinux_modules_uninstall -s %{selinuxtype} autark8s_smartctl_exporter autark8s_smartctl_exporter_port
    restorecon -i %{smartctl} /usr/sbin/smartctl || :
    %selinux_relabel_post -s %{selinuxtype}
fi

%posttrans smartctl-exporter
%selinux_relabel_post -s %{selinuxtype}

%files
%license LICENSE
%{modulesdir}/autark8s.pp.bz2
%ghost %attr(0644,root,root) %verify(not md5 size mode mtime) %{_sharedstatedir}/selinux/%{selinuxtype}/active/modules/200/autark8s

%files libvirt-exporter
%{modulesdir}/autark8s_libvirt_exporter.pp.bz2
%{modulesdir}/autark8s_libvirt_exporter_port.cil
%ghost %attr(0644,root,root) %verify(not md5 size mode mtime) %{_sharedstatedir}/selinux/%{selinuxtype}/active/modules/200/autark8s_libvirt_exporter
%ghost %attr(0644,root,root) %verify(not md5 size mode mtime) %{_sharedstatedir}/selinux/%{selinuxtype}/active/modules/200/autark8s_libvirt_exporter_port

%files smartctl-exporter
%{modulesdir}/autark8s_smartctl_exporter.pp.bz2
%{modulesdir}/autark8s_smartctl_exporter_port.cil
%ghost %attr(0644,root,root) %verify(not md5 size mode mtime) %{_sharedstatedir}/selinux/%{selinuxtype}/active/modules/200/autark8s_smartctl_exporter
%ghost %attr(0644,root,root) %verify(not md5 size mode mtime) %{_sharedstatedir}/selinux/%{selinuxtype}/active/modules/200/autark8s_smartctl_exporter_port

%changelog
* Fri Dec 11 2026 autark8s maintainers <maintainers@autark8s.org> - 0.1.2-1
- The smartctl exporter's binary is /usr/bin/smartctl_exporter, from the
  autark8s-smartctl-exporter package.

* Thu Dec 10 2026 autark8s maintainers <maintainers@autark8s.org> - 0.1.1-3
- smartctl is labelled when it is installed in the same transaction as the
  smartctl exporter's policy.

* Thu Dec 10 2026 autark8s maintainers <maintainers@autark8s.org> - 0.1.1-2
- The packages name their source repository and their issue tracker.

* Wed Dec 09 2026 autark8s maintainers <maintainers@autark8s.org> - 0.1.1-1
- The smartctl exporter runs smartctl in its own domain, not the distribution's
  domain for disk tools.

* Tue Dec 08 2026 autark8s maintainers <maintainers@autark8s.org> - 0.1.0-1
- The base module, and the libvirt and smartctl exporters' modules.
