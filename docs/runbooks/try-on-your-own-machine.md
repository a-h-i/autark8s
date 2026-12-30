# Trying autark8s on your own machine

- **The goal:** the quickstart's cluster on your own Linux machine, with nothing rented.
- **Triggered by:** you want to try autark8s, and have no server to spare.

If a result is not what a step says, stop there. If this trial made the namespace `try`, you can [clean up](#4-clean-up) and start again; one that was there before is not yours to remove. [Troubleshooting](../troubleshooting/README.md) lists its pages by what you see.

The dev platform makes a server on your machine, as a virtual machine, with a Git repository, a bucket and a domain beside it.

You need Fedora, AlmaLinux 10, Debian 13 or Ubuntu 26.04 on `x86_64`, with more than 32 GiB of memory, 20 GiB of it free, and 30 GiB of free disk.

## 1. Install the dev platform

<!-- tabs -->

**Fedora**

```sh
sudo dnf config-manager addrepo --from-repofile=https://rpm.autark8s.org/fedora/autark8s.repo
sudo dnf install autark8s-dev bind-utils jq
sudo gpasswd -a "$USER" autark8s-dev
```

**Debian and Ubuntu**

```sh
sudo apt install curl gpg
curl -fsSL https://deb.autark8s.org/autark8s.asc | sudo tee /etc/apt/keyrings/autark8s.asc >/dev/null
. /etc/os-release
echo "deb [signed-by=/etc/apt/keyrings/autark8s.asc] https://deb.autark8s.org/$ID $VERSION_CODENAME main" | sudo tee /etc/apt/sources.list.d/autark8s.list
sudo apt update
sudo apt install autark8s-dev bind9-dnsutils jq
sudo gpasswd -a "$USER" autark8s-dev
sudo gpasswd -a "$USER" kvm
```

**AlmaLinux 10**

```sh
sudo dnf config-manager --add-repo https://rpm.autark8s.org/almalinux/autark8s.repo
sudo dnf install autark8s-dev bind-utils jq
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

```sh
autark8s-dev namespace create try --gateway 198.51.100.17/28
autark8s-dev service start git --namespace try
autark8s-dev service start s3 --namespace try
autark8s-dev repo add my-infra --namespace try
autark8s-dev git-key add me --namespace try --key ~/.ssh/id_ed25519.pub --access write
autark8s-dev bucket add state --namespace try
```

The server starts from an ordinary Debian image, as a rented one would:

```sh
curl -fLO https://cloud.debian.org/images/cloud/trixie/latest/debian-13-genericcloud-amd64.qcow2
echo '{"cpu": "Intel Core i7-6700", "memory_gib": 32, "drives": [{"type": "ssd", "capacity_gib": 120}]}' > server.json
autark8s-dev server create --namespace try --name host-1 --description server.json \
  --image debian-13-genericcloud-amd64.qcow2 --address 198.51.100.21 --ssh-key ~/.ssh/id_ed25519.pub
```

## 3. Follow the quickstart

Follow [the quickstart](../quickstart.md) with the values below. Your domain is `try.u<your user id>.autark8s.internal`. `autark8s-dev namespace ls` prints it, under `SUFFIX`.

| The quickstart asks for             | Use                                                                               |
| ----------------------------------- | --------------------------------------------------------------------------------- |
| Your domain                         | the one above                                                                     |
| The repository's SSH URL            | `ssh://git@198.51.100.17:2222/my-infra.git`                                       |
| The server's IPv4 address           | `198.51.100.21`                                                                   |
| The bucket and its region           | `state` and `us-east-1`                                                           |
| The bucket's endpoint               | `https://s3.<your domain>:9000`                                                   |
| The bucket's access and secret keys | `Access key` and `Secret key` from `autark8s-dev service show s3 --namespace try` |

Three steps differ:

- **In step 1,** when you edit `autark8s.yaml`, also have it use the dev platform's DNS:

  ```yaml
  dns:
    # keep what is there, and set:
    default:
      host: { primary: 198.51.100.17, secondary: 198.51.100.17 }
      cluster: { primary: 198.51.100.17, secondary: 198.51.100.17 }
  ```

- **In step 3.1,** this adds the deploy key, which `cluster add` prints:

  ```sh
  echo '<the deploy key>' > deploy-key.pub
  autark8s-dev git-key add flux-demo --namespace try --key deploy-key.pub --access read
  rm deploy-key.pub
  ```

- **In step 3.5,** this adds the DNS record:

  ```sh
  autark8s-dev service show dns --namespace try --json | jq -r '
    "server \(.address | sub(":"; " "))",
    "key \(.key.algorithm):\(.key.name) \(.key.secret)",
    "update add k8s.demo.\(.zones[0]). 300 A 198.51.100.21",
    "send"' | nsupdate
  ```

### If you stop halfway

The server stops when you restart, or when you log out unless lingering is on (`loginctl enable-linger "$USER"`). `autark8s-dev server ls --namespace try` shows its ID, and this starts it again:

```sh
autark8s-dev namespace up try
autark8s-dev server start <id>
```

Once the quickstart has installed it, also run `autark8s host unlock host-1`.

## 4. Clean up

**Only if this trial made the namespace `try`:** removing it deletes its servers, Git repositories and buckets, whoever made them. If it was there before, leave it alone.

```sh
autark8s-dev namespace rm try
```

Once the namespace is gone, finish cleaning up. Skip `autark8s-dev ca rm` if you have other namespaces: it removes the root CA shared by all your namespaces and runs only once no namespace remains.

```sh
autark8s-dev ca rm
ssh-keygen -R 198.51.100.21
ssh-keygen -R '[198.51.100.17]:2222'
```

This removes the server and everything that stood in for a provider. Your project's folder, your keys, the Debian image and the tools you installed stay.
