# Hetzner

What Hetzner's dedicated servers, installimage, vSwitch, Robot API and Object Storage do, as far as this repo depends on them. Gathered on 2026-10-25 unless a section says otherwise.

## Dedicated servers

Checked on 2026-11-04.

- **Traffic:** every root server has a 1 Gbit/s uplink with unlimited traffic. A 10 Gbit/s uplink includes 20 TB a month, then €1 per TB. V: https://docs.hetzner.com/robot/general/traffic/
- **Price changes:** prices rose on 1 April 2026, for new orders and existing products. V: https://www.hetzner.com/pressroom/statement-price-adjustment/

## Secure Boot

- **Secure Boot:** Hetzner says "You can enable it, but we do not support it", and enabling it disables the rescue system and installimage. V: https://docs.hetzner.com/robot/dedicated-server/operating-systems/uefi/

## OS install

- **installimage images:** AlmaLinux 8/9/10, Rocky, CentOS Stream, Debian, Ubuntu, Arch and openSUSE. **No Fedora.** V: https://docs.hetzner.com/robot/dedicated-server/operating-systems/standard-images/
  - The VNC installer only offers Fedora 39, which is end-of-life. V: https://docs.hetzner.com/robot/dedicated-server/operating-systems/vnc-install/
- **LUKS:** installimage supports it via `CRYPTPASSWORD` plus `crypt` on PART lines. The ESP can't be encrypted. V: https://github.com/hetzneronline/installimage (functions.sh `encrypt_partitions()`)
- **ESP:** on a server that boots UEFI, installimage refuses a config without exactly one `PART /boot/efi esp`: "ESP missing or multiple ESP found". On a BIOS server an ESP only warns. Hetzner's own defaults use 256M. V (code): same repo, functions.sh `validate_vars()`
  - Hetzner's community tutorial shows dropbear remote unlock (on Ubuntu). V: https://community.hetzner.com/tutorials/install-ubuntu-2404-with-full-disk-encryption
  - Each `crypt` partition gets a `crypttab` line `luks-<uuid> UUID=<uuid> none luks`, with no `nofail`, and is formatted with `--iter-time 6000`. V (code): https://github.com/hetzneronline/installimage (functions.sh `encrypt_partitions()`)
  - For AlmaLinux, installimage adds only `lvm mdraid` to dracut, and its kernel command line has `rd.auto=1`. V (code): same repo, almalinux.sh
- **LVM:** a volume group needs at least one `LV` line: "There are volume groups defined, but no logical volumes are defined". A second group with no LVs is still created. V (code): same repo, functions.sh
- **Post-install script:** installimage runs `/root/post-install` from the rescue system, if it's executable, in a chroot of the new system, after the bootloader. It needs no option; `-x <file>` names another file.
  - Its output goes to `/root/postinstall_debug.txt` on the rescue system, not to installimage's own output or `debug.txt`, and installimage removes that file when it starts. V: seen on a host
  - The AlmaLinux image's first boot runs `selinux-autorelabel.service` and reboots by itself, so an encrypted root is unlocked twice. V: seen on a host
  - A completed installimage sets the rescue system's hostname to the config's `HOSTNAME`. V: seen on a host
  - A drive's device name can differ at each boot: one host's system drive was `nvme1n1` after one install and `nvme0n1` after the next. V: seen on a host
  - installimage leaves its config, with the `CRYPTPASSWORD` line, as `/installimage.conf` on the installed system, and its log as `/installimage.debug`. Whether that log holds the passphrase was not checked; on one host it had no `CRYPTPASSWORD` line. V (code): same repo, functions.sh `execute_postinstall_script()`, get_options.sh, config.sh `postinstall_debugoutput()`
- **Network:** for AlmaLinux it writes a NetworkManager profile for the predicted interface name: the main IPv4 address as a /32 with an on-link default route, and IPv6. V (code): same repo, network_config.functions.sh `gen_nmconnection_profile()`
- **Remote unlock on AlmaLinux 10:** EPEL 10 has `dracut-sshd` 0.7.1, which puts OpenSSH's sshd, the system's host keys and `/root/.ssh/authorized_keys` into the initramfs. It has `dropbear`, but no dracut module for it. V: https://dl.fedoraproject.org/pub/epel/10/Everything/x86_64/Packages/d/, https://github.com/gsauthof/dracut-sshd
  - Unlocking: `systemd-tty-ask-password-agent` over SSH. The network comes from dracut's kernel parameters, such as `rd.neednet=1 ip=...`. V: same README
  - NetworkManager keeps the initramfs's profile, from `/run`, after boot. `allowed-connections=except:origin:nm-initrd-generator` forbids activating it, and `keep-configuration=no` activates the best saved profile instead. V: `man NetworkManager.conf`, NetworkManager 1.56
  - dracut's NetworkManager module doesn't copy `/etc/NetworkManager/conf.d` into the initramfs. V (code): `/usr/lib/dracut/modules.d/35network-manager/module-setup.sh` on AlmaLinux 10.2
