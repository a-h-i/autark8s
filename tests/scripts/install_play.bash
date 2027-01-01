# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.
# shellcheck shell=bash
# shellcheck disable=SC1091,SC2154,SC2034 # bats sets status, output and the BATS_ variables; the test files read these.

# What the install-play tasks in mise-tasks/tests/manage-hosts share: a TEST-NET fixture repo, with a stub ssh answering from scenarios.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../../.." && pwd -P)
  # yq looks for a file named as its expression: not in the repository.
  cd "$BATS_TEST_TMPDIR" || return
  gfx=$repo/tests/scripts/fixtures/install-guard
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx"
  cp -R "$repo/fixture-projects/forgejo/topology" "$fx/"
  # The two hosts these tests use are the reference's xeon-w2145 and ryzen-8700, under the names host-1 and host-2.
  rm "$fx/topology/hosts/epyc-7502.yaml" "$fx/topology/hosts/xeon-e3-1275v6.yaml"
  mv "$fx/topology/hosts/xeon-w2145.yaml" "$fx/topology/hosts/host-1.yaml"
  mv "$fx/topology/hosts/ryzen-8700.yaml" "$fx/topology/hosts/host-2.yaml"
  yq -i '.name = "host-1"' "$fx/topology/hosts/host-1.yaml"
  yq -i '.name = "host-2"' "$fx/topology/hosts/host-2.yaml"
  for f in "$fx"/topology/clusters/*.yaml; do
    sed -E -e 's/xeon-w2145|xeon-e3-1275v6/host-1/g' -e 's/ryzen-8700|epyc-7502/host-2/g' "$f" >"$f.new"
    mv "$f.new" "$f"
    yq -i '.hosts |= unique' "$f"
  done
  # shellcheck source=../../../scripts/capture-inventory.sh
  source "$repo/scripts/capture-inventory.sh"
  K=$(yq '.admins[].ssh_key' "$repo/fixture-projects/forgejo/autark8s.yaml") yq -n '.admins.example-admin.ssh_key = strenv(K)' >"$fx/autark8s.yaml"
  export AUTARK8S_PROJECT=$fx
  mkdir -p "$fx/ansible"
  (cd "$repo/ansible" && tar --exclude='*.sops.yaml' -cf - ansible_collections) | tar -C "$fx/ansible" -xf -
  ln -s "$repo/ansible/collections" "$fx/ansible/collections"
  mkdir -p "$fx/ansible/inventory/host_vars"
  # TEST-NET addresses (RFC 5737): no real server answers, even without the stub.
  local n=10 f
  for f in "$fx"/topology/hosts/*.yaml; do
    A=192.0.2.$n yq -i '.address = strenv(A) | .libvirt_uri = "qemu+ssh://root@" + strenv(A) + "/system"' "$f"
    n=$((n + 1))
  done
  yq -i '.provider_id = 1234567' "$fx/topology/hosts/host-1.yaml"
  addr1=$(yq '.address' "$fx/topology/hosts/host-1.yaml")

  export HOME=$BATS_TEST_TMPDIR/home TMPDIR=$BATS_TEST_TMPDIR/tmp
  mkdir -p "$HOME/.ssh" "$TMPDIR"
  printf 'operator-known-hosts-line\n' >"$HOME/.ssh/known_hosts"
  export ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/ansible-tmp
  unset ANSIBLE_CONFIG ANSIBLE_LOG_PATH
  mkdir -p "$fx/inventory"
  export ANSIBLE_INVENTORY_ENABLED=yaml ANSIBLE_INVENTORY_ANY_UNPARSED_IS_FAILED=True
  ln -s "$fx/ansible/inventory/host_vars" "$fx/inventory/host_vars"
  ln -s "$fx/ansible/inventory/group_vars" "$fx/inventory/group_vars"
  export ANSIBLE_INVENTORY=$fx/inventory ANSIBLE_COLLECTIONS_PATH=$fx/ansible:$fx/ansible/collections
  export ANSIBLE_VARS_ENABLED=host_group_vars,community.sops.sops ANSIBLE_REMOTE_USER=root ANSIBLE_PIPELINING=True
  export ANSIBLE_FORCE_COLOR=0 ANSIBLE_NOCOLOR=1

  stubs=$BATS_TEST_TMPDIR/stubs
  log=$BATS_TEST_TMPDIR/log
  mkdir -p "$stubs" "$log"
  export STUB_LOG=$log STUB_SSH=unreachable
  serve_tree
  cat >"$stubs/ssh" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$STUB_LOG/ssh"
export STUB_SSH_ARGS="$*"
# With $STUB_HOSTS, each server answers from its own scenario, keeps its own state, and has its own settings.
dest=${*: -2:1}
export STUB_DEST=$dest
if [[ -d ${STUB_HOSTS:-/nonexistent}/$dest ]]; then
  export STUB_SERVER=$STUB_HOSTS/$dest/server STUB_OBSERVED=$STUB_HOSTS/$dest/obs.json STUB_COMMANDS=$STUB_HOSTS/$dest/commands.json
  # shellcheck disable=SC1091
  [[ ! -f $STUB_HOSTS/$dest/env ]] || source "$STUB_HOSTS/$dest/env"
fi
case $STUB_SSH in
  local) exec /bin/sh -c "${@: -1}" ;;
  scenario)
    # A pty (-tt) merges the remote's stderr into its stdout, as a real ssh does.
    if [[ " $* " == *" -tt "* ]]; then exec python3 -I "$STUB_ANSWER" "$STUB_OBSERVED" "$STUB_COMMANDS" "${@: -1}" 2>&1; fi
    exec python3 -I "$STUB_ANSWER" "$STUB_OBSERVED" "$STUB_COMMANDS" "${@: -1}" ;;
  *) echo "ssh: connect to host port 22: Network is unreachable" >&2; exit 255 ;;
esac
EOF
  for t in scp sftp kexec; do
    printf '#!/usr/bin/env bash\nprintf "%%s\\n" "$*" >> "$STUB_LOG/%s"\nexit 1\n' "$t" >"$stubs/$t"
  done
  chmod +x "$stubs"/*
  export PATH=$stubs:$PATH

  # The install play runs independently of the CLI.
  printf '#!/usr/bin/env bash\nprintf "%%s\\n" "$*" >> "$STUB_LOG/robot"\nexit 1\n' >"$stubs/autark8s"
  chmod +x "$stubs/autark8s"

  # The scenario stub answers each observation command exactly as the play sends it, and refuses anything else.
  export STUB_SERVER=$BATS_TEST_TMPDIR/server
  mkdir -p "$STUB_SERVER"
  export STUB_ANSWER=$BATS_TEST_TMPDIR/answer.py STUB_OBSERVED=$BATS_TEST_TMPDIR/obs.json STUB_COMMANDS=$BATS_TEST_TMPDIR/commands.json
  cat >"$STUB_ANSWER" <<'EOF'
import hashlib, json, os, re, shlex, subprocess, sys
observed, commands, cmd = json.load(open(sys.argv[1]))["commands"], json.load(open(sys.argv[2])), sys.argv[3]
for c in commands:
    if c["cmd"] == cmd:
        out = observed[c["key"]]
        sys.stderr.write(out.get("stderr", ""))
        sys.stderr.flush()
        sys.stdout.write(out["stdout"])
        sys.exit(out["rc"])

# Past the observation: the server as the install changes it. Its state is files in $STUB_SERVER.
server, args, env = os.environ["STUB_SERVER"], os.environ.get("STUB_SSH_ARGS", ""), os.environ.get
state = lambda name: os.path.join(server, name)


def closes(what, limit):
    """Counts a call of one command, and says whether the server closes it: the first $limit calls."""
    path = state(what)
    n = int(open(path).read()) + 1 if os.path.exists(path) else 1
    open(path, "w").write(str(n))
    return n <= int(env(limit, "0"))

mark = lambda name: open(state(name), "a").close()
NEW, RUNNING = "ssh-ed25519 AAAAnewsystem", "ssh-ed25519 AAAArunning"

# ssh takes the first StrictHostKeyChecking it is given. Before the jump the old system answers anything
# but a strict check. A connection that checks reaches whatever runs now only when the run's file holds that
# system's key, and one that doesn't check after the jump is recorded.
checking = re.search(r"StrictHostKeyChecking=(\S+)", args)
checking = checking.group(1) if checking else "no"
jumped = os.path.exists(state("jumped"))
known = re.search(r"UserKnownHostsFile=(\S+)", args)
if checking == "accept-new" and not jumped and known and not os.path.exists(state("fires")):
    # accept-new writes the key of the system that answers to the file, as ssh does.
    line = "autark8s-install %s\n" % env("STUB_RUNNING_KEY", RUNNING)
    if line not in open(known.group(1)).read():
        open(known.group(1), "a").write(line)
if env("STUB_JUMP") == "silent" and os.path.exists(state("fires")) or os.path.exists(state("off")):
    sys.stderr.write("ssh: connect to host port 22: Connection timed out\n")
    sys.exit(255)
if jumped and checking == "no":
    with open(os.path.join(os.environ["STUB_LOG"], "ssh-unchecked"), "a") as f:
        f.write(cmd + "\n")
elif jumped or checking == "yes":
    if not jumped:
        answers = env("STUB_RUNNING_KEY", RUNNING)
    elif os.path.exists(state("released")):
        answers = env("STUB_SYSTEM_KEY", NEW)
    else:
        answers = env("STUB_INSTALLER_KEY") or open(state("installer.pub")).read()
    try:
        trusted = open(known.group(1)).read()
    except (AttributeError, OSError):
        trusted = ""
    if "autark8s-install %s\n" % answers not in trusted:
        sys.stderr.write("Host key verification failed.\n")
        sys.exit(255)
    if jumped and not os.path.exists(state("released")) and env("STUB_INSTALLER") == "refuse":
        sys.stderr.write("root@%s: Permission denied (publickey).\n" % env("STUB_DEST"))
        sys.exit(255)

FOLDER = "umask 077; rm -rf /run/autark8s-install; mkdir /run/autark8s-install && cd /run/autark8s-install && cat >ks.cpio && sh -c "


def newc(archive):
    """The files of a cpio newc archive, as {name: data}."""
    files, at = {}, 0
    while True:
        namesize, size = int(archive[at + 94 : at + 102], 16), int(archive[at + 54 : at + 62], 16)
        name = archive[at + 110 : at + 109 + namesize].decode()
        data_at = (at + 110 + namesize + 3) & ~3
        if name == "TRAILER!!!":
            return files
        files[name] = archive[data_at : data_at + size]
        at = (data_at + size + 3) & ~3


if cmd.startswith(FOLDER):
    # The server runs the workstation's command: the archive arrives on standard input, the script and its arguments in the command.
    words = shlex.split(cmd[len(FOLDER) :])
    script, _, tree, kernel_sum, initrd_sum, arguments = words
    open(state("prepare.cmd"), "w").write(cmd)
    open(state("prepare.sh"), "w").write(script)
    open(state("prepare.args"), "w").write("\n".join([tree, kernel_sum, initrd_sum, arguments]) + "\n")
    ks = newc(sys.stdin.buffer.read())["ks.cfg"].decode()
    open(state("ks.cfg"), "w").write(ks)
    key = re.search(r"-----BEGIN OPENSSH PRIVATE KEY-----.*?-----END OPENSSH PRIVATE KEY-----\n", ks, re.S).group(0)
    open(state("installer_key"), "w").write(key)
    os.chmod(state("installer_key"), 0o600)
    public = subprocess.run(["ssh-keygen", "-y", "-f", state("installer_key")], capture_output=True, text=True, check=True).stdout
    open(state("installer.pub"), "w").write("ssh-ed25519 " + public.split()[1])
    # The script's own check of the files it fetched against the sums it was given.
    for name, given in (("vmlinuz", kernel_sum), ("initrd.img", initrd_sum)):
        served = hashlib.sha256(open(os.path.join(env("STUB_WEB"), "os/images/pxeboot", name), "rb").read()).hexdigest()
        if served != given:
            sys.stderr.write("install: images/pxeboot/%s does not match the checksum the workstation read from %s/.treeinfo\n" % (name, tree))
            sys.exit(1)
    if env("STUB_PREPARE") == "fail":
        sys.stderr.write("install: curl: (22) The requested URL returned error: 404\n")
        sys.exit(1)
    mark("prepared")
elif " install -y -q " in cmd:
    open(state("packages.cmd"), "a").write(cmd + "\n")
    if os.path.exists(state("ks.cfg")):
        mark("packages-after-kickstart")
    if env("STUB_PACKAGES") == "fail":
        # The package manager fails, and the command's own fallback runs as the server's shell would run it.
        sys.stderr.write("E: Unable to locate package kexec-tools\n")
        sys.stderr.flush()
        sys.exit(subprocess.call(["sh", "-c", "false " + cmd[cmd.index(" || {"):]]))
elif cmd == "cat /proc/sys/kernel/random/boot_id":
    print(open(state("boot")).read() if os.path.exists(state("boot")) else "boot-1")
elif cmd == "cat /proc/sys/kernel/random/boot_id; test -e /run/autark8s-install/jump && echo 1 || echo 0":
    print(open(state("boot")).read() if os.path.exists(state("boot")) else "boot-1")
    print("1" if os.path.exists(state("prepared")) and not os.path.exists(state("removed")) else "0")
elif cmd == "cd /run/autark8s-install && sh ./jump || exit 1":
    fires = int(open(state("fires")).read()) + 1 if os.path.exists(state("fires")) else 1
    open(state("fires"), "w").write(str(fires))
    if env("STUB_JUMP") == "fail":
        sys.stderr.write("kexec: Nothing has been loaded!\n")
        sys.exit(1)
    if env("STUB_JUMP") == "restart":
        open(state("boot"), "w").write("boot-2")
    elif env("STUB_JUMP") not in ("dropped", "silent") and fires > int(env("STUB_REFUSED_FIRES", "0")):
        mark("jumped")
    sys.exit(255)
elif cmd == "rm -rf /run/autark8s-install; test ! -e /run/autark8s-install || exit 1":
    if env("STUB_CLEANUP") == "refuse":
        sys.stderr.write("ssh_exchange_identification: read: Connection reset by peer\n")
        sys.exit(255)
    if env("STUB_CLEANUP") == "fail":
        sys.stderr.write("rm: cannot remove '/run/autark8s-install': Read-only file system\n")
        sys.exit(1)
    mark("removed")
elif cmd == "true":
    pass
elif cmd == "cat /run/autark8s-wipe.json":
    # What the wipe has done to every disk of the server: $STUB_WIPE_FAILED could not be erased, and the installer lacks $STUB_WIPE_UNSEEN.
    links = [line.split() for line in observed["by-id"]["stdout"].splitlines()]
    disks = {disk["name"]: disk["size"] for disk in json.loads(observed["lsblk"]["stdout"])["blockdevices"]}
    drives = {
        disk: {"state": "overwritten", "size": size, "ids": [name for name, target in links if target == disk]}
        for disk, size in disks.items()
    }
    drives = {disk: drive for disk, drive in drives.items() if env("STUB_WIPE_UNSEEN") not in drive["ids"]}
    for drive in drives.values():
        if env("STUB_WIPE_FAILED") in drive["ids"]:
            drive.update(state="failed", error="[Errno 5] Input/output error")
    print(json.dumps({"ended": env("STUB_WIPE") != "never", "problems": [], "drives": drives}))
elif cmd == "systemctl poweroff":
    mark("poweroff" if env("STUB_POWEROFF") == "ignored" else "off")
    sys.exit(255)
elif cmd.startswith("test -e /tmp/autark8s-installed -o "):
    # The play's own command runs here, against an installer's files under $STUB_SERVER/installer.
    root, how = state("installer"), env("STUB_INSTALL", "installed")
    for d in ("tmp", "sysroot-tmp", "run", "proc/4321"):
        os.makedirs(os.path.join(root, d), exist_ok=True)
    open(os.path.join(root, "run/anaconda.pid"), "w").write("999999999" if how == "terminated" else "4321")
    if how in ("installed", "failed", "gone"):
        open(os.path.join(root, "tmp/autark8s-" + how.replace("gone", "failed")), "w").close()
    local = cmd.replace("/mnt/sysroot/tmp/", root + "/sysroot-tmp/").replace("/tmp/autark8s", root + "/tmp/autark8s")
    sys.exit(subprocess.call(["sh", "-c", local.replace("/run/anaconda.pid", root + "/run/anaconda.pid").replace("/proc/", root + "/proc/")]))
elif cmd.startswith("if [ -e /tmp/autark8s-installed ]; then echo installed;"):
    if env("STUB_INSTALL") == "gone" or closes("reads", "STUB_CLOSED_READS"):
        sys.exit(255)
    elif env("STUB_INSTALL") == "failed":
        print("failed\n==> /tmp/ks-script-pre.log <==\ninstall: the drive nvme-GONE isn't on the server\n"
              "a line with %s in it\npart pv.system --passphrase=%s" % (env("STUB_LEAK", "nothing"), env("STUB_QUOTED", "nothing")))
    elif env("STUB_INSTALL") == "never":
        print("failed\n==> /tmp/packaging.log <==\nError: nothing provides a-package-the-tree-lacks")
    elif env("STUB_INSTALL") == "terminated":
        print("failed\n==> /tmp/anaconda.log <==\nERR kickstart.parsing: Unknown command: a-word-the-installer-rejects")
    else:
        # The play's own command runs here, on the files that stand for the installer's.
        root = state("installer")
        open(os.path.join(root, "sysroot-tmp/autark8s-post.log"), "w").write(env("STUB_POST_LOG", "Complete!\n"))
        sys.exit(subprocess.call(["sh", "-c", cmd.replace("/mnt/sysroot/tmp/", root + "/sysroot-tmp/").replace("/tmp/autark8s-installed", root + "/tmp/autark8s-installed")]))
elif cmd.startswith("tail -n 200 -F /tmp/anaconda.log "):
    # One stream of the installer's logs, which ends at once.
    print("==> /tmp/packaging.log <==\nInstalling a-package-the-stream-saw\na streamed line with %s in it\n"
          "part pv.system --passphrase=%s" % (env("STUB_LEAK", "nothing"), env("STUB_QUOTED", "nothing")))
elif cmd == "cat /mnt/sysroot/etc/ssh/ssh_host_ed25519_key.pub":
    if closes("key-reads", "STUB_CLOSED_KEY_READS"):
        sys.exit(255)
    sys.stdout.write("" if env("STUB_NEW_KEY") == "none" else NEW + " root@host-1\n")
elif cmd == "touch /tmp/autark8s-release":
    mark("released")
    if env("STUB_RELEASE") == "cut":
        sys.exit(255)
elif cmd.startswith("if [ -e /etc/initrd-release ]; then echo initramfs;"):
    print(env("STUB_ANSWERS", "initramfs"))
else:
    with open(os.path.join(os.environ["STUB_LOG"], "ssh-unexpected"), "a") as f:
        f.write(cmd + "\n")
    sys.exit(255)
EOF
}

# serve_tree: a tree of the installer on a local web server the workstation reads, with the sums in its .treeinfo; $tree_url is its address.
serve_tree() {
  web=$BATS_TEST_TMPDIR/web
  mkdir -p "$web/os/images/pxeboot"
  printf 'the installer kernel' >"$web/os/images/pxeboot/vmlinuz"
  printf 'the installer initrd' >"$web/os/images/pxeboot/initrd.img"
  write_treeinfo "$(sha256_of "$web/os/images/pxeboot/vmlinuz")" "$(sha256_of "$web/os/images/pxeboot/initrd.img")"
  export STUB_WEB=$web NO_PROXY=127.0.0.1 no_proxy=127.0.0.1
  python3 -I -c 'import functools, http.server, sys
handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=sys.argv[1])
handler.log_message = lambda *args: None
server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
open(sys.argv[2] + ".tmp", "w").write(str(server.server_address[1]))
import os
os.rename(sys.argv[2] + ".tmp", sys.argv[2])
server.serve_forever()' "$web" "$BATS_TEST_TMPDIR/port" >/dev/null 2>&1 3>&- &
  tree_pid=$!
  for _ in $(seq 100); do
    [ -s "$BATS_TEST_TMPDIR/port" ] && break
    sleep 0.05
  done
  tree_url=http://127.0.0.1:$(cat "$BATS_TEST_TMPDIR/port")/os
}

teardown() {
  [ -z "${tree_pid:-}" ] || kill "$tree_pid"
}

sha256_of() { sha256sum "$1" | cut -d' ' -f1; }

# write_treeinfo <kernel sum> <initrd sum>: the tree's .treeinfo.
write_treeinfo() {
  printf '[checksums]\nimages/pxeboot/initrd.img = sha256:%s\nimages/pxeboot/vmlinuz = sha256:%s\n' "$2" "$1" >"$web/os/.treeinfo"
}

# scenario <name> [yq expression]: the stub ssh answers from this rendered scenario for the fixture host-1.
scenario() {
  cp "$gfx/$1.json" "$BATS_TEST_TMPDIR/sc.json"
  A=$addr1 yq -i -p json -o json '.nics[0].addrs = [strenv(A) + "/26"] | .gateway = "192.0.2.1"' "$BATS_TEST_TMPDIR/sc.json"
  [ -z "${2:-}" ] || yq -i -p json -o json "$2" "$BATS_TEST_TMPDIR/sc.json"
  python3 -I "$gfx/render.py" "$BATS_TEST_TMPDIR/sc.json" >"$STUB_OBSERVED"
  python3 -I "$repo/ansible/ansible_collections/autark8s/host/plugins/filter/install_guard.py" --commands "$gfx/host-1.declared.json" >"$STUB_COMMANDS"
  export STUB_SSH=scenario
}

# scenario_mirror: the stub ssh answers from the rendered host-2-rescue scenario, and the fixture repo's host-2
# becomes the mirrored host of host-2.declared.json: its system on an array of two HDDs.
scenario_mirror() {
  local host=host-2 file=$fx/topology/hosts/host-2.yaml
  addr_mirror=192.0.2.50
  cp "$fx/topology/hosts/host-1.yaml" "$file"
  A=$addr_mirror yq -i '.name = "host-2" | .provider_id = 2345678 | .address = strenv(A)
    | .libvirt_uri = "qemu+ssh://root@" + strenv(A) + "/system" | .hardware.uplink.mac = "00:00:5e:00:53:02"
    | .hardware.drives = [] | del(.storage)' "$file"
  yq -p json -o yaml '{"storage": .storage, "hardware": {"drives": [.hardware_drives[] | {"id": ., "capacity_gib": 5589, "type": "hdd", "model": "HDD"}]}}' \
    "$gfx/host-2.declared.json" >"$BATS_TEST_TMPDIR/mirror-parts.yaml"
  P=$BATS_TEST_TMPDIR/mirror-parts.yaml yq -i '. *= load(strenv(P))' "$file"
  cp "$gfx/host-2-rescue.json" "$BATS_TEST_TMPDIR/sc.json"
  A=$addr_mirror yq -i -p json -o json '.nics[0].addrs = [strenv(A) + "/26"] | .gateway = "192.0.2.1"' "$BATS_TEST_TMPDIR/sc.json"
  python3 -I "$gfx/render.py" "$BATS_TEST_TMPDIR/sc.json" >"$STUB_OBSERVED"
  python3 -I "$repo/ansible/ansible_collections/autark8s/host/plugins/filter/install_guard.py" --commands "$gfx/host-2.declared.json" >"$STUB_COMMANDS"
  printf 'luks_passphrase: correct-horse-battery-staple\n' >"$fx/ansible/inventory/host_vars/$host.yml"
  export STUB_SSH=scenario
}

# passphrase <value>: the fixture host-1's luks_passphrase, as a plain host variable.
passphrase() {
  V=$1 yq -n -o yaml '.luks_passphrase = strenv(V)' >"$fx/ansible/inventory/host_vars/host-1.yml"
}

# snapshot: every file under HOME except Ansible's own folder, with its checksum.
snapshot() { (cd "$HOME" && find . -path ./.ansible -prune -o -type f -print0 | sort -z | xargs -0 -r sha256sum); }

# play <args>...: runs the real install playbook of the fixture's collection, or the one $playbook names.
play() {
  cd "$fx/ansible" || return
  capture_inventory "$repo/.cache/bin/autark8s" "$fx" >"$fx/inventory/hosts.yaml" || return 1
  run ansible-playbook "autark8s.host.${playbook:-install}" -e "install_tree=$tree_url" "$@"
  cd - >/dev/null
}

# untouched: no ssh connection was attempted, and autark8s was never called.
untouched() {
  if [ -s "$log/ssh" ]; then
    echo "ssh was called:"
    cat "$log/ssh"; return 1
  fi
  if [ -s "$log/robot" ]; then
    echo "robot was called:"
    cat "$log/robot"; return 1
  fi
}

# refused_no_host: the run failed because it names no host, before any connection.
refused_no_host() {
  set -- "No host is named"
  [ "$status" -ne 0 ] || {
    echo "the run passed"
    echo "$output"; return 1
  }
  [[ "$output" == *"$1"* ]] || {
    echo "expected: $1"
    echo "$output"; return 1
  }
  [[ "$output" == *"Nothing was contacted."* ]] || {
    echo "not refused for naming no host"
    echo "$output"; return 1
  }
  untouched
}

# nothing_destructive: no task of the jump started, nothing was sent to the server, and autark8s was never called.
nothing_destructive() {
  if [[ $output == *"TASK [autark8s.host.install : Refuse to jump without this run's guard verdict]"* ]]; then
    echo "a task past the guard ran:"
    echo "$output"; return 1
  fi
  if [ -s "$log/ssh-unexpected" ]; then
    echo "a command beyond the observation was sent:"
    cat "$log/ssh-unexpected"; return 1
  fi
  if [ -s "$log/scp" ] || [ -s "$log/sftp" ]; then
    echo "a file was sent"; return 1
  fi
  if [ -s "$log/robot" ]; then
    echo "robot was called:"
    cat "$log/robot"; return 1
  fi
}

sentinel=correct-horse-battery-staple

# yes: what autark8s host install passes when applied.
yes='{"autark8s_yes": true}'

# real_run [args]: the install of host-1 for real, against the stub server, with one-second waits and a tenth of a second between the jump's rounds.
real_run() { real_run_of host-1 "$@"; }

# real_run_of <limit> [args]: the install of the hosts the limit names, for real.
real_run_of() {
  local limit=$1
  shift
  play --limit "$limit" -e install_installer_wait=1 -e install_install_wait=1 \
    -e install_reboot_wait=1 -e install_read_wait=1 -e install_jump_poll=0.1 "$@"
}

# not_installed: the run failed, the installer was never told to reboot, and the operator's known_hosts is as it was.
not_installed() {
  [ "$status" -ne 0 ] || {
    echo "the run passed"
    echo "$output"; return 1
  }
  [ ! -e "$STUB_SERVER/released" ] || {
    echo "the installer was released"; return 1
  }
  [ "$(cat "$HOME/.ssh/known_hosts")" = operator-known-hosts-line ]
  [[ "$output" != *"$sentinel"* ]]
}

# two_hosts [yq expression]: host-1, its scenario changed by the expression, and the mirrored host-2 each answer
# from their own scenario and keep their own state, under $STUB_HOSTS/<address>.
two_hosts() {
  export STUB_HOSTS=$BATS_TEST_TMPDIR/hosts
  scenario host-1-rescue "${1:-}"
  mkdir -p "$STUB_HOSTS/$addr1/server"
  mv "$STUB_OBSERVED" "$STUB_COMMANDS" "$STUB_HOSTS/$addr1/"
  scenario_mirror
  mkdir -p "$STUB_HOSTS/$addr_mirror/server"
  mv "$STUB_OBSERVED" "$STUB_COMMANDS" "$STUB_HOSTS/$addr_mirror/"
  passphrase "$sentinel"
}

# only_host_2_installed: the run failed, host-1 never jumped or was not released, and host-2 was installed and proven.
only_host_2_installed() {
  [ "$status" -ne 0 ] || {
    echo "the run passed"
    echo "$output"; return 1
  }
  [ ! -e "$STUB_HOSTS/$addr1/server/released" ] || {
    echo "host-1's installer was released"; return 1
  }
  [ -e "$STUB_HOSTS/$addr_mirror/server/jumped" ] && [ -e "$STUB_HOSTS/$addr_mirror/server/released" ] || {
    echo "host-2 was not installed"
    echo "$output"; return 1
  }
  [ "$(cat "$HOME/.ssh/known_hosts")" = "operator-known-hosts-line
$addr_mirror ssh-ed25519 AAAAnewsystem" ]
  [[ "$output" == *"host-2 is installed"* ]]
  [[ "$output" != *"host-1 is installed"* ]]
  [[ "$output" != *"$sentinel"* ]]
}

# jump_run [args]: a real run of host-1 with a wait the jump's rounds fit in.
jump_run() { real_run -e install_installer_wait=20 "$@"; }

# refused_for_key <known_hosts before> [name]: the run stopped at the key check, before the observation, and changed nothing.
refused_for_key() {
  [ "$status" -ne 0 ]
  [[ "$output" == *"answered with a host key other than the one $HOME/.ssh/known_hosts holds for ${2:-$addr1}"* ]]
  [[ "$output" == *"Nothing was sent to it."*"verify the current fingerprint independently through the provider console"*"replace the entry for ${2:-$addr1}"*"retry normally"* ]]
  [[ "$output" == *"something else may be answering in its place"*"-- -e install_accept_new_host_key=true bypasses the saved key check and trusts the first key presented"* ]]
  [[ "$output" != *"Observe the server, read only"* ]]
  [ "$(cat "$HOME/.ssh/known_hosts")" = "$1" ]
  [ ! -e "$STUB_SERVER/ks.cfg" ]
  nothing_destructive
}
