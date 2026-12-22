#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for ansible/ansible_collections/autark8s/host/playbooks/install.yml in a TEST-NET fixture repo, with a stub ssh answering from scenarios.

setup_file() {
  go build -C "$BATS_TEST_DIRNAME/../../cli" -o "$BATS_FILE_TMPDIR/autark8s" ./autark8s
}

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  gfx=$repo/tests/scripts/fixtures/install-guard
  # The repo's pinned tools stay on PATH when HOME moves to the test's folder.
  if command -v mise >/dev/null 2>&1; then eval "$(mise -C "$repo" env -s bash 2>/dev/null)" || true; fi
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
  # shellcheck source=../../scripts/capture-inventory.sh
  source "$repo/scripts/capture-inventory.sh"
  K=$(yq '.admins[].ssh_key' "$repo/fixture-projects/forgejo/autark8s.yaml") yq -n '.admins.example-admin.ssh_key = strenv(K)' >"$fx/autark8s.yaml"
  export AUTARK8S_PROJECT=$fx
  mkdir -p "$fx/ansible"
  (cd "$repo/ansible" && tar --exclude=./collections --exclude='*.sops.yaml' -cf - .) | tar -C "$fx/ansible" -xf -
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
if env("STUB_JUMP") == "silent" and os.path.exists(state("fires")):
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
elif cmd.startswith("if [ -e /tmp/autark8s-installed ]; then echo installed; else echo failed;"):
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
        print("installed")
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

# play <args>...: runs the real install playbook of the fixture's collection.
play() {
  cd "$fx/ansible" || return
  capture_inventory "$BATS_FILE_TMPDIR/autark8s" "$fx" >"$fx/inventory/hosts.yaml" || return 1
  run ansible-playbook autark8s.host.install -e "install_tree=$tree_url" "$@"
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

@test "no host: a run with no limit refuses every host before any connection, as a dry run too" {
  play
  refused_no_host
  play --check
  refused_no_host
}

@test "limit: an unreachable host goes no further than the observation" {
  play --limit host-1
  [ "$status" -ne 0 ]
  [[ "$output" == *"UNREACHABLE"* ]]
  [[ "$output" == *"observation root failed with exit code 255: findmnt -n -o SOURCE,FSTYPE /"* ]]
  [[ "$output" == *"Nothing was changed."* ]]
  grep -q "$addr1" "$log/ssh"
  nothing_destructive
}

@test "limit: only the hosts the limit names are contacted" {
  play --limit host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"UNREACHABLE"* ]]
  grep -q "$addr1" "$log/ssh"
  if grep -v "$addr1" "$log/ssh" | grep -q .; then
    echo "another host was contacted"
    cat "$log/ssh"; return 1
  fi
  nothing_destructive
}