- **Where installimage leaves the LUKS passphrase** (`hetzneronline/installimage` at 65350f6, read 2026-11-20; the live checks are from a hand install of a host on 2026-11-20):
  - `-c <file>` copies the config to `/autosetup`, then to `$FOLD/install.conf`, and moves `/autosetup` to `/autosetup.bak-<time>`. Both copies on the rescue system hold the `CRYPTPASSWORD` line. V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/get_options.sh#L83 , https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/installimage#L118-L121. A `.bak` file was left on the rescue system after the hand install; its exact name wasn't recorded.
  - `$FOLD` is `mktemp -d /installimage.XXXXX`, and only the EXIT trap's `cleanup` removes it, so a killed run leaves `install.conf` there. V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/installimage#L40 , https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/functions.sh#L3849-L3867. Not seen live.
  - On the new system, after the post-install script, it writes `/installimage.conf` (the config without comments, mode 640) and `/installimage.debug` (a copy of `/root/debug.txt`, mode 640). V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/install.sh#L564-L583. Seen live: `/installimage.conf` holds exactly one `CRYPTPASSWORD` line; `/installimage.debug` holds no line with `CRYPTPASSWORD` and no cryptsetup command. Whether the value is in the debug file in another form wasn't checked.
  - A config that contains `PASSWD` anywhere, a passphrase included, makes `-c` ask for a password on stdin and replace `PASSWD` in `/autosetup` with the answer. With no input the answer is empty, so `PASSWD` is deleted from the passphrase. V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/get_options.sh#L83-L89. Not seen live.
  - It reads the passphrase as everything after `CRYPTPASSWORD ` on the first such line, less one trailing newline. V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/functions.sh#L837
  - When the config fails validation, it opens `mcedit` on it and validates again, in a loop, also under `-a`. Without a terminal this hangs or spins. V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/autosetup.sh#L35-L48. The behaviour without a terminal is unverified.
  - It reports the config to Hetzner with every line containing `CRYPTPASSWORD` replaced by `CRYPTPASSWORD [FILTERED]`, so the passphrase must be alone on that line. V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/report.functions.sh#L13-L16 , https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/report.functions.sh#L68
- **The post-install script's exit status is only logged:** "INSTALLATION COMPLETE" follows a failed script. Its output goes to installimage's own output. V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/install.sh#L533-L536 , https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/functions.sh#L3382-L3386 , https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/chroot.functions.sh#L15
- **Host keys:** installimage regenerates only the host key types the image ships, before the post-install script runs. V (code): https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/functions.sh#L3214-L3222 , https://github.com/hetzneronline/installimage/blob/65350f663b6007c6a872afc1d6a2e788bd0b97a7/install.sh#L383
- **No RAID:** `SWRAID 0` installs on drive 1 only. Configure the second drive separately. V: https://docs.hetzner.com/robot/dedicated-server/operating-systems/installimage/

## IP addressing

- **Subnets:**
  - /29 costs €13.60/month + €34.90; /28 costs €27.20 + €59.90. V (pricing page)
  - Statically routed to the server's main IP, so all addresses are usable. They can't have virtual MACs. V: https://docs.hetzner.com/robot/dedicated-server/ip/additional-ip-adresses/; https://docs.hetzner.com/robot/dedicated-server/faq/error-faq/
- **MAC filtering:** any unknown MAC on the uplink triggers abuse handling. V: error FAQ
- **IPv6:** one /64 per server, routed to the link-local address of the NIC's MAC. V

## vSwitch

