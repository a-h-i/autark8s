Name:           autark8s-host
Version:        0.4.0
Release:        1%{?dist}
Summary:        Every package an autark8s host needs
License:        MPL-2.0
URL:            https://autark8s.org
VCS:            git:https://github.com/a-h-i/autark8s.git
BugURL:         https://github.com/a-h-i/autark8s/issues
BuildArch:      noarch
# The requirements carry no versions.
# The list only grows: a requirement is never removed or renamed. Hosts on every earlier release
# install the newest autark8s-host, and their roles use what it required when they were written.
# The same holds for the packages it requires that this repository builds: a new version of one
# must still work with the roles of every release: it doesn't obsolete a package, move a file or
# drop a unit that a released role uses.
# A change to the list is a new Version: publishing skips a file name the repository has.
# Time, the firewall, and what Ansible's libvirt modules import.
Requires:       chrony
Requires:       nftables
Requires:       python3-libvirt
Requires:       python3-lxml
# Storage.
Requires:       mdadm
Requires:       cryptsetup
Requires:       gdisk
Requires:       lvm2
# VMs.
Requires:       qemu-kvm
Requires:       libvirt-daemon-kvm
Requires:       libvirt-client
# An install over the host jumps into the installer with kexec.
Requires:       kexec-tools
# The API proxy, and the tools that label its SELinux ports.
Requires:       haproxy
Requires:       policycoreutils-python-utils
# The SMART exporter runs smartctl.
Requires:       smartmontools
Requires:       tar
# The collectors, and their SELinux policy.
Requires:       autark8s-selinux-libvirt-exporter
Requires:       autark8s-selinux-smartctl-exporter
Requires:       autark8s-libvirt-exporter
Requires:       autark8s-smartctl-exporter
# Diagnosis, live: the whole host, I/O per process, and the VMs.
Requires:       btop
Requires:       iotop-c
Requires:       virt-top
# Diagnosis, history: every process's use, every minute.
Requires:       atop
# Diagnosis: per-device I/O, per-core and per-process counters (iostat, mpstat, pidstat), and sar.
Requires:       sysstat
# Diagnosis: the drives, the network, and everyday tools.
Requires:       nvme-cli
Requires:       tcpdump
Requires:       mtr
Requires:       bind-utils
Requires:       iperf3
Requires:       lsof
Requires:       strace
Requires:       ncdu
Requires:       tmux

%description
Installs every package an autark8s host needs, and holds no file of its own.
On AlmaLinux some of them come from EPEL.

%files

%changelog
* Thu Dec 17 2026 autark8s maintainers <maintainers@autark8s.org> - 0.4.0-1
- sysstat, for iostat, mpstat, pidstat and sar.

* Sat Dec 12 2026 autark8s maintainers <maintainers@autark8s.org> - 0.3.0-1
- kexec-tools, for an install over the host.

* Fri Dec 11 2026 autark8s maintainers <maintainers@autark8s.org> - 0.2.0-1
- The libvirt and smartctl exporters, from the autark8s repository.

* Thu Dec 10 2026 autark8s maintainers <maintainers@autark8s.org> - 0.1.0-1
- The packages the host collection's roles use.
