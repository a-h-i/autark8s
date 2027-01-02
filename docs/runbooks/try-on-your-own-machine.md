# Trying autark8s on your own machine

- **The goal:** the quickstart's cluster on your own Linux machine, with nothing rented.
- **Triggered by:** you want to try autark8s, and have no server to spare.

If a result is not what a step says, stop there. If this trial made the namespace `try`, you can [clean up](#4-clean-up) and start again; one that was there before is not yours to remove. [Troubleshooting](../troubleshooting/README.md) lists its pages by what you see.

The dev platform makes a server on your machine, as a virtual machine, with a Git repository, a bucket and a domain beside it.

You need Fedora, AlmaLinux 10, Debian 13 or Ubuntu 26.04 on `x86_64`, with more than 32 GiB of memory, 20 GiB of it free, and 30 GiB of free disk.

The dev platform is for local development. Do not install it on a machine you share with people you do not trust: a member of the group `autark8s-dev`, which step 1 adds you to, can make OpenSSL-based programs and Java 17 of every user, root included, accept a [false certificate for a public site](../../dev-platform/README.md#the-ca).

## 1. Install the dev platform

<!-- tabs -->

**Fedora**

```sh
sudo dnf config-manager addrepo --from-repofile=https://rpm.autark8s.org/fedora/autark8s.repo
sudo dnf install autark8s-dev
sudo gpasswd -a "$USER" autark8s-dev
```

**Debian and Ubuntu**

```sh
sudo apt install curl gpg
curl -fsSL https://deb.autark8s.org/autark8s.asc | sudo tee /etc/apt/keyrings/autark8s.asc >/dev/null
. /etc/os-release
echo "deb [signed-by=/etc/apt/keyrings/autark8s.asc] https://deb.autark8s.org/$ID $VERSION_CODENAME main" | sudo tee /etc/apt/sources.list.d/autark8s.list
sudo apt update
sudo apt install autark8s-dev
sudo gpasswd -a "$USER" autark8s-dev
sudo gpasswd -a "$USER" kvm
```

**AlmaLinux 10**

```sh
sudo dnf config-manager --add-repo https://rpm.autark8s.org/almalinux/autark8s.repo
sudo dnf install autark8s-dev
sudo gpasswd -a "$USER" autark8s-dev
sudo systemctl enable --now systemd-resolved
sudo ln -sf ../run/systemd/resolve/stub-resolv.conf /etc/resolv.conf
sudo systemctl restart NetworkManager
```

<!-- /tabs -->

If `dnf` asks about the packages' key, its fingerprint is `A734 F363 EC0E 729E 58E8 C265 0E4A 66D4 9F2C E235`.

Restart your machine, to be in the new group.

## 2. Make the server and what goes with it

These commands need your public SSH key, `~/.ssh/id_ed25519.pub`. If you don't have a key pair, run `ssh-keygen -t ed25519` and accept the default file name.

**First look whether a namespace `try` is there already:**

```sh
autark8s-dev namespace ls
```

- Expected: no `try`. If it lists one from your own earlier run of this page, go to [If you stop halfway](#if-you-stop-halfway) (if no server exists yet, finish the remaining step 2 commands—running `autark8s-dev namespace up try` first if `try` is listed as `creating`—or remove `try` and start step 2 again). If it lists any other, stop and leave it alone: the commands below would use it, and the cleanup would delete what is in it.

This makes the Git repository and the bucket, then the server, from an ordinary Debian image as a rented one would:

```sh
autark8s-dev namespace create try --gateway 198.51.100.17/28
autark8s-dev service start git -n try
autark8s-dev service start s3 -n try
autark8s-dev repo add my-infra -n try
autark8s-dev git-key add me -n try --key ~/.ssh/id_ed25519.pub --access write
autark8s-dev bucket add state -n try
autark8s-dev server create -n try --name host-1 --offer cluster --address 198.51.100.21 \
  --image https://cloud.debian.org/images/cloud/trixie/latest/debian-13-genericcloud-amd64.qcow2
```

- Expected: once SSH answers, it prints `ssh root@198.51.100.21`.

## 3. Follow the quickstart

Follow [the quickstart](../quickstart.md) with the values below. Your domain is `try.u<your user id>.autark8s.internal`. `autark8s-dev namespace ls` prints it, under `SUFFIX`.

| The quickstart asks for   | Use                                         |
| ------------------------- | ------------------------------------------- |
| Your domain               | the one above                               |
| The repository's SSH URL  | `ssh://git@198.51.100.17:2222/my-infra.git` |
| The server's IPv4 address | `198.51.100.21`                             |

Four steps differ. Run their commands in your project's folder.

- **In step 1,** when you edit `autark8s.yaml`, also have it use the dev platform's DNS:

  ```yaml
  dns:
    # keep what is there, and set:
    default:
      host: { primary: 198.51.100.17, secondary: 198.51.100.17 }
      cluster: { primary: 198.51.100.17, secondary: 198.51.100.17 }
  ```

- **In step 3, item 1 (`autark8s cluster add`),** run this in place of its command. It also adds the deploy key to your repository, which the output of `cluster add` asks you to do:

  ```sh
  domain="try.u$(id -u).autark8s.internal"
  autark8s cluster add demo --host host-1 --api-hostname "k8s.demo.$domain" \
    --state-s3-bucket state --state-s3-endpoint "https://s3.$domain:9000" --state-s3-region us-east-1 --apply
  autark8s-dev git-key add flux-demo -n try --access read \
    --key <(sops decrypt --extract '["flux_deploy_key_pub_unencrypted"]' talos/demo/bootstrap.sops.yaml)
  ```

  Expected: it ends with a table of keys that lists `flux-demo` with `read`.

- **In place of step 3, item 2 (`sops edit`),** this writes the bucket's access key, encrypted:

  ```sh
  (
    settings="$(autark8s-dev service env s3 -n try)" && eval "$settings" &&
    printf '"%s"' "$AWS_ACCESS_KEY_ID" |
      sops set --value-stdin tofu/clusters/demo/backend.sops.yaml '["access_key_id"]' &&
    printf '"%s"' "$AWS_SECRET_ACCESS_KEY" |
      sops set --value-stdin tofu/clusters/demo/backend.sops.yaml '["secret_access_key"]'
  )
  ```

  Expected: it prints nothing.

- **In place of step 3, item 4 (adding the DNS record at your provider),** run this:

  ```sh
  autark8s-dev record add k8s.demo 198.51.100.21 -n try
  ```

### If you stop halfway

The server stops when you restart, or when you log out unless lingering is on (`loginctl enable-linger "$USER"`). This starts it again, with the namespace's network and services:

```sh
autark8s-dev server start host-1 -n try
autark8s-dev status -n try
```

- Expected: `host-1` and every service are `running`. For one that is not, `status` says what to run.

Once the quickstart has installed it, also run `autark8s host unlock host-1`.

### On Debian and Ubuntu, have your browser trust your sites

A browser there warns at every site with a certificate from the dev platform, until you add the dev platform's root to it. On Fedora it needs nothing.

Open Firefox or Chromium once, so that it has a certificate store. Then add the root, in bash:

```sh
sudo apt install libnss3-tools
for db in ~/{.mozilla,.config/mozilla,snap/firefox/common/.mozilla}/firefox/*/cert9.db \
  ~/{,snap/chromium/[0-9]*/}{.pki,.local/share/pki}/nssdb/cert9.db; do
  [ -f "$db" ] && echo "$db" || continue
  autark8s-dev ca show | certutil -A -d "sql:${db%/*}" -n "autark8s-dev-uid-$(id -u)" -t C,,
done
```

- Expected: the path of each store, and no error. If it prints nothing, open your browser first. If it asks for a password, that is the store's own, such as Firefox's primary password.

Restart Chromium; Firefox needs no restart. Open your site again: there is no warning. Run this again after you make a new Firefox profile.

**Take the root out whenever it goes:** after `autark8s-dev ca rm`, after you remove the dev platform, and before you add a new root.

```sh
for db in ~/{.mozilla,.config/mozilla,snap/firefox/common/.mozilla}/firefox/*/cert9.db \
  ~/{,snap/chromium/[0-9]*/}{.pki,.local/share/pki}/nssdb/cert9.db; do
  [ -f "$db" ] || continue
  certutil -L -d "sql:${db%/*}" | grep -ow "autark8s-dev-uid-$(id -u)" |
    xargs -r -n1 certutil -D -d "sql:${db%/*}" -n
done
```

- Expected: it prints nothing. Then restart the browser.

If you leave it, the browser keeps trusting what was signed under the old root, for names under `u<your user id>.autark8s.internal` only.

## 4. Clean up

**Only if this trial made the namespace `try`:** removing it deletes its servers, Git repositories and buckets, whoever made them. If it was there before, leave it alone.

```sh
autark8s-dev namespace rm try
```

- Expected: at a terminal, it lists what will be removed and waits for `y` (or `yes`) before deleting it; anything else cancels and removes nothing.

Once the namespace is gone, finish cleaning up. Skip `autark8s-dev ca rm` if you have other namespaces: it removes the root CA shared by all your namespaces and runs only once no namespace remains.

```sh
autark8s-dev ca rm
ssh-keygen -R 198.51.100.21
ssh-keygen -R '[198.51.100.17]:2222'
```

If you ran `autark8s-dev ca rm` and had added the root to your browser, [take it out there too](#on-debian-and-ubuntu-have-your-browser-trust-your-sites).

This removes the server and everything that stood in for a provider. Your project's folder, your keys, the Debian image and the tools you installed stay.