- **Basics:** a VLAN (ID 4000–4091) over the uplink, which can span locations. **MTU 1400.** Limits: 100 servers per vSwitch and 32 MACs per switch port. Traffic between locations is free. V: https://docs.hetzner.com/robot/dedicated-server/network/vswitch/
- **Public subnets:** available on a vSwitch, usable by every server attached to it. A /29 costs €22/month with 5 usable IPs and includes 1 TB/month of traffic, then €1/TB. V: same page
- **Price of the vSwitch itself:** none stated (I: free).
- **Source routing for a public subnet:** Hetzner's guide puts an address of the subnet on the VLAN interface, adds `ip rule add from <address> lookup <table>`, and a default route via the subnet's gateway in that table. This repo's setup differs in that no node holds a pool address on an interface (Cilium answers its ARP), so the rule matches the whole subnet. V: https://docs.hetzner.com/robot/dedicated-server/network/vswitch/
- **Load balancer failover:** MetalLB L2 on a vSwitch /29 works across servers. V (community): https://dev.to/pavel-hostim/metallb-on-hetzner-dedicated-with-vswitch-1f9e
- **How Hetzner counts "32 IPs per MAC" isn't documented:** whether it counts ARP answers or the source addresses a MAC sends. I: unknown; the design assumes the stricter reading.
- **More limits:** 5 vSwitches per server, 256 MACs per vSwitch, 32 IPs per MAC. The page says nothing about encrypting vSwitch traffic, or about how public subnets behave when the servers are in different locations. V: https://docs.hetzner.com/robot/dedicated-server/network/vswitch/
- **The subnet's gateway answers ARP from outside its subnet:** `arping` from a private address on the vSwitch got replies from the gateway's MAC. A machine needs no address in the public subnet to use the gateway. The gateway doesn't answer a ping to itself. V: observed on two hosts, 2026-11-20
- **Moving a public address between servers:** 1.7 s without a reply when the address moved to a prepared machine on the other server, about 0.9 s of it after the gratuitous ARP (`arping -U`). V: observed on two hosts, 2026-11-20

## Robot webservice

