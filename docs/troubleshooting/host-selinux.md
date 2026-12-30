# A host service works in permissive and fails in enforcing

A service on a host runs, but doesn't do its job while SELinux enforces, and does with `setenforce 0`. The audit log often shows nothing: the policy's `dontaudit` rules hide many denials. Seen with `selinux-policy-targeted` 42.1.27 on AlmaLinux 10.3. See [host-selinux.md](../../design/security/host-selinux.md) for the policy packages and collector domains.

`ausearch`, `semodule`, `setenforce`, and `semanage` need root.

## Healthy

```sh
getenforce
ausearch -m AVC,USER_AVC -ts boot -i | grep denied
systemctl --failed
systemctl show -p MainPID --value prometheus-libvirt-exporter smartctl-exporter | xargs -r ps -o pid,label,comm -p
curl -s http://127.0.0.1:9177/metrics | grep '^libvirt_up'
```

- **The mode:** `Enforcing`.
- **The audit log:** no denial whose `scontext` or `tcontext` is one of the host's services. The libvirt exporter runs as `autark8s_libvirt_exporter_t`, the smartctl exporter as `autark8s_smartctl_exporter_t` and the smartctl it starts as `autark8s_smartctl_t`; the other services Ansible installs from outside AlmaLinux run as `unconfined_service_t`, atop as `initrc_t`; libvirt's daemons as `virtproxyd_t`, `virtqemud_t` and the like; a VM's QEMU as `svirt_t`.
- **The units:** none failed.
- **The libvirt exporter:** `libvirt_up 1`.

## Finding a hidden denial

These commands change the host. Undo each one when done.

Check that SELinux is the cause: a service that works with SELinux permissive and fails enforcing is denied something.

```sh
setenforce 0
# check the service again
setenforce 1
```

Show what `dontaudit` hides, reproduce, read the denials, then put the rules back:

```sh
semodule -DB
# restart or exercise the service
ausearch -m AVC -ts recent -i | grep denied  # recent covers the last 10 minutes
semodule -B
```

- **With `dontaudit` off,** a boot logs a few hundred denials of the base system: `noatsecure`, `siginh` and `rlimitinh` on every domain change, NetworkManager's dispatcher scripts, firewalld. They are normal. Look for the service's own domain and its peers.
- **`permissive=1` on a denial** while the host enforces means its domain is a permissive one: the access is logged and allowed (see below).

## The immediate fix

Make the one domain that is denied permissive, not the host. `setenforce 0`, or `SELINUX=permissive`, also turns off sVirt's separation between VMs and every other service's confinement.

These commands change the host. The domain is the type in the denial's `scontext`, such as `virtproxyd_t`. Making a shared daemon's domain permissive affects every client that talks to it, not only the failing service.

```sh
semanage permissive -a <domain>
semanage permissive -l
setenforce 1
```

- **The domain is under "Customized Permissive Types",** and the service works with the host enforcing. Its denials that `dontaudit` doesn't hide are still logged, with `permissive=1`.
- **It lasts across reboots.** Take it out when a policy that allows the access is installed: `semanage permissive -d <domain>`.
- **Prefer this to a module from `audit2allow`:** that turns a denial into an allow rule as it stands, often wider than needed, and it stays after the real fix arrives.

## Causes seen

- **The libvirt exporter can't reach libvirt:** `LibvirtExporterDown` fires, `libvirt_up` is `0`, and `journalctl -u prometheus-libvirt-exporter` says `failed to connect` `internal error: Cannot find start time for pid <pid>`. The unit stays active. The exporter connects to `/run/libvirt/libvirt-sock-ro`, which `virtproxyd` serves; virtproxyd reads the client's `/proc/<pid>/stat`, and the policy doesn't let `virtproxyd_t` search `/proc/<pid>` of an `unconfined_service_t` process. This happens only when `prometheus-libvirt-exporter` runs as `unconfined_service_t` instead of `autark8s_libvirt_exporter_t` (missing or disabled policy, or a mislabeled binary). Hidden by `dontaudit`; with it off: `denied { search } ... scontext=system_u:system_r:virtproxyd_t:s0 tcontext=system_u:system_r:unconfined_service_t:s0 tclass=dir`. Check its domain (`ps -eZ | grep libvirt-exporter`) and restore the policy and label with `autark8s host configure <host> --apply`. Use `semanage permissive -a virtproxyd_t` only as a temporary last-resort workaround.

## Likely causes

None of these has been seen on a running host; move one up to "Causes seen" when it is.

- **A confined service you add can't run smartctl:** smartctl is labelled `autark8s_smartctl_exec_t`, the smartctl exporter's own, not the distribution's `fsadm_exec_t` for disk tools. A confined domain that may run disk tools, but not every program, is denied `execute` on it: a monitoring agent's SMART plugin, an snmpd extension, a login mapped to a confined SELinux user. `ls -Z /usr/bin/smartctl` shows the label (`/usr/sbin/smartctl` is the same path on AlmaLinux 10); `semanage fcontext -l -C` lists the rule on `/usr/bin/smartctl`.
- **A policy update confines one of libvirt's daemons:** AlmaLinux 10's policy ships some of libvirt's modular daemons as permissive domains, so what they are denied is logged and allowed. `semanage permissive -l` lists them under "Builtin Permissive Types"; with 42.1.27 they are `virtqemud_t`, `virtstoraged_t` and `virtsecretd_t`. Today `virtqemud_t` is denied reading `/proc/<pid>/stat` of `unconfined_service_t` clients, such as `libvirt-guests`, with `permissive=1`. An update that drops a daemon from that list turns such a denial into a failure: VMs not started or stopped with the host, or the exporter down. `ausearch -m AVC -ts boot -i | grep 'permissive=1'` shows what would break.
