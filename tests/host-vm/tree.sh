#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by the host VM test after vm.sh, with repo.sh: makes a copy of the repo that describes the test's VM.
# The caller sets root (the repo), cache (the test's cache folder) and HOST_VM_STATE.
#   make_tree <name> <git-ref|WORKTREE>  $HOST_VM_STATE/tree-<name>: the repo at that commit, or as it
#                                        is on disk (a checkout, or a plain copy of one), in which a
#                                        fixture replaces the topology's hosts,
#                                        clusters and vSwitches, the admins' keys and the SOPS files;
#                                        the fixture's autark8s.yaml, when it has one, is merged into the
#                                        tree's, each root it names being the stand-ins' certificate;
#                                        a variant other than uefi (vm.sh) brings its own host file
#   tree_standin_certificate             $HOST_VM_STATE/standin.crt, a throwaway certificate for the stand-ins of
#                                        tests/host-vm/verify, and standin.pem, it and its key; made once per state
#   tree_fixture <tree>                  the fixture that tree uses: its own commit's, or the working tree's
#   tree_vars <tree>                     prints the fixture's variables for that tree's playbooks, without a passphrase
#   tree_give_vars <tree> [name]         makes its standard input the host's variables of that name (run) for that tree's playbooks;
#                                        those of a name that sorts later win
#   tree_secrets <tree>                  the tree's SOPS file
#   tree_passphrase <tree>               the passphrase that file holds now
#   tree_env <command...>                runs a command with the repo's tools and no ANSIBLE_ variable of the caller's
#   tree_connection                      prints the variables that reach the VM's SSH through QEMU's port forward
#   tree_play <tree> <playbook> <log> [--apply]  that tree's playbook against the installed VM, through its `autark8s host` verb
#                                        (its autark8s-ansible in an older tree),
#                                        with the packages repo.sh built for that tree, when it built any
# A tree's one SOPS file holds the VM's passphrase, encrypted to a key made for this run
# ($HOST_VM_STATE/age.key), so the tree's scripts read it as they read a real host's. It is the only place that
# holds it: an install replaces it there. A tree made for a VM of a built image starts with the file that
# the image's install left ($HOST_VM_STATE/host.sops.yaml), or with $HOST_VM_PASSPHRASE when the image has none.

# shellcheck disable=SC2154 # set by the script that sources this file
# tree_collections <tree>: prints the folder of the collections that tree's list pins, installing them first. A list that
# still names Ansible Galaxy gets this checkout's collections, the same versions from GitHub, so that a run needs no Galaxy.
tree_collections() {
  local list=$1/ansible/requirements.yml collections log
  collections=$cache/collections/$(sha256sum <"$list" | cut -c1-16)
  if [[ ! -d $collections/ansible_collections ]]; then
    grep -q 'type: git' "$list" || list=$root/ansible/requirements.yml
    echo "host-vm: installing the Ansible collections of $1" >&2
    rm -rf "$collections.new.$$"
    log=$(mise -C "$HOST_VM_TOOLS" exec -- ansible-galaxy collection install --no-deps -r "$list" \
      -p "$collections.new.$$" 2>&1) \
      || vm_die "can't install the collections of $1: $log"
    mkdir -p "$cache/collections"
    mv -T "$collections.new.$$" "$collections" 2>/dev/null || rm -rf "$collections.new.$$"
  fi
  echo "$collections"
}

