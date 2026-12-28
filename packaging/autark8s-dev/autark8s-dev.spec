# Go's linker writes no debugging information here, so there is none to split off.
%global debug_package %{nil}
# Each vendored module is a bundled(golang(...)) the package provides, written as Fedora's go-rpm-macros writes them.
%global _local_file_attrs vendored
%global __vendored_path /modules[.]txt$
%define __vendored_provides() %{lua:
    for line in io.lines(arg[1]) do
        local module, version = line:match("^# (%S+) v(%S+)$")
        if module then
            local commit = version:match("%-%d+%-(%x%x%x%x%x%x%x)%x+$")
            print(string.format("bundled(golang(%s)) = %s\\n", module, commit or (version:gsub("-", "_"))))
        end
    end
}

Name:           autark8s-dev
Version:        0.2.3
Release:        1%{?dist}
Summary:        Runs an autark8s project on a workstation, with local VMs as its hosts
# The package's own code is MPL-2.0; the rest is what its modules, vendored, and Go's library are under.
License:        MPL-2.0 AND Apache-2.0 AND BSD-3-Clause AND BSD-2-Clause AND MIT AND blessing
URL:            https://autark8s.org
VCS:            git:https://github.com/a-h-i/autark8s.git
BugURL:         https://github.com/a-h-i/autark8s/issues
# Written by packaging/autark8s-dev/sources: dev-platform/ of the repository, its modules vendored.
Source0:        %{name}.tar
Source1:        LICENSE
Source2:        sysusers.conf
Source3:        system.preset
Source4:        user.preset
ExclusiveArch:  x86_64
# Go comes from the build image, at the version the repository pins.
BuildRequires:  systemd-rpm-macros
# Namespaces: the network of each, and the containers of its services.
Requires:       podman
Requires:       passt
Requires:       nftables
Requires:       iproute
Requires:       util-linux
# Servers.
Requires:       qemu-kvm
Requires:       qemu-img
Requires:       edk2-ovmf
# The network daemon: its links, the names under a namespace's suffix, and the trust store.
Requires:       systemd
Requires:       systemd-udev
Requires:       systemd-resolved
Requires:       ca-certificates
# Removing the package has the network daemon take its roots out of the trust store.
Requires(preun): ca-certificates
# Tab completion in bash.
Recommends:     bash-completion

%description
The autark8s dev platform: namespaces with their networks and services, and
servers as local VMs, for running an autark8s project on one workstation.
It holds the command autark8s-dev, the engine each user runs, and the network
daemon, the one part that runs as root. Members of the group autark8s-dev,
which the package makes, may use the network daemon.

%prep
%autosetup -n %{name}
cp -p %{SOURCE1} .

%build
CGO_ENABLED=0 GOPROXY=off GOCACHE=$PWD/.cache go build -mod=vendor -buildmode=pie -trimpath -ldflags '-s -w -X main.version=%{version}-%{release}' -o bin/ ./cmd/...
# The shells' completion, as the built command writes it.
mkdir completions
bin/%{name} completion bash > completions/%{name}
bin/%{name} completion zsh > completions/_%{name}
bin/%{name} completion fish > completions/%{name}.fish