- **Access:** `https://robot-ws.your-server.de`, with HTTP basic auth as a webservice user, created in Robot under "Settings", "Web service and app settings". Three failed logins block the IP for 10 minutes. V: https://robot.hetzner.com/doc/webservice/en.html#general and #errors
- **Servers:** `GET /server` lists every server, each with `server_ip`, `server_number`, `server_name`, `product`, `dc` (such as `FSN1-DC14`), `status`, `cancelled` and `paid_until` (seen: each server's shows the day it was bought). `POST /server/{server-number}` with `server_name` renames one. Each allows 200 requests an hour. V: same page, #get-server and #post-server-server-number
- **Format:** POST bodies are form-encoded, and replies are JSON. An error is `{"error": {"status", "code", "message"}}`. V: same page, #general and #errors
- **SSH keys:** `GET /key` lists the account's key store, each key with `name`, `fingerprint` (16 colon-separated hex pairs, as `ssh-keygen -E md5` prints), `type`, `size` and `data`; with no keys it answers 404 `NOT_FOUND`. `POST /key` with `name` and `data` (OpenSSH or SSH2 format) adds one and answers 201, or 409 `KEY_ALREADY_EXISTS`. 200 requests an hour. V: same page, #get-key and #post-key
- **No running server's keys:** no endpoint changes a running server's `authorized_keys`. Stored keys reach a server only through the rescue system, `/boot/{server-number}/linux` and server orders. V: same page, #ssh-keys and #boot-configuration
- **Rescue:** `POST /boot/{server-number}/rescue` with `os` and `authorized_key[]` (fingerprints of stored keys, repeatable) turns the rescue system on for the next boot. The reply has `password` (root's), `authorized_key` and `host_key`. `DELETE` turns it off. One boot configuration is active at a time. 500 requests an hour. The doc doesn't say when `password` or `host_key` is empty. V: same page, #post-boot-server-number-rescue and #get-boot-server-number
- **Reset:** `POST /reset/{server-number}` with `type`. `GET /reset/{server-number}` lists a server's types, such as `sw`, `hw` and `man`, or `power` and `power_long`; the doc doesn't define them. 50 requests an hour. Errors include 404 `RESET_NOT_AVAILABLE` and 409 `RESET_MANUAL_ACTIVE`. V: same page, #get-reset-server-number and #post-reset-server-number

## Object Storage

- **Locations:** FSN1, NBG1 and HEL1. V: https://www.hetzner.com/storage/object-storage/
- **Pricing:**
  - €6.49/month base (billed hourly while at least one bucket exists), including 1 TB of storage and 1 TB of egress.
  - Extra storage is about €6.47 per TB-month.
  - Ingress, internal traffic and API calls are free. V
- **Limits:** 100 buckets per account. V
- **Lifecycle:** supports expiration and noncurrent-version expiration, but no transitions. V
- **Encryption:** only **SSE-C** is supported (customer-provided keys). V: https://docs.hetzner.com/storage/object-storage/supported-actions/
  - **No default encryption at rest:** "There is no default data-at-rest encryption of objects, but you can encrypt your data during the upload using SSE-C." Replaced disks are destroyed on site. V: https://docs.hetzner.com/storage/object-storage/faq/general/ (checked 2026-11-09)

### Endpoints, buckets and versioning (checked 2026-11-09)

- **Endpoints:** one per location, `fsn1.your-objectstorage.com`, `nbg1.your-objectstorage.com` and `hel1.your-objectstorage.com`. V: https://docs.hetzner.com/storage/object-storage/overview/
- **Bucket URLs:** virtual-hosted style, `https://<bucket-name>.<location>.your-objectstorage.com/<file-name>`. V: same page
- **Region:** the S3 tool guides pass the location as the region, e.g. `--region fsn1`. V: https://docs.hetzner.com/storage/object-storage/getting-started/using-s3-api-tools/
- **Bucket names:**
  - Unique across all Hetzner customers and all locations.
  - Valid RFC 1123 host names: `a-z`, `0-9` and `-`, no period, no upper case, 3 to 63 characters. Not formatted as an IP address.
  - A name can't be changed after the bucket is created.
  - V: https://docs.hetzner.com/storage/object-storage/faq/buckets-objects/
- **Keys:** by default an access key pair works for every bucket in the same project. A bucket policy can restrict a bucket to chosen keys. V: https://docs.hetzner.com/storage/object-storage/overview/ and https://docs.hetzner.com/storage/object-storage/faq/s3-credentials/
- **Deletion protection:** a bucket's `protected` property in Hetzner Console disables its deletion. V: https://docs.hetzner.com/storage/object-storage/faq/buckets-objects/
- **Versioning:** enabled through the S3 API, e.g. `aws s3api put-bucket-versioning --versioning-configuration Status=Enabled`. Lifecycle rules can then delete old versions. V: https://docs.hetzner.com/storage/object-storage/howto-protect-objects/protect-versioning/
  - With versioning, an upload under an existing name adds a version instead of replacing the object. A delete without a version ID adds a delete marker. V: https://docs.hetzner.com/storage/object-storage/faq/buckets-objects/
  - A key policy that allows `s3:GetObject` on a versioned bucket also needs `s3:GetObjectVersion`. V: https://docs.hetzner.com/storage/object-storage/faq/s3-credentials/
- **Bucket configuration changes take up to 15 minutes:** enabling or suspending versioning, object lock settings, CORS and ACLs. Meanwhile some requests use the old configuration, and an upload may not be versioned while still being acknowledged. Hetzner says to wait 15 minutes after each change. V: https://docs.hetzner.com/storage/object-storage/faq/buckets-objects/
- **Durability:** all of a bucket's data is in one data center. Objects are erasure-coded across servers and survive up to three failed storage servers. There's no built-in replication to another location. V: https://docs.hetzner.com/storage/object-storage/faq/general/

### Conditional writes (checked 2026-11-09)

- **Not supported on versioned buckets:** the supported-actions page lists "Conditional PUT/DELETE operations on versioned Buckets" as **not supported** (one "Not supported" cell spans that row and five others). It says nothing about unversioned buckets. The page was last changed 2024-09-23. V: https://docs.hetzner.com/storage/object-storage/supported-actions/
  - What a versioned bucket does with an `If-None-Match` header (reject the request, or ignore the header and write): **not found.**
- **Reports from users, not Hetzner:**
  - A PutObject with `If-None-Match: *` onto an existing key returned `412` on `nbg1`, probed 2026-11-05. The same probe found CopyObject and CompleteMultipartUpload with that header succeeded over an existing key. The issue doesn't say whether the bucket was versioned. V: https://github.com/lance-format/lance/issues/10763
  - A PutObject with `If-None-Match: *` against an existing lock returned `412 PreconditionFailed` and kept the object. `If-Match` accepted only the unquoted ETag. A DELETE with a wrong `If-Match` ETag deleted the object anyway. V: https://github.com/benbjohnson/litestream/pull/1509
  - No report found of concurrent writers racing on one key.
- **Bucket versioning in those reports:** **not found.** So whether `If-None-Match` works on a versioned Hetzner bucket is unsettled by any source.