@test "a host with no key in the operator's known_hosts: the observation trusts the running system's key for this run only" {
  play --limit host-1 --check
  [[ "$(cat "$log/ssh")" == *"GlobalKnownHostsFile=/dev/null"* ]]
  [[ "$(cat "$log/ssh")" == *"StrictHostKeyChecking=accept-new"* ]]
  if grep -q -- "UserKnownHostsFile=$HOME/.ssh/known_hosts" "$log/ssh"; then
    echo "used the operator's file"; return 1
  fi
  [ "$(cat "$HOME/.ssh/known_hosts")" = operator-known-hosts-line ]
  file=$(grep -o 'UserKnownHostsFile=[^ ]*' "$log/ssh" | head -1 | cut -d= -f2)
  [[ $file == "$TMPDIR"/* ]]
  [ ! -e "$file" ]
}

@test "start-at: starting at the include gathers facts on every host first, then refuses a run that names no host" {
  play --start-at-task "Install the named hosts"
  [ "$status" -ne 0 ]
  [[ "$output" == *"TASK [Gathering Facts]"*"UNREACHABLE"* ]]
  nothing_destructive
  # The stub ssh runs fact gathering on this machine.
  : >"$log/ssh"
  STUB_SSH=local play --start-at-task "Install the named hosts" -e ansible_python_interpreter="$(command -v python3)"
  [ "$status" -ne 0 ]
  [[ "$output" == *"No host is named"*"Nothing was contacted."* ]]
  [ ! -s "$log/robot" ]
  nothing_destructive
}

@test "start-at: naming a task inside the include runs nothing, on any host" {
  for task in "Jump into the installer" "Observe the server, read only" "Refuse before any change"; do
    : >"$log/ssh"
    play --start-at-task "$task" --limit host-1
    [[ "$output" == *"No matching task \"$task\" found. Note: --start-at-task can only follow static includes."* ]]
    nothing_destructive
    untouched
  done
}

@test "tags: --tags skips the whole include; --skip-tags runs it whole, the check for a named host first" {
  play --tags x --limit host-1
  untouched
  nothing_destructive
  play --skip-tags always
  refused_no_host
  play --tags untagged
  refused_no_host
  play --tags all --skip-tags x
  refused_no_host
}

@test "check changes nothing: the dry run reads the server, prints the plan with the kickstart, and writes nothing" {
  scenario host-1-rescue-with-signatures
  passphrase correct-horse-battery-staple
  before=$(snapshot)
  play --limit host-1 --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(snapshot)" = "$before" ]
  [ ! -s "$log/ssh-unexpected" ] || {
    echo "unexpected remote commands:"
    cat "$log/ssh-unexpected"; return 1
  }
  [ "$(wc -l <"$log/ssh")" -eq "$(yq -p json 'length' "$STUB_COMMANDS")" ]
  [[ "$output" == *'"device": "/dev/nvme1n1"'* ]]
  [[ "$output" == *"\"installer\": \"$tree_url\""* ]]
  [[ "$output" == *"ifname=inst0:00:00:5e:00:53:01 ip=$addr1::192.0.2.1:255.255.255.192:host-1:inst0:none nameserver=192.0.2.53 nameserver=192.0.2.54 systemd.gpt_auto=0"* ]]
  [[ "$output" == *"\"rootpw --iscrypted '*'\""* ]]
  [[ "$output" == *'"system_drives=(nvme-EXAMPLE_NVME_960GB_S0000001)"'* ]]
  [[ "$output" == *'"firmware=uefi"'* ]]
  [[ "$output" == *'"host_name=host-1"'* ]]
  [[ "$output" == *'"other_drives=(nvme-EXAMPLE_NVME_960GB_S0000002)"'* ]]
  [[ "$output" == *"luks_options='--encrypted --luks-version=luks2 --passphrase="*"<luks_passphrase, not shown>"* ]]
  [[ "$output" == *'"earlier_order=0004,0002"'* ]]
  [[ "$output" == *"listed by the clusters: ci, observability, production"* ]]
  [[ "$output" == *"signature on the system drive: LVM2_member on /dev/nvme1n1p3"* ]]
  [[ "$output" == *"volume group system on /dev/nvme1n1p3: destroyed"* ]]
  [[ "$output" == *"vms is declared on this drive: what it holds now is erased, and the storage role makes vms after the install"* ]]
  [[ "$output" == *"erased: nvme-EXAMPLE_NVME_960GB_S0000002 (/dev/nvme0n1)"* ]]
  [[ "$output" == *"Dry run: nothing was changed."* ]]
  [[ "$output" != *"correct-horse-battery-staple"* ]]
  nothing_destructive
}

@test "the kickstart carries the collection's autark8s key and repository; a test's repository and key take their place" {
  scenario host-1-rescue-with-signatures
  passphrase correct-horse-battery-staple
  play --limit host-1 --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"autark8s_key='-----BEGIN PGP PUBLIC KEY BLOCK-----"* ]]
  [[ "$output" == *'baseurl=https://rpm.autark8s.org/almalinux/$releasever/$basearch/'* ]]
  [[ "$output" == *'"gpgcheck=1"'*'"repo_gpgcheck=1"'* ]]
  echo "a key made for a test" >"$BATS_TEST_TMPDIR/test.key"
  play --limit host-1 --check -e autark8s_repo_url=http://192.0.2.80:8000 -e "autark8s_repo_key=$BATS_TEST_TMPDIR/test.key"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"autark8s_key='a key made for a test'"* ]]
  [[ "$output" == *'baseurl=http://192.0.2.80:8000/almalinux/$releasever/$basearch/'* ]]
  [[ "$output" != *"rpm.autark8s.org"* ]]
}

@test "the dry run of a host running its installed system with VMs passes: the root and mounts are information, the VMs a warning" {
  scenario host-1-installed
  passphrase correct-horse-battery-staple
  play --limit host-1 --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *'"refusals": []'* ]]
  [[ "$output" == *'"warnings": ['*"2 VMs run on the server (qemu-system-x86): the install ends them"* ]]
  [[ "$output" == *'"information": ['*"/ is /dev/mapper/system-root, a block device: the server runs an installed system"* ]]
  [[ "$output" == *'"information": ['*"/dev/nvme1n1p2 is mounted at /boot"* ]]
  [[ "$output" == *"Dry run: nothing was changed. To install host-1 despite the warning, answer yes or run again with --apply."* ]]
  [ ! -s "$log/ssh-unexpected" ]
  nothing_destructive
}

@test "the dry run prints every refusal together, under refusals" {
  scenario host-1-rescue '.kexec_disabled = true | .tools_missing = ["curl"]'
  passphrase correct-horse-battery-staple
  play --limit host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *'"refusals": ['*"G2 running system: curl isn't on the server"*"G2 running system: the kernel has kexec switched off: kernel.kexec_load_disabled is 1"*'"warnings": []'* ]]
  [[ "$output" == *"Nothing was changed."* ]]
  [ ! -s "$log/ssh-unexpected" ]
  nothing_destructive
}

@test "the dry run refuses a missing or invalid passphrase as the real run does" {
  scenario host-1-rescue
  play --limit host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"G4 target: the root is encrypted and luks_passphrase isn't set"* ]]
  passphrase "short-secret"
  play --limit host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"G4 target: luks_passphrase is shorter than 20 characters"* ]]
  [[ "$output" != *"short-secret"* ]]
  passphrase "correct-horse-battery-staple"
  play --limit host-1 -e luks_passphrase=short-secret
  [ "$status" -ne 0 ]
  [[ "$output" == *"G4 target: luks_passphrase is shorter than 20 characters"* ]]
  nothing_destructive
}

@test "a passphrase the install will make counts as set in the dry run only" {
  scenario host-1-rescue
  play --limit host-1 --check -e '{"install_passphrase_planned": ["host-1"]}'
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *'"refusals": []'* ]]
  play --limit host-1 -e '{"install_passphrase_planned": ["host-1"]}'
  [ "$status" -ne 0 ]
  [[ "$output" == *"G4 target: the root is encrypted and luks_passphrase isn't set"* ]]
  nothing_destructive
}

@test "the dry run of a server that booted with BIOS shows a kickstart for BIOS, with no change to boot entries" {
  scenario host-1-rescue '.firmware = "bios" | .boot_order = null'
  passphrase correct-horse-battery-staple
  play --limit host-1 --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *'"firmware=bios"'* ]]
  [[ "$output" != *"earlier_order="* ]]
  [[ "$output" != *"efibootmgr"* ]]
  [[ "$output" == *"Dry run: nothing was changed."* ]]
  nothing_destructive
}

@test "a tool's warning on stderr doesn't refuse the dry run: the observation runs without a pty" {
  scenario host-1-rescue-with-signatures '.stderr = {"pvs": "  WARNING: File descriptor 3 (pipe:[1]) leaked on pvs invocation.\n", "lsblk": "lsblk: warning\n"}'
  passphrase correct-horse-battery-staple
  play --limit host-1 --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"volume group system on /dev/nvme1n1p3: destroyed"* ]]
}

@test "the dry run of a mirrored host shows both target drives, and a kickstart that names both in the host file's order" {
  scenario_mirror
  play --limit host-2 --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ ! -s "$log/ssh-unexpected" ] || {
    echo "unexpected remote commands:"
    cat "$log/ssh-unexpected"; return 1
  }
  [[ "$output" == *'"targets"'* ]]
  [[ "$output" == *'"id": "ata-EXAMPLE_HDD_6TB_S0000001"'* ]]
  [[ "$output" == *'"device": "/dev/sdb"'* ]]
  [[ "$output" == *'"id": "ata-EXAMPLE_HDD_6TB_S0000002"'* ]]
  [[ "$output" == *'"device": "/dev/sda"'* ]]
  [[ "$output" == *'"system_drives=(ata-EXAMPLE_HDD_6TB_S0000001 ata-EXAMPLE_HDD_6TB_S0000002)"'* ]]
  [[ "$output" == *'"other_drives=()"'* ]]
  [[ "$output" == *"Dry run: nothing was changed."* ]]
  nothing_destructive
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

@test "a real run sends the kickstart to the server's memory, jumps, follows the install, and writes the new host's key to known_hosts" {
  scenario host-1-rescue
  passphrase "$sentinel"
  real_run
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ ! -s "$log/ssh-unexpected" ] || {
    echo "unexpected remote commands:"
    cat "$log/ssh-unexpected"; return 1
  }
  ks=$STUB_SERVER/ks.cfg
  grep -qx "rootpw --iscrypted '\*'" "$ks"
  grep -q '^sshpw --username=root --sshkey "ssh-' "$ks"
  grep -q '^sshkey --username=root "ssh-' "$ks"
  grep -qx -e '-----BEGIN OPENSSH PRIVATE KEY-----' "$ks"
  [[ $(cat "$ks") != *'@INSTALLER_HOST_KEY@'* ]]
  grep -qx "luks_options='--encrypted --luks-version=luks2 --passphrase=$sentinel'" "$ks"
  grep -qx 'system_drives=(nvme-EXAMPLE_NVME_960GB_S0000001)' "$ks"
  grep -qx 'earlier_order=0004,0002' "$ks"
  grep -qx 'logvol / --vgname=system --name=root --fstype=xfs --percent=100' "$ks"
  [ "$(wc -l <"$STUB_SERVER/prepare.args")" -eq 4 ]
  [ "$(sed -n 1p "$STUB_SERVER/prepare.args")" = "$tree_url" ]
  [ "$(sed -n 2p "$STUB_SERVER/prepare.args")" = "$(sha256_of "$web/os/images/pxeboot/vmlinuz")" ]
  [ "$(sed -n 3p "$STUB_SERVER/prepare.args")" = "$(sha256_of "$web/os/images/pxeboot/initrd.img")" ]
  [ "$(sed -n 4p "$STUB_SERVER/prepare.args")" = "ifname=inst0:00:00:5e:00:53:01 ip=$addr1::192.0.2.1:255.255.255.192:host-1:inst0:none nameserver=192.0.2.53 nameserver=192.0.2.54 systemd.gpt_auto=0" ]
  [ "$(cat "$STUB_SERVER/prepare.sh")" = "$(cat "$repo/ansible/ansible_collections/autark8s/host/roles/install/files/prepare-jump.sh")" ]
  [ "$(grep -c 'cat >ks.cpio' "$log/ssh")" -eq 1 ]
  [ -e "$STUB_SERVER/jumped" ]
  [ -e "$STUB_SERVER/released" ]
  [ ! -e "$STUB_SERVER/packages.cmd" ] || {
    echo "a package was installed on a server that has every tool:"
    cat "$STUB_SERVER/packages.cmd"; return 1
  }
  [ "$(cat "$HOME/.ssh/known_hosts")" = "operator-known-hosts-line
$addr1 ssh-ed25519 AAAAnewsystem" ]
  [[ "$output" == *"host-1 is installed, and its initramfs waits for the passphrase"*"autark8s host unlock host-1"* ]]
  [[ "$output" != *"$sentinel"* ]]
  [ ! -s "$log/robot" ]
  [ ! -s "$log/scp" ]
  [ ! -s "$log/sftp" ]
  if ls "$TMPDIR"/*.known_hosts* >/dev/null 2>&1; then
    echo "the run's known_hosts file is left"; return 1
  fi
}

@test "a real run on a mirrored host jumps with a kickstart that names every drive of the mirror" {
  scenario_mirror
  play --limit host-2 -e "luks_passphrase=$sentinel" -e install_installer_wait=1 \
    -e install_install_wait=1 -e install_reboot_wait=1 -e install_jump_poll=0.1
  [ "$status" -eq 0 ] || {
    echo "$output" | tail -n 30; return 1
  }
  grep -qx 'system_drives=(ata-EXAMPLE_HDD_6TB_S0000001 ata-EXAMPLE_HDD_6TB_S0000002)' "$STUB_SERVER/ks.cfg"
  [ -e "$STUB_SERVER/jumped" ]
  [ -e "$STUB_SERVER/released" ]
}

@test "secret never in output: at -vvvv --diff, the passphrase is in no output and in no file but the kickstart in the server's memory" {
  scenario host-1-rescue
  passphrase "$sentinel"
  real_run -vvvv --diff
  [ "$status" -eq 0 ] || {
    echo "$output" | tail -n 30; return 1
  }
  [[ "$output" != *"$sentinel"* ]]
  hits=$(grep -rlF -- "$sentinel" "$BATS_TEST_TMPDIR" | grep -v -e "^$fx/ansible/inventory/host_vars/" -e "^$STUB_SERVER/ks.cfg$" || true)
  [ -z "$hits" ] || {
    echo "the passphrase is in: $hits"; return 1
  }
  [[ "$output" != *"PRIVATE KEY"* ]]
  [[ "$output" != *"b3BlbnNzaC1rZXktdjE"* ]]
  keyhits=$(grep -rlF -- "b3BlbnNzaC1rZXktdjE" "$BATS_TEST_TMPDIR" | grep -v -e "^$STUB_SERVER/ks.cfg$" -e "^$STUB_SERVER/installer_key$" || true)
  [ -z "$keyhits" ] || {
    echo "a private key is in: $keyhits"; return 1
  }
  # The preparation runs in the playbook's process: no module is written to the controller's disk.
  sent=$(awk '/^TASK \[autark8s\.host\.install : Prepare the jump/ { on = 1; next } /^TASK \[/ { on = 0 } on' <<<"$output")
  [ -n "$sent" ]
  [[ "$sent" != *AnsiballZ* ]]
}

@test "a real run on a host with running VMs halts before any change, and says how to install all the same" {
  scenario host-1-installed
  passphrase "$sentinel"
  real_run
  not_installed
  [[ "$output" == *"2 VMs run on the server (qemu-system-x86): the install ends them. Nothing was changed. To install host-1 all the same, run autark8s host install host-1 --apply, or set autark8s_yes."* ]]
  [ ! -e "$STUB_SERVER/ks.cfg" ]
  nothing_destructive
}

@test "with autark8s_yes, a host running its installed system with VMs is installed" {
  scenario host-1-installed
  passphrase "$sentinel"
  real_run -e "$yes"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ -e "$STUB_SERVER/jumped" ]
  [ -e "$STUB_SERVER/released" ]
  [[ "$output" == *"host-1 is installed"* ]]
}

@test "autark8s_yes overrides no refusal: a kernel with kexec switched off is not installed" {
  scenario host-1-rescue '.kexec_disabled = true'
  passphrase "$sentinel"
  real_run -e "$yes"
  not_installed
  [[ "$output" == *"G2 running system: the kernel has kexec switched off: kernel.kexec_load_disabled is 1"*"Nothing was changed."* ]]
  nothing_destructive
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

@test "two hosts in one run are each installed, and each host's key is written to known_hosts" {
  two_hosts
  real_run_of host-1,host-2
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ ! -s "$log/ssh-unexpected" ] || {
    echo "unexpected remote commands:"
    cat "$log/ssh-unexpected"; return 1
  }
  for a in "$addr1" "$addr_mirror"; do
    [ -e "$STUB_HOSTS/$a/server/jumped" ]
    [ -e "$STUB_HOSTS/$a/server/released" ]
  done
  grep -qx 'system_drives=(nvme-EXAMPLE_NVME_960GB_S0000001)' "$STUB_HOSTS/$addr1/server/ks.cfg"
  grep -qx 'system_drives=(ata-EXAMPLE_HDD_6TB_S0000001 ata-EXAMPLE_HDD_6TB_S0000002)' "$STUB_HOSTS/$addr_mirror/server/ks.cfg"
  [ "$(sort "$HOME/.ssh/known_hosts")" = "$(printf '%s\n' "$addr1 ssh-ed25519 AAAAnewsystem" "$addr_mirror ssh-ed25519 AAAAnewsystem" operator-known-hosts-line | sort)" ]
  [[ "$output" == *"host-1 is installed"* ]]
  [[ "$output" == *"host-2 is installed"* ]]
  [[ "$output" != *"$sentinel"* ]]
  if ls "$TMPDIR"/*.known_hosts* "$TMPDIR"/*.install-log* >/dev/null 2>&1; then
    echo "a file of the run is left"; return 1
  fi
}

@test "a host that is refused leaves the other host of the run to be installed" {
  two_hosts '.kexec_disabled = true'
  real_run_of host-1,host-2
  only_host_2_installed
  [[ "$output" == *"the kernel has kexec switched off"* ]]
  [ ! -e "$STUB_HOSTS/$addr1/server/ks.cfg" ]
}

@test "a host that halts for its running VMs leaves the other host of the run to be installed" {
  two_hosts '.processes = ["qemu-kvm"]'
  real_run_of host-1,host-2
  only_host_2_installed
  [[ "$output" == *"1 VM runs on the server (qemu-kvm): the install ends it. Nothing was changed. To install host-1 all the same"* ]]
  [ ! -e "$STUB_HOSTS/$addr1/server/ks.cfg" ]
}

@test "a host whose install fails leaves the other host of the run to be installed" {
  two_hosts
  echo 'export STUB_INSTALL=failed' >"$STUB_HOSTS/$addr1/env"
  real_run_of host-1,host-2
  only_host_2_installed
  [[ "$output" == *"The install failed, and the server stays in the installer"* ]]
}

@test "a real run installs the packages of the missing tools first, with the server's package manager, and then jumps" {
  scenario host-1-rescue '.tools_missing = ["kexec", "curl"] | .package_managers = ["apt-get"]'
  passphrase "$sentinel"
  real_run
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"kexec, curl aren't on the server: the install adds kexec-tools, curl with apt-get"* ]]
  [ "$(wc -l <"$STUB_SERVER/packages.cmd")" -eq 1 ]
  [[ "$(cat "$STUB_SERVER/packages.cmd")" == "export DEBIAN_FRONTEND=noninteractive; apt-get update -q && apt-get install -y -q kexec-tools curl ||"* ]]
  [ ! -e "$STUB_SERVER/packages-after-kickstart" ]
  [ -e "$STUB_SERVER/jumped" ]
  rm -rf "$STUB_SERVER" && mkdir "$STUB_SERVER"
  scenario host-1-rescue '.tools_missing = ["sha256sum"] | .package_managers = ["dnf"]'
  # The first run wrote the installed system's key to known_hosts; this one starts from a rescue system.
  real_run -e install_accept_new_host_key=true
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$(cat "$STUB_SERVER/packages.cmd")" == "dnf install -y -q coreutils ||"* ]]
  [ -e "$STUB_SERVER/jumped" ]
}

@test "packages that can't be installed stop the run before the kickstart is sent, and the drives are left alone" {
  scenario host-1-rescue '.tools_missing = ["kexec"] | .package_managers = ["apt-get"]'
  passphrase "$sentinel"
  STUB_PACKAGES=fail real_run
  not_installed
  [[ "$output" == *"The jump was not prepared:"*"Unable to locate package kexec-tools"*"apt-get could not install kexec-tools"* ]]
  [[ "$output" == *"No drive of the server was erased. The running system may have got the packages the plan named."* ]]
  [ ! -e "$STUB_SERVER/ks.cfg" ]
  [ ! -e "$STUB_SERVER/jumped" ]
}

@test "the dry run of a server that lacks a tool names the packages in the plan and installs nothing" {
  scenario host-1-rescue '.tools_missing = ["kexec"] | .package_managers = ["apt-get"]'
  passphrase "$sentinel"
  play --limit host-1 --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"kexec isn't on the server: the install adds kexec-tools with apt-get"* ]]
  [ "$(wc -l <"$log/ssh")" -eq "$(yq -p json 'length' "$STUB_COMMANDS")" ]
  [ ! -e "$STUB_SERVER/packages.cmd" ]
  nothing_destructive
}

@test "a jump that can't be prepared leaves the drives alone: the kickstart is removed from the server, and nothing jumps" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_PREPARE=fail real_run
  not_installed
  [[ "$output" == *"The jump was not prepared: "*"The requested URL returned error: 404"* ]]
  [[ "$output" == *"No drive of the server was erased."* ]]
  [[ "$output" != *"the packages the plan named"* ]]
  [ -e "$STUB_SERVER/removed" ]
  [ ! -e "$STUB_SERVER/jumped" ]
}

@test "an installer that does not match the checksum the workstation read stops the run before the jump, with the folder removed" {
  scenario host-1-rescue
  passphrase "$sentinel"
  write_treeinfo "$(sha256_of "$web/os/images/pxeboot/vmlinuz")" "$(printf 'c%.0s' $(seq 64))"
  real_run
  not_installed
  [[ "$output" == *"install: images/pxeboot/initrd.img does not match the checksum the workstation read from $tree_url/.treeinfo"* ]]
  [[ "$output" == *"No drive of the server was erased."* ]]
  [ -e "$STUB_SERVER/removed" ]
  [ ! -e "$STUB_SERVER/fires" ]
  [ ! -e "$STUB_SERVER/jumped" ]
}

@test "a tree the workstation cannot read fails the dry run and the real run, naming its address, before anything is sent" {
  scenario host-1-rescue
  passphrase "$sentinel"
  for mode in --check ""; do
    : >"$log/ssh"
    real_run -e install_tree=http://127.0.0.1:9/os $mode
    not_installed
    [[ "$output" == *"The workstation cannot read http://127.0.0.1:9/os/.treeinfo: "*" The install checks the installer against it. Nothing was changed."* ]]
    [ ! -e "$STUB_SERVER/ks.cfg" ]
    nothing_destructive
  done
}

@test "a tree whose .treeinfo lacks a sum fails the dry run, naming the file" {
  scenario host-1-rescue
  passphrase "$sentinel"
  printf '[checksums]\nimages/pxeboot/vmlinuz = sha256:%s\n' "$(sha256_of "$web/os/images/pxeboot/vmlinuz")" >"$web/os/.treeinfo"
  real_run --check
  not_installed
  [[ "$output" == *"$tree_url/.treeinfo has no sha256 for images/pxeboot/initrd.img. Nothing was changed."* ]]
  nothing_destructive
}

@test "a jump that doesn't happen is cleaned up: the kickstart is removed with the folder, at once" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_JUMP=fail real_run
  not_installed
  [[ "$output" == *"The server did not jump. No drive of the server was erased."*"What happened: kexec: Nothing has been loaded!"* ]]
  [ -e "$STUB_SERVER/removed" ]
  rm "$STUB_SERVER/removed"
  # The connection ends as after a jump, but the old system still answers.
  rm -f "$STUB_SERVER/fires"
  STUB_JUMP=dropped real_run -e install_installer_wait=600
  not_installed
  [[ "$output" == *"The server did not jump"* ]]
  [ -e "$STUB_SERVER/removed" ]
  [[ "$output" != *"Wait for the installer's SSH server"* ]]
}

# jump_run [args]: a real run of host-1 with a wait the jump's rounds fit in.
jump_run() { real_run -e install_installer_wait=20 "$@"; }

@test "a refused jump heals: the play fires it again and installs" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_REFUSED_FIRES=1 jump_run
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(cat "$STUB_SERVER/fires")" = 2 ]
  [ -e "$STUB_SERVER/released" ]
  [ ! -e "$STUB_SERVER/removed" ]
}

@test "a jump refused every time is cleaned up, and the play says the server did not jump" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_REFUSED_FIRES=9 jump_run
  not_installed
  [[ "$output" == *"The server did not jump. No drive of the server was erased. The kickstart was removed from its memory. What happened: the jump was fired 3 times; each time the connection ended and the old system kept answering"* ]]
  [ -e "$STUB_SERVER/removed" ]
  [ "$(cat "$STUB_SERVER/fires")" = 3 ]
  [[ "$output" != *"Host key for autark8s-install has changed"* ]]
}

@test "a cleanup that never gets through names the command and what the memory holds" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_REFUSED_FIRES=9 STUB_CLEANUP=refuse jump_run -e install_installer_wait=2
  not_installed
  [[ "$output" == *'run "rm -rf /run/autark8s-install"'*"LUKS passphrase"* ]]
  [ ! -e "$STUB_SERVER/removed" ]
}

@test "a server that answers nothing is not called a jump or a failure to jump" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_JUMP=silent jump_run -e install_installer_wait=2
  not_installed
  [[ "$output" == *"Nothing answered at $addr1 within 2 seconds."*"cannot tell whether the server jumped"*'its memory holds the kickstart, with the host'*'run "rm -rf /run/autark8s-install" on it.'* ]]
  [[ "$output" != *"No drive of the server was erased"* ]]
}

@test "a server that restarted before the jump is not called a jump, and its memory no longer holds the kickstart" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_JUMP=restart jump_run
  not_installed
  [[ "$output" == *"The server restarted and did not jump into the installer: it answers with its old key and a new boot. It runs the system the install started from, and its memory no longer holds the kickstart. Run the install again."* ]]
  [[ "$output" != *"No drive of the server was erased"* ]]
  [ ! -e "$STUB_SERVER/removed" ]
}

@test "a system with a key this run does not hold is sent nothing, and the play cannot tell" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_INSTALLER_KEY="ssh-ed25519 AAAAstranger" jump_run -e install_installer_wait=2
  not_installed
  [[ "$output" == *"A system with a key this run does not hold answers at $addr1"*"Nothing was sent to it."*"cannot tell whether the server jumped"*"If the install started from a rescue system, the server may have restarted into the system on its drives"* ]]
  [ ! -e "$STUB_SERVER/released" ]
}

@test "a cleanup that kexec fails is a kickstart that could not be removed, after a failed preparation and after a refused jump" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_PREPARE=fail STUB_CLEANUP=fail real_run
  not_installed
  [[ "$output" == *"The jump was not prepared"*'The kickstart could not be removed: run "rm -rf /run/autark8s-install"'* ]]
  [ ! -e "$STUB_SERVER/removed" ]
  STUB_REFUSED_FIRES=9 STUB_CLEANUP=fail jump_run -e install_installer_wait=2
  not_installed
  [[ "$output" == *"The server did not jump."*'The kickstart could not be removed: run "rm -rf /run/autark8s-install"'* ]]
}

@test "a jump step that fails before it gives a verdict removes the kickstart and says the play cannot tell" {
  scenario host-1-rescue
  passphrase "$sentinel"
  jump_run -e install_jump_tries=0
  not_installed
  [[ "$output" == *"The jump's step failed before it gave a verdict: "*"This play cannot tell whether the server jumped: look at its console. The kickstart was removed from its memory."* ]]
  [ -e "$STUB_SERVER/removed" ]
  [ ! -e "$STUB_SERVER/fires" ]
}

@test "an installer that answers with the run's key and refuses the login stops the play, which says the drives may be erased" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_INSTALLER=refuse jump_run -e install_installer_wait=2
  not_installed
  [[ "$output" == *"The server jumped: the installer answers at $addr1 with this run's key, but refuses the login. The install may be running, and it erases the drives. Look at the server's console."* ]]
  [[ "$output" != *"No drive of the server was erased"* ]]
}

@test "the checks of the installer's and the new system's key hold when the environment turns host key checking off" {
  scenario host-1-rescue
  passphrase "$sentinel"
  ANSIBLE_HOST_KEY_CHECKING=False real_run
  [ "$status" -eq 0 ] || {
    echo "$output" | tail -n 30; return 1
  }
  [ ! -s "$log/ssh-unchecked" ] || {
    echo "unchecked after the jump:"
    cat "$log/ssh-unchecked"; return 1
  }
}

@test "a failed install is not rebooted: the installer's last lines are shown, without a line that holds the passphrase" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_INSTALL=failed STUB_LEAK=$sentinel STUB_QUOTED=another-form-of-it real_run -vvv
  not_installed
  [[ "$output" == *"The install failed, and the server stays in the installer."* ]]
  [[ "$output" == *"install: the drive nvme-GONE isn't on the server"* ]]
  [[ "$output" != *another-form-of-it* ]]
}

@test "an installer that is gone when the install has ended: the lines streamed until then are shown, without a line that holds the passphrase" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_INSTALL=gone STUB_LEAK=$sentinel STUB_QUOTED=another-form-of-it real_run -vvv
  not_installed
  [[ "$output" == *"The install ended and the installer no longer answers."* ]]
  [[ "$output" == *"Installing a-package-the-stream-saw"* ]]
  [[ "$output" != *another-form-of-it* ]]
}

@test "a connection the installer closes once the install has ended is tried again, and the install goes on" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_CLOSED_READS=1 STUB_CLOSED_KEY_READS=1 real_run -e install_read_wait=2
  [ "$status" -eq 0 ] || {
    echo "$output" | tail -n 30; return 1
  }
  [ -e "$STUB_SERVER/released" ]
}

@test "an installer that stops answering before its host key is read is not rebooted, and the lines streamed are shown" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_CLOSED_KEY_READS=99 STUB_LEAK=$sentinel real_run -vvv
  not_installed
  [[ "$output" == *"the installer stopped answering before the new system's host key was read"* ]]
  [[ "$output" == *"Installing a-package-the-stream-saw"* ]]
}

@test "an install that doesn't end by its deadline fails, and is not rebooted" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_INSTALL=never real_run
  not_installed
  [[ "$output" == *"The install had not ended after 1 seconds, and the server stays in the installer."* ]]
  [[ "$output" == *"Error: nothing provides a-package-the-tree-lacks"* ]]
  [[ "$output" != *"did not answer"* ]]
}

@test "an installer that ends without finishing fails the install at once, with the end of its log" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_INSTALL=terminated real_run -e install_install_wait=20
  not_installed
  [[ "$output" == *"The install failed, and the server stays in the installer."* ]]
  [[ "$output" == *"Unknown command: a-word-the-installer-rejects"* ]]
}

@test "an install that shows no host key for the new system is not rebooted" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_NEW_KEY=none real_run
  not_installed
  [[ "$output" == *"The installer holds no ed25519 host key for the new system."* ]]
}

@test "a reboot that cuts the connection of the release is not a failure: the new system's answer decides" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_RELEASE='cut' real_run
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ -e "$STUB_SERVER/released" ]
  [[ "$output" == *"host-1 is installed"* ]]
}

@test "a host whose key is in the operator's known_hosts is checked against it from the first connection, and installed" {
  scenario host-1-installed
  passphrase "$sentinel"
  printf '%s ssh-ed25519 AAAArunning\n' "$addr1" >>"$HOME/.ssh/known_hosts"
  real_run -e "$yes"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  if grep -q "StrictHostKeyChecking=accept-new" "$log/ssh"; then
    echo "a connection trusted the running system's key on first use:"
    cat "$log/ssh"; return 1
  fi
  [ -e "$STUB_SERVER/released" ]
  [ "$(cat "$HOME/.ssh/known_hosts")" = "operator-known-hosts-line
$addr1 ssh-ed25519 AAAAnewsystem" ]
}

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

@test "a host that answers with another key than the operator's known_hosts holds is refused before the observation, as a dry run too" {
  scenario host-1-installed
  passphrase "$sentinel"
  printf '%s ssh-ed25519 AAAAknown\n' "$addr1" >>"$HOME/.ssh/known_hosts"
  before=$(cat "$HOME/.ssh/known_hosts")
  real_run --check
  refused_for_key "$before"
  real_run -e "$yes"
  refused_for_key "$before"
}

@test "a host on another port than 22 is checked against the key known_hosts holds for [address]:port" {
  scenario host-1-installed
  passphrase "$sentinel"
  printf '[%s]:2222 ssh-ed25519 AAAAknown\n' "$addr1" >>"$HOME/.ssh/known_hosts"
  before=$(cat "$HOME/.ssh/known_hosts")
  real_run --check -e ansible_port=2222
  refused_for_key "$before" "[$addr1]:2222"
}

@test "a host on another port than 22 is not checked against a line for the bare address, and its new key is written for [address]:port" {
  scenario host-1-installed
  passphrase "$sentinel"
  printf '%s ssh-ed25519 AAAAknown\n' "$addr1" >>"$HOME/.ssh/known_hosts"
  real_run -e "$yes" -e ansible_port=2222
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$(cat "$log/ssh")" == *"StrictHostKeyChecking=accept-new"* ]]
  [ "$(cat "$HOME/.ssh/known_hosts")" = "operator-known-hosts-line
$addr1 ssh-ed25519 AAAAknown
[$addr1]:2222 ssh-ed25519 AAAAnewsystem" ]
}

@test "a certificate authority's line in known_hosts is not taken for the host's key" {
  scenario host-1-installed
  passphrase "$sentinel"
  printf '@cert-authority * ssh-ed25519 AAAAca\n' >>"$HOME/.ssh/known_hosts"
  real_run --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$(cat "$log/ssh")" == *"StrictHostKeyChecking=accept-new"* ]]
}

@test "a known_hosts line separated by a tab is the host's key" {
  scenario host-1-installed
  passphrase "$sentinel"
  printf '%s\tssh-ed25519 AAAArunning\n' "$addr1" >>"$HOME/.ssh/known_hosts"
  real_run --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  if grep -q "StrictHostKeyChecking=accept-new" "$log/ssh"; then
    echo "a connection trusted the running system's key on first use:"
    cat "$log/ssh"; return 1
  fi
}

@test "install_accept_new_host_key: a server in a rescue system is trusted on first use whatever key known_hosts holds, and installed" {
  scenario host-1-rescue
  passphrase "$sentinel"
  printf '%s ssh-ed25519 AAAAknown\n' "$addr1" >>"$HOME/.ssh/known_hosts"
  real_run -e install_accept_new_host_key=true
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$(cat "$log/ssh")" == *"StrictHostKeyChecking=accept-new"* ]]
  [ -e "$STUB_SERVER/released" ]
  [ "$(cat "$HOME/.ssh/known_hosts")" = "operator-known-hosts-line
$addr1 ssh-ed25519 AAAAnewsystem" ]
}

@test "a system that answers with another key after the reboot is refused, and known_hosts is left alone" {
  scenario host-1-rescue
  passphrase "$sentinel"
  STUB_SYSTEM_KEY="ssh-ed25519 AAAAsomethingelse" real_run
  [ "$status" -ne 0 ]
  [ -e "$STUB_SERVER/released" ]
  [[ "$output" == *"a provider's rescue system"*"did not answer in 1 seconds"* ]]
  [[ "$output" == *"Host key verification failed"* ]]
  [ "$(cat "$HOME/.ssh/known_hosts")" = operator-known-hosts-line ]
}

@test "an unencrypted root needs no passphrase: the kickstart has no LUKS option, and the system answers after the reboot" {
  scenario host-1-rescue
  yq -i '.storage.system.encrypted = false' "$fx/topology/hosts/host-1.yaml"
  STUB_ANSWERS=system real_run
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  grep -qx "luks_options=''" "$STUB_SERVER/ks.cfg"
  grep -qx 'encrypted=no' "$STUB_SERVER/ks.cfg"
  [[ "$output" == *"host-1 is installed, and its system answers"* ]]
  [[ "$output" != *"autark8s host unlock host-1"* ]]
}

@test "the jump refuses without this run's guard verdict, and with a warning the run was not told yes to" {
  cat >"$BATS_TEST_TMPDIR/jump.yml" <<EOF
- hosts: host-1
  gather_facts: false
  tasks:
    - ansible.builtin.include_role: { name: autark8s.host.install, tasks_from: jump }
EOF
  cd "$fx/ansible"
  for vars in '{}' '{"install_verdict": {"ok": false, "errors": ["G2 running system: x"], "warnings": [], "targets": []}, "install_kickstart_problems": []}' \
    '{"install_verdict": {"ok": true, "warnings": ["1 VM runs"], "targets": [{"id": "a", "device": "/dev/a"}]}, "install_kickstart_problems": []}' \
    '{"install_verdict": {"ok": true, "warnings": [], "targets": [{"id": "a", "device": "/dev/a"}]}}'; do
    capture_inventory "$BATS_FILE_TMPDIR/autark8s" "$fx" >"$fx/inventory/hosts.yaml" || return 1
    run ansible-playbook "$BATS_TEST_TMPDIR/jump.yml" -e "$vars"
    [ "$status" -ne 0 ] || {
      echo "jumped with $vars"; return 1
    }
    [[ "$output" == *"The jump runs only after this run's guard."* ]]
    untouched
  done
}
