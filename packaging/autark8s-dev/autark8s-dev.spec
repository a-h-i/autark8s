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
Version:        0.3.3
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
# The links that are there get what a new link gets. The restart first leaves no daemon of another version running.
if [ -d /run/systemd/system ]; then
    systemctl daemon-reload && systemctl try-restart autark8s-dev-netd.service || :
    %{_bindir}/autark8s-dev-netd --repair-links \
        || echo "autark8s-dev: a namespace's names may not resolve: once systemd-resolved runs, run /usr/bin/autark8s-dev-netd --repair-links as root" >&2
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
* Fri Jan 01 2027 autark8s maintainers <maintainers@autark8s.org> - 0.3.3-1
- Nothing to do on upgrade: no command you have now needs a change.
- Fixed:
  - names of a namespace resolve on a workstation whose systemd-resolved has DNSOverTLS=yes or DNSSEC=yes. Only the namespace's link turns them off; the workstation's other links keep your settings. The upgrade turns them off on the links that are there too.
  - a removal of a record, zone, repository, Git key, bucket, user or service named .. fails, and no longer removes the whole namespace. The fix is in the autark8s-dev command, not the engine: an older copy of the command still removes it.
  - a user removed while the OIDC service stops can no longer sign in, and service start no longer fails then.
  - a Git key or repository removed while the Git service restarts is dropped from it.
- Changed: in the API, a record removal or a vSwitch detach of something absent answers Autark8s-Removed: false.

* Wed Dec 30 2026 autark8s maintainers <maintainers@autark8s.org> - 0.3.2-1
- Nothing to do on upgrade. A server or service that already runs takes the first fix below at its next start; for a running service, that is a service stop and a service start.
- Fixed: a server or service that failed says why in more places:
  - server logs of a failed server, service logs, and the journalctl command that a failed start names also show a line whose unit the journal lost, often the last one, which says why.
  - server logs shows the journal of a server that failed also once it reads as stopped, as after server stop or a reboot. After a reboot, that needs a journal kept on disk; AlmaLinux keeps it in memory unless you change that.
- Changed: in the journal and in service logs, the lines of a server or service are labelled with its unit's name instead of a program's, such as podman. Check a script that looks for the old label.

* Wed Dec 30 2026 autark8s maintainers <maintainers@autark8s.org> - 0.3.1-1
- Nothing to do on upgrade: no command you have now needs a change.
- New: server ssh <name-or-id> logs in to a running server as root with your own ssh, so you copy no address. What follows -- runs on the server, and the command exits with its status. Tab completes the server's name. The first login trusts the server's key; after that, another key is refused unless your own known_hosts holds it.
- Fixed:
  - server logs no longer shows a guest's colour codes as text, such as [0;32m. Half of a code that the guest's kernel cut in two can still show.
  - service logs takes -n for --namespace, as other commands do.

* Tue Dec 29 2026 autark8s maintainers <maintainers@autark8s.org> - 0.3.0-1
- Changed: read this before you upgrade, and check your scripts:
  - At a terminal, namespace rm, server rm, service rm, repo rm and zone rm now say what is lost and ask. A script started from a terminal is asked too, also with --json. Give these five --yes to skip the question; any answer but y or yes removes nothing and exits 1.
  - server create now waits up to 4 minutes for SSH, prints more, and exits 1 when SSH does not answer, though the server stays. In a script, or for an image without SSH, give --no-wait or --json.
  - server create, server start and server reset now exit 1 with QEMU's own words when QEMU ends as it starts. Before, they could answer success for a server that never ran.
  - server rm and namespace rm cut the power at once and no longer let a guest shut down. Run server stop first if the guest must finish something elsewhere.
  - server create refuses an image that is empty, text or a damaged qcow2. Give an unpacked qcow2 or raw disk image.
  - A command without --namespace now takes AUTARK8S_DEV_NAMESPACE, or the only namespace there is, where it was refused with exit 2. A removal never picks its namespace itself.
- New: order a server:
  - server create needs only --image. The server gets 8 GiB of memory, a 64 GiB SSD, a free address and the public keys in ~/.ssh.
  - --image takes an HTTPS URL too, and --image-checksum pins it. Downloads stay in ~/.cache/autark8s-dev/images until you delete them.
  - server offers lists sample servers, and server create --offer orders one.
  - namespace create chooses a free /28 when --gateway is left out.
- New: work with what runs:
  - status shows a namespace's servers and services, how to log in, and what to run next.
  - server logs and service logs show the last 100 lines, and follow with -f. For a running server, server logs without -f also says how to log in. Each start of a server adds a line to its console log.
  - A server's or a vSwitch's name works in place of its ID. To remove by name, name the namespace with -n, the new short form of --namespace.
  - record add, ls and rm manage a namespace's IPv4 addresses in DNS.
  - service env s3 prints a shell's settings for S3, the secret key included.
  - Each command has its own --help, a mistyped one is named, and --version prints the version.
  - Tab completes commands, flags and names in bash, zsh and fish. Open a new shell; bash needs the package bash-completion.
- Fixed:
  - A failed start, as when a certificate cannot be renewed, leaves a running service running, and stops one that did not come up.
  - namespace up warns of each service whose start failed, and names the command that tries again.
  - server stop gives the guest its full 30 seconds to shut down, also after a wait for other requests.
  - A request that fails halfway says what it made and how to finish it.
  - A removal that finds nothing says so on standard error, and still exits 0.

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