%install
install -D -p -m 0755 -t %{buildroot}%{_bindir} bin/*
install -D -p -m 0644 -t %{buildroot}%{_unitdir} systemd/autark8s-dev-netd.*
install -D -p -m 0644 -t %{buildroot}%{_userunitdir} systemd/autark8s-dev-engined.*
install -D -p -m 0644 %{SOURCE2} %{buildroot}%{_sysusersdir}/%{name}.conf
install -D -p -m 0644 %{SOURCE3} %{buildroot}%{_presetdir}/80-%{name}.preset
install -D -p -m 0644 %{SOURCE4} %{buildroot}%{_userpresetdir}/80-%{name}.preset
install -D -p -m 0644 -t %{buildroot}%{_datadir}/%{name} server.schema.json
install -D -p -m 0644 completions/%{name} %{buildroot}%{_datadir}/bash-completion/completions/%{name}
install -D -p -m 0644 completions/_%{name} %{buildroot}%{_datadir}/zsh/site-functions/_%{name}
install -D -p -m 0644 completions/%{name}.fish %{buildroot}%{_datadir}/fish/vendor_completions.d/%{name}.fish
install -d %{buildroot}/run/%{name}
(cd vendor && find . -type f \( -name 'LICENSE*' -o -name 'PATENTS*' \) ! -name LICENSE-LOGO -exec install -D -p -m 0644 {} ../licenses/{} \;)

%post
%systemd_post autark8s-dev-netd.socket
%systemd_user_post autark8s-dev-engined.socket
# The sockets listen from the install on, the engine's in the sessions that run too, unless the administrator's preset turned them off.
if [ $1 -eq 1 ] && [ -d /run/systemd/system ]; then
    # AlmaLinux's rpm makes the socket's group only after this scriptlet.
    systemd-sysusers %{name}.conf || :
    if systemctl is-enabled --quiet autark8s-dev-netd.socket; then
        systemctl daemon-reload && systemctl start autark8s-dev-netd.socket || :
    fi
    if systemctl --global is-enabled --quiet autark8s-dev-engined.socket; then
        for user in $(systemctl list-units 'user@*' --state=running --legend=no | sed -n -r 's/.*user@([0-9]+).service.*/\1/p'); do
            (
                # A reload has a timeout of its own, 3 minutes, so timeout ends it.
                export SYSTEMD_BUS_TIMEOUT=15s
                timeout 15s systemctl --user -M "$user@" daemon-reload && systemctl --user -M "$user@" start autark8s-dev-engined.socket
            ) &
        done
        wait
    fi
fi
:

%preun
%systemd_user_preun autark8s-dev-engined.socket autark8s-dev-engined.service
%systemd_preun autark8s-dev-netd.socket autark8s-dev-netd.service
if [ $1 -eq 0 ]; then
    %{_bindir}/autark8s-dev-netd --remove-roots \
        || echo "autark8s-dev: a root stays in the system trust store: remove /etc/pki/ca-trust/source/anchors/autark8s-dev-uid-*.pem, then run update-ca-trust" >&2
fi
:

%postun
# The services, not their sockets: what a client asks meanwhile waits on the socket for the new version.
%systemd_postun_with_restart autark8s-dev-netd.service
%systemd_user_postun_with_restart autark8s-dev-engined.service

%files
%license LICENSE licenses vendor/modules.txt
%doc README.md
%{_bindir}/autark8s-dev
%{_bindir}/autark8s-dev-engined
%{_bindir}/autark8s-dev-netd
%{_unitdir}/autark8s-dev-netd.service
%{_unitdir}/autark8s-dev-netd.socket
%{_userunitdir}/autark8s-dev-engined.service
%{_userunitdir}/autark8s-dev-engined.socket
%{_sysusersdir}/%{name}.conf
%{_datadir}/%{name}/
%{_datadir}/bash-completion/completions/%{name}
%{_datadir}/zsh/site-functions/_%{name}
%{_datadir}/fish/vendor_completions.d/%{name}.fish
%{_presetdir}/80-%{name}.preset
%{_userpresetdir}/80-%{name}.preset
%ghost %dir /run/%{name}

%changelog
* Sat Dec 19 2026 autark8s maintainers <maintainers@autark8s.org> - 0.2.3-1
- A namespace's key may transfer its zones, so a DNS client lists a zone's records with it.
- A namespace made by an older version takes transfers after autark8s-dev namespace up.

* Fri Dec 18 2026 autark8s maintainers <maintainers@autark8s.org> - 0.2.2-1
- Built for AlmaLinux 10 too.
- server create refuses a drive the workstation's QEMU cannot make, saying which it makes; server start refuses a server with one.
- The engine runs QEMU from /usr/libexec/qemu-kvm where qemu-system-x86_64 is not installed.
- A namespace filters by reverse path loosely, whatever the workstation's default, so the workstation reaches a server on a vSwitch.

* Fri Dec 18 2026 autark8s maintainers <maintainers@autark8s.org> - 0.2.1-1
- The network daemon makes a namespace's link where the machine-wide reverse-path filter is loose, and leaves it so.
- Built for Ubuntu 26.04, resolute, too.

* Thu Dec 17 2026 autark8s maintainers <maintainers@autark8s.org> - 0.2.0-1
- server create takes a server's hardware from a description file; the hardware flags are gone.
- server create and server start say, in a remote session, that a logout stops the servers.

* Wed Dec 16 2026 autark8s maintainers <maintainers@autark8s.org> - 0.1.0-1
- The dev platform's first package.