make_tree() {
  local name=$1 ref=$2 tree=$HOST_VM_STATE/tree-$1 file collections fixture recipient vars
  mkdir -p "$tree"
  if [[ $ref == WORKTREE ]]; then
    vm_repo_files "$root" \
      | while IFS= read -r -d '' file; do
        [[ ! -e $root/$file && ! -L $root/$file ]] || printf '%s\0' "$file"
      done | tar -C "$root" --null -T - -cf - | tar -C "$tree" -xf -
  else
    git -C "$root" archive "$ref" | tar -C "$tree" -xf -
  fi
  fixture=$(tree_fixture "$tree")
  rm -rf "$tree/topology/hosts" "$tree/topology/clusters" "$tree/topology/vswitches"
  cp -R "$fixture/topology/." "$tree/topology/"
  [[ $HOST_VM_VARIANT == uefi ]] || cp "$fixture/variants/$HOST_VM_VARIANT.yaml" "$tree/topology/hosts/$HOST_VM_NAME.yaml"
  # A tree from before the admins moved to the project file reads the first, a later one the second.
  mkdir -p "$tree/ansible/files" && cp "$HOST_VM_STATE/id_ed25519.pub" "$tree/ansible/files/admins.pub"
  [[ -f $tree/autark8s.yaml ]] || echo '{}' >"$tree/autark8s.yaml"
  K=$(cut -d' ' -f1,2 "$HOST_VM_STATE/id_ed25519.pub") mise -C "$HOST_VM_TOOLS" exec -- yq -i '.admins = {"host-vm": {"ssh_key": strenv(K)}}' "$tree/autark8s.yaml"
  if [[ -f $fixture/autark8s.yaml ]]; then
    tree_standin_certificate
    F=$fixture/autark8s.yaml mise -C "$HOST_VM_TOOLS" exec -- yq -i '. *= load(strenv(F))' "$tree/autark8s.yaml"
    while IFS= read -r file; do
      mkdir -p "$(dirname "$tree/$file")" && cp "$HOST_VM_STATE/standin.crt" "$tree/$file"
    done < <(mise -C "$HOST_VM_TOOLS" exec -- yq '.trust.roots // [] | .[]' "$fixture/autark8s.yaml")
  fi
  rm -f "$tree"/ansible/inventory/group_vars/*.sops.yaml "$tree"/ansible/inventory/host_vars/*.sops.yaml
  [[ -s $HOST_VM_STATE/age.key ]] || mise -C "$HOST_VM_TOOLS" exec -- age-keygen -o "$HOST_VM_STATE/age.key" 2>/dev/null
  recipient=$(mise -C "$HOST_VM_TOOLS" exec -- age-keygen -y "$HOST_VM_STATE/age.key")
  vars=ansible/inventory/host_vars/$HOST_VM_NAME.sops.yaml
  printf 'creation_rules:\n  - path_regex: ansible/inventory/host_vars/.*\\.sops\\.yaml$\n    age: %s\n' "$recipient" >"$tree/.sops.yaml"
  mkdir -p "$tree/ansible/inventory/host_vars"
  if [[ -s $HOST_VM_STATE/host.sops.yaml ]]; then
    cp "$HOST_VM_STATE/host.sops.yaml" "$tree/$vars"
  else
    echo "luks_passphrase: $HOST_VM_PASSPHRASE" \
      | mise -C "$HOST_VM_TOOLS" exec -- sops --config "$tree/.sops.yaml" encrypt --filename-override "$vars" \
        --input-type yaml --output-type yaml /dev/stdin >"$tree/$vars"
  fi
  collections=$(tree_collections "$tree")
  rm -rf "$tree/ansible/collections"
  ln -s "$collections" "$tree/ansible/collections"
}

tree_standin_certificate() {
  [[ ! -s $HOST_VM_STATE/standin.pem ]] || return 0
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=api-standin -days 2 \
    -addext subjectAltName=DNS:standin.host-vm.test \
    -keyout "$HOST_VM_STATE/standin.key" -out "$HOST_VM_STATE/standin.crt" 2>/dev/null \
    || vm_die "openssl can't make the stand-ins' certificate"
  cat "$HOST_VM_STATE/standin.crt" "$HOST_VM_STATE/standin.key" >"$HOST_VM_STATE/standin.pem"
}

tree_fixture() {
  if [[ -d $1/tests/host-vm/fixture/topology ]]; then
    echo "$1/tests/host-vm/fixture"
  else
    echo "$host_vm_dir/fixture"
  fi
}

# An older tree's fixture has a passphrase, and the one of this run is in the tree's SOPS file.
tree_vars() {
  sed '/^luks_passphrase:/d' "$(tree_fixture "$1")/vars.yml"
}

tree_give_vars() {
  local folder=$1/ansible/inventory/host_vars/$HOST_VM_NAME
  mkdir -p "$folder"
  cat >"$folder/${2:-run}.yml"
}

tree_secrets() {
  echo "$1/ansible/inventory/host_vars/$HOST_VM_NAME.sops.yaml"
}

tree_passphrase() {
  tree_env sops decrypt --extract '["luks_passphrase"]' "$(tree_secrets "$1")"
}

tree_env() {
  local name scrub=()
  while IFS= read -r name; do
    scrub+=(-u "$name")
  done < <(compgen -e | grep '^ANSIBLE_')
  env "${scrub[@]}" ANSIBLE_NOCOLOR=1 SOPS_AGE_KEY_FILE="$HOST_VM_STATE/age.key" \
    MISE_TRUSTED_CONFIG_PATHS="$HOST_VM_STATE:$HOST_VM_TOOLS" mise -C "$HOST_VM_TOOLS" exec -- "$@"
}

# tree_exec <tree> <name> <args...>: that tree's script <name> (autark8s-<name> in its tools tree, else scripts/<name>), with its tools first on PATH and the tree as the project.
# In a tree whose CLI has the host verbs, `ansible <playbook> <host>... [--apply] [--yes]` and `unlock` run as its `autark8s host` verbs.
tree_exec() {
  local tree=$1 name=$2
  shift 2
  if [[ ! -x $tree/autark8s-tools/bin/autark8s-ansible && ! -x $tree/scripts/ansible && -f $tree/cli/autark8s/cmd/host/play.go ]]; then
    case $name in
      ansible)
        tree_ansible "$tree" "$@"; return
        ;;
      unlock)
        tree_host "$tree" unlock "$@"; return
        ;;
    esac
  fi
  if [[ $name == prove-mirror && -f $tree/cli/internal/prove/mirror.sh ]]; then
    tree_host "$tree" prove mirror "$@"
    return
  fi
  tree_env bash -c '
    tree=$1 name=$2
    shift 2
    if [[ -x $tree/autark8s-tools/bin/autark8s-$name ]]; then
      PATH=$tree/autark8s-tools/bin:$PATH AUTARK8S_PROJECT=$tree exec "$tree/autark8s-tools/bin/autark8s-$name" "$@"
    fi
    AUTARK8S_PROJECT=$tree exec "$tree/scripts/$name" "$@"
  ' _ "$tree" "$name" "$@"
}

# tree_ansible <tree> <playbook> <host>... [--apply] [--yes]: the playbook through the tree's host verb; --yes
# goes, as --apply answers the warnings, and the storage playbook is part of configure.
tree_ansible() {
  local tree=$1 playbook=$2 verb args=()
  shift 2
  case $playbook in
    host | storage) verb=configure ;;
    install | update | reboot | wipe) verb=$playbook ;;
    *) vm_die "no host verb runs the playbook $playbook" ;;
  esac
  while (($#)); do
    [[ $1 == --yes ]] || args+=("$1")
    shift
  done
  tree_host "$tree" "$verb" "${args[@]}"
}

# tree_host <tree> <verb> <args...>: `autark8s host <verb>` of the tree's CLI, built once, on the tree as the project,
# with the tree's tools on PATH; stdin is no terminal, so a run without --apply is a dry run.
tree_host() {
  local tree=$1 bin=$HOST_VM_STATE/cli-${1##*/}
  shift
  if [[ ! -x $bin/autark8s ]]; then
    mkdir -p "$bin"
    tree_env go -C "$tree/cli" build -o "$bin/autark8s" ./autark8s >&2 || vm_die "can't build the CLI of $tree"
  fi
  tree_env bash -c 'PATH=$2:$PATH exec "$2/autark8s" --project "$1" host "${@:3}"' _ "$tree" "$bin" "$@" </dev/null
}

tree_connection() {
  cat <<VARS
ansible_port: $VM_PORT
ansible_ssh_private_key_file: $HOST_VM_STATE/id_ed25519
ansible_ssh_common_args: >-
  -F /dev/null -o HostName=127.0.0.1 -o IdentitiesOnly=yes -o IdentityAgent=none
  -o HostKeyAlias=$HOST_VM_NAME -o StrictHostKeyChecking=yes
  -o UserKnownHostsFile=$HOST_VM_STATE/known_hosts -o GlobalKnownHostsFile=/dev/null
VARS
}

tree_play() {
  local tree=$1 playbook=$2 log=$3
  shift 3
  {
    tree_vars "$tree"
    tree_connection
    repo_use "${tree##*/tree-}"
  } | tree_give_vars "$tree"
  tree_exec "$tree" ansible "$playbook" "$HOST_VM_NAME" "$@" >"$log" 2>&1
}
