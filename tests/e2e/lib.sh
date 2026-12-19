# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run: what a run needs and what it judges.
#   e2e_say <text>                  a progress line on stderr
#   e2e_die <text>                  a refusal: the run could not start
#   e2e_fail <step> <text>          a judgement that failed: "FAIL <step>: <text>", exit 1
#   e2e_wait <seconds> <cmd...>     runs a command until it succeeds, for at most that long
#   e2e_preflight                   refuses, saying what to do, when the dev platform is not ready
#   e2e_branch_label                the checked-out branch as one namespace label
#   e2e_namespace_name              a name for this run's namespace
#   e2e_leftovers                   names the namespaces of runs that are gone
#   e2e_judge_<step>                one step's judgement; each calls e2e_fail
# Set here: E2E_RUNS (where each run's pid file is) and E2E_BUCKET (the state's bucket).
# The caller sets E2E_NS (the namespace), E2E_ROOT (the repo), E2E_WORK (the run's folder), E2E_PROJECT (the copy of the
# fixture) and E2E_BREAK (a step to make fail, or empty).

e2e_say() {
  echo "e2e: $*" >&2
}

e2e_die() {
  echo "e2e: $*" >&2
  exit 1
}

e2e_fail() {
  echo "FAIL $1: $2" >&2
  exit 1
}

e2e_wait() {
  local seconds=$1 end
  shift
  end=$((SECONDS + seconds))
  until "$@" >/dev/null 2>&1; do
    ((SECONDS < end)) || return 1
    sleep 1
  done
}

E2E_DOC=docs/contributing/dev-platform-tests.md
E2E_RUNS=${XDG_RUNTIME_DIR:-/tmp}/autark8s-e2e
E2E_BUCKET=e2e-state
# The engine takes a namespace's name of at most 32 characters (protocol.MaxNamespaceName): `e2e-`, a label of 21, `-`, 6 hex.
E2E_LABEL_MAX=21

e2e_preflight() {
  local tool out
  command -v autark8s-dev >/dev/null || e2e_die "autark8s-dev is not installed: install the dev platform's package (dev-platform/README.md, \"Install it\")"
  for tool in go git ssh ssh-keygen curl jq yq age-keygen sops talosctl tofu; do
    command -v "$tool" >/dev/null || e2e_die "$tool is not on PATH: run mise install in the repo ($E2E_DOC)"
  done
  # `ca show` is the one request that opens the network daemon's socket, which a session older than its group cannot.
  if ! out=$(autark8s-dev ca show 2>&1); then
    e2e_die "the dev platform does not answer: $out
  Join the group and start a new login session ($E2E_DOC, \"A session older than its group\")"
  fi
}

# A branch as one label: lower-case letters, digits and hyphens, at most E2E_LABEL_MAX.
e2e_branch_label() {
  local branch label
  branch=$(git -C "$E2E_ROOT" rev-parse --abbrev-ref HEAD 2>/dev/null || true)
  label=$(tr '[:upper:]' '[:lower:]' <<<"${branch:-run}" | tr -c 'a-z0-9\n' '-' | sed -E 's/^-+//; s/-+$//; s/-+/-/g' | cut -c1-"$E2E_LABEL_MAX" | sed -E 's/-+$//')
  echo "${label:-run}"
}

e2e_namespace_name() {
  printf 'e2e-%s-%s\n' "$(e2e_branch_label)" "$(od -An -N3 -tx1 /dev/urandom | tr -d ' \n')"
}

# A namespace of a run that has no live process: a run that was killed, on a shared machine.
e2e_leftovers() {
  local name pid
  autark8s-dev namespace ls --json 2>/dev/null | jq -r '.namespaces[]?.name | select(startswith("e2e-"))' | while read -r name; do
    pid=$(cat "$E2E_RUNS/$name.pid" 2>/dev/null || true)
    if [[ -z $pid ]] || ! kill -0 "$pid" 2>/dev/null; then
      e2e_say "namespace $name is left over from a run that is gone: autark8s-dev namespace rm $name"
    fi
  done
}

# A service answers, by name and over the CA's trust, within the limit.
e2e_https_answers() {
  curl -fsS --max-time 5 -o /dev/null "$1"
}

# The namespace's service in full, as JSON.
e2e_service() {
  # shellcheck disable=SC2153 # E2E_NS is the caller's
  autark8s-dev service show "$1" --namespace "$E2E_NS" --json
}

# One field of the namespace's S3 service: .endpoint, .access_key.id or .access_key.secret.
e2e_s3() {
  e2e_service s3 | jq -r "$1"
}

# e2e_edit <file> <expected> <sed args...>: edits the file, and dies when <expected> is not in it afterwards.
e2e_edit() {
  local file=$1 expected=$2
  shift 2
  sed -i "$@" "$file"
  grep -qF -- "$expected" "$file" || e2e_die "the fixture's ${file#"$E2E_PROJECT"/} no longer has the text this run edits: it has no \"$expected\""
}

# The PEM block of the user's root, as `autark8s-dev ca show` prints it.
e2e_ca_pem() {
  autark8s-dev ca show | sed -n '/-----BEGIN CERTIFICATE-----/,/-----END CERTIFICATE-----/p'
}

# Trusted roots: the project names a file that holds the user's root, and its checks and sync accept it.
# --break trust names a root cut short, which the trust-roots check must refuse. The ConfigMap sync writes for trust-manager holds the root.
e2e_judge_trust() {
  local ca roots file written named=false
  ca=$(e2e_ca_pem)
  [[ -n $ca ]] || e2e_fail trust "autark8s-dev ca show printed no root"
  mkdir -p "$E2E_PROJECT/trust"
  if [[ $E2E_BREAK == trust ]]; then
    printf '%s\n' "$ca" | head -n 3 >"$E2E_PROJECT/trust/dev-platform-root.pem"
  else
    printf '%s\n' "$ca" >"$E2E_PROJECT/trust/dev-platform-root.pem"
  fi
  yq -i '.trust.roots = ["trust/dev-platform-root.pem"]' "$E2E_PROJECT/autark8s.yaml"
  git -C "$E2E_PROJECT" add -A
  autark8s check --root "$E2E_PROJECT" --only trust-roots >&2 || e2e_fail trust "the trust-roots check refused the project"
  autark8s --project "$E2E_PROJECT" cluster sync small --files-only >&2 || e2e_fail trust "cluster sync --files-only failed"
  roots=$(yq '(.trust.roots // [])[]' "$E2E_PROJECT/autark8s.yaml")
  while IFS= read -r file; do
    [[ -n $file ]] || continue
    if [[ $(cat "$E2E_PROJECT/$file") == "$ca" ]]; then
      named=true
    fi
  done <<<"$roots"
  [[ $named == true ]] || e2e_fail trust "trust.roots names no file that holds the user's root"
  written=$(yq -r '.data["roots.pem"]' "$E2E_PROJECT/kubernetes/small/controllers/generated/trust-roots.yaml" 2>/dev/null || true)
  [[ $written == "$ca" ]] || e2e_fail trust "the roots cluster sync wrote under kubernetes/ are not the user's root"
  e2e_say "trust: the project names the user's root, and sync wrote it under kubernetes/ byte for byte"
}

# The copy of the fixture, with its state kept in the namespace's bucket. The fixture's own test key decrypts its secrets.
e2e_make_project() {
  local endpoint p=$E2E_PROJECT modules
  mkdir -p "$p"
  cp -a "$E2E_ROOT/fixture-projects/small/." "$p/"
  git -C "$p" init -q
  export SOPS_AGE_KEY_FILE=$p/age.key
  export AUTARK8S_PLATFORM=$E2E_ROOT/kubernetes
  autark8s-dev bucket add "$E2E_BUCKET" --namespace "$E2E_NS" >/dev/null
  endpoint=$(e2e_s3 .endpoint)
  # The root names the modules relative to itself, and its backend the bucket: both point at this run.
  modules=$(realpath --relative-to="$p/tofu/clusters/small" "$E2E_ROOT/tofu/modules")
  e2e_edit "$p/tofu/clusters/small/main.tf" "$modules/cluster" -e "s#\(\.\./\)\{5\}tofu/modules#$modules#"
  e2e_edit "$p/tofu/clusters/small/versions.tf" "\"$E2E_BUCKET\"" -e "s#bucket  *= \".*\"#bucket                      = \"$E2E_BUCKET\"#"
  e2e_edit "$p/tofu/clusters/small/versions.tf" "$endpoint" -e "s#endpoints  *= .*#endpoints                   = { s3 = \"$endpoint\" }#"
  e2e_edit "$p/tofu/clusters/small/versions.tf" '"us-east-1"' -e "s#region  *= \"region-1\"#region                      = \"us-east-1\"#"
  E2E_S3_ID=$(e2e_s3 .access_key.id) E2E_S3_SECRET=$(e2e_s3 .access_key.secret) EDITOR="$E2E_ROOT/tests/e2e/fill-backend" \
    sops edit "$p/tofu/clusters/small/backend.sops.yaml" >/dev/null || e2e_die "the state's credentials were not filled in"
  git -C "$p" add -A
}

# The state's bucket: tofu keeps the cluster's state in the namespace's S3 store, and an object lands there.
e2e_judge_state() {
  local endpoint id secret objects bucket=$E2E_BUCKET
  endpoint=$(e2e_s3 .endpoint)
  id=$(e2e_s3 .access_key.id)
  secret=$(e2e_s3 .access_key.secret)
  if [[ $E2E_BREAK == state ]]; then
    autark8s-dev service stop s3 --namespace "$E2E_NS" >/dev/null
  fi
  e2e_wait 60 e2e_https_answers "$endpoint/" || true
  local tofu=(autark8s --project "$E2E_PROJECT" tofu clusters/small --)
  export TF_PLUGIN_CACHE_DIR=${TF_PLUGIN_CACHE_DIR:-$E2E_ROOT/.cache/tofu-providers}
  mkdir -p "$TF_PLUGIN_CACHE_DIR"
  "${tofu[@]}" init -input=false -no-color >"$E2E_WORK/tofu-init.log" 2>&1 || {
    tail -n 15 "$E2E_WORK/tofu-init.log" >&2
    e2e_fail state "tofu init could not reach the state's bucket"
  }
  "${tofu[@]}" workspace new e2e -no-color >"$E2E_WORK/tofu-workspace.log" 2>&1 || {
    tail -n 15 "$E2E_WORK/tofu-workspace.log" >&2
    e2e_fail state "tofu could not write its state to the bucket"
  }
  "${tofu[@]}" state list -no-color >/dev/null 2>&1 || e2e_fail state "tofu state list failed"
  objects=$(printf 'user = "%s:%s"\n' "$id" "$secret" | curl -fsS --max-time 10 -K - --aws-sigv4 "aws:amz:us-east-1:s3" "$endpoint/$bucket?list-type=2") \
    || e2e_fail state "the bucket cannot be listed"
  grep -q '<Key>' <<<"$objects" || e2e_fail state "no object is in the bucket"
  e2e_say "state: tofu wrote its state to $bucket"
}

# The repository: the copy goes to the namespace's Git service with the adopter's commands and reads back the same.
e2e_judge_repository() {
  local svc address known pushed read key=$E2E_WORK/git-key
  ssh-keygen -q -t ed25519 -N '' -C e2e -f "$key"
  autark8s-dev git-key add e2e --namespace "$E2E_NS" --key "$key.pub" --access write >/dev/null
  autark8s-dev repo add small --namespace "$E2E_NS" >/dev/null
  if [[ $E2E_BREAK == repository ]]; then
    autark8s-dev service stop git --namespace "$E2E_NS" >/dev/null
  fi
  svc=$(e2e_service git)
  address=$(jq -r .address <<<"$svc")
  known=$(jq -r .known_hosts <<<"$svc")
  e2e_wait 60 ssh-keyscan -p "${address##*:}" "${address%:*}" || true
  autark8s --project "$E2E_PROJECT" repo set "ssh://git@$address/small.git" --apply >&2 \
    || e2e_fail repository "repo set could not fetch the Git service's host keys"
  [[ $(yq '.repo.known_hosts[]' "$E2E_PROJECT/autark8s.yaml") == *"$known"* ]] \
    || e2e_fail repository "repo.known_hosts does not hold the Git service's key"
  yq '.repo.known_hosts[]' "$E2E_PROJECT/autark8s.yaml" >"$E2E_WORK/known_hosts"
  export GIT_SSH_COMMAND="ssh -i $key -o IdentitiesOnly=yes -o UserKnownHostsFile=$E2E_WORK/known_hosts -o StrictHostKeyChecking=yes -o BatchMode=yes"
  git -C "$E2E_PROJECT" add -A
  git -C "$E2E_PROJECT" -c user.name=e2e -c user.email=e2e@example.invalid commit -q -m "the project under test"
  git -C "$E2E_PROJECT" push -q "ssh://git@$address/small.git" HEAD:refs/heads/main \
    || e2e_fail repository "the project could not be pushed to the Git service"
  pushed=$(git -C "$E2E_PROJECT" rev-parse HEAD)
  git clone -q "ssh://git@$address/small.git" "$E2E_WORK/readback" || e2e_fail repository "the repository could not be cloned"
  read=$(git -C "$E2E_WORK/readback" rev-parse HEAD)
  [[ $read == "$pushed" ]] || e2e_fail repository "the clone is at $read, not at what was pushed ($pushed)"
  e2e_say "repository: pushed and read back at ${pushed:0:12}"
}

# The issuer: its discovery document answers over a certificate the user's root signed, with the system's trust.
e2e_judge_issuer() {
  local issuer doc
  if [[ $E2E_BREAK == issuer ]]; then
    autark8s-dev service stop oidc --namespace "$E2E_NS" >/dev/null
  fi
  issuer=$(e2e_service oidc | jq -r .issuer)
  e2e_wait 60 e2e_https_answers "$issuer/.well-known/openid-configuration" || true
  doc=$(curl -fsS --max-time 10 "$issuer/.well-known/openid-configuration") \
    || e2e_fail issuer "the discovery document does not answer, or its certificate is not trusted by the system"
  [[ $(jq -r .issuer <<<"$doc") == "$issuer" ]] || e2e_fail issuer "the discovery document names another issuer"
  e2e_say "issuer: $issuer answers over the user's root"
}

# ---- the host stage ----
# Set here: E2E_HOME (the HOME of the adopter's commands), E2E_HOST_NAME (the host's name in the project), E2E_HOST_ADDRESS.
# The caller sets E2E_GATEWAY (the namespace's gateway with its prefix) and E2E_HOST_BREAK (a step to make fail, or empty).
E2E_HOST_NAME=small-host
E2E_HOST_MEMORY_MIB=${E2E_HOST_MEMORY_MIB:-10240}
E2E_HOST_DISK_GIB=${E2E_HOST_DISK_GIB:-16}

# e2e_gateway <stage>: a gateway no namespace of this workstation holds, with the address the host takes.
# The host stage's namespace sits in a documentation range, as docs/contributing/dev-platform-tests.md says a namespace with a host must:
# a /28 of one of the three, 16 to a /24. Sets E2E_GATEWAY, and E2E_HOST_ADDRESS for the host stage.
e2e_gateway() {
  local prefixes=(192.0.2 198.51.100 203.0.113) prefix base
  if [[ $1 == host ]]; then
    prefix=${prefixes[RANDOM % 3]}
    base=$((RANDOM % 16 * 16))
    E2E_GATEWAY="$prefix.$((base + 1))/28"
    E2E_HOST_ADDRESS="$prefix.$((base + 5))"
  else
    E2E_GATEWAY="10.$((RANDOM % 100 + 130)).$((RANDOM % 250 + 1)).1/24"
  fi
}

# Refuses, before anything is made, a machine the host stage cannot run on.
e2e_host_preflight() {
  local tool free state
  for tool in ansible-galaxy autark8s-ansible virsh openssl ssh-keyscan; do
    command -v "$tool" >/dev/null || e2e_die "$tool is not on PATH: run mise install in the repo ($E2E_DOC)"
  done
  # The usage text says what this build of the dev platform can do.
  [[ $(autark8s-dev 2>&1) == *"server create --namespace"*"--ssh-key"* ]] \
    || e2e_die "this dev platform cannot make a server the host stage needs: install the current autark8s-dev package (dev-platform/README.md, \"Install it\")"
  free=$(awk '/^MemAvailable:/ { print int($2 / 1024) }' /proc/meminfo)
  ((free >= E2E_HOST_MEMORY_MIB)) \
    || e2e_die "the host stage's server needs ${E2E_HOST_MEMORY_MIB} MiB of free memory and this machine has ${free} MiB: stop other VMs or wait (free -m)"
  state=${XDG_STATE_HOME:-$HOME/.local/state}
  [[ -d $state ]] || state=$HOME
  free=$(df --output=avail -BG "$state" | awk 'NR == 2 { print int($1) }')
  ((free >= E2E_HOST_DISK_GIB)) \
    || e2e_die "the host stage's server needs ${E2E_HOST_DISK_GIB} GiB of free disk under $state and this machine has ${free} GiB: free some (df -h $state)"
}

# e2e_adopter <command...>: runs a command as an adopter on this machine, with a home of its own: the known_hosts line an install
# writes and the SSH key the run made stay out of the user's ~/.ssh. Mise keeps the user's tools.
e2e_adopter() {
  env HOME="$E2E_HOME" PATH="$E2E_WORK/ssh-bin:$PATH" \
    MISE_DATA_DIR="${MISE_DATA_DIR:-$HOME/.local/share/mise}" MISE_CACHE_DIR="${MISE_CACHE_DIR:-$HOME/.cache/mise}" \
    MISE_CONFIG_DIR="${MISE_CONFIG_DIR:-$HOME/.config/mise}" MISE_STATE_DIR="${MISE_STATE_DIR:-$HOME/.local/state/mise}" \
    ANSIBLE_SSH_CONTROL_PATH_DIR="$E2E_RUNS/cp-$E2E_NS" "$@"
}

# e2e_project <command...>: an adopter's command in the copy.
e2e_project() {
  (cd "$E2E_PROJECT" && e2e_adopter "$@")
}

# e2e_host_ssh <command>: a command on the host as root, over the run's own SSH settings.
e2e_host_ssh() {
  e2e_adopter ssh "root@$E2E_HOST_ADDRESS" "$@"
}

# e2e_step <name> <log> <command...>: runs a step, says how long it took, and fails with the log's tail when it does.
e2e_step() {
  local name=$1 log=$2 start=$SECONDS
  shift 2
  e2e_say "$name: running (log $log)"
  "$@" >"$log" 2>&1 || {
    tail -n 25 "$log" >&2
    e2e_fail "$name" "the command failed (log $log)"
  }
  e2e_say "$name: $((SECONDS - start)) s"
}

# The server's description: the fixture's host, on the drive type this QEMU can make.
e2e_host_description() {
  jq --arg type "$fast_drive" '.drives[0].type = $type' "$E2E_ROOT/tests/e2e/host-server.json" >"$E2E_WORK/server.json"
}

# The adopter's home, the run's SSH key and the ssh the adopter's commands find first: it reads the run's own settings and known_hosts.
e2e_host_home() {
  E2E_HOME=$E2E_WORK/home
  mkdir -p "$E2E_HOME/.ssh" "$E2E_WORK/ssh-bin" "$E2E_RUNS/cp-$E2E_NS"
  chmod 700 "$E2E_HOME/.ssh"
  ssh-keygen -q -t ed25519 -N '' -C e2e -f "$E2E_WORK/host-key"
  cat >"$E2E_HOME/.ssh/config" <<CONFIG
Host *
  IdentityFile $E2E_WORK/host-key
  IdentitiesOnly yes
  UserKnownHostsFile $E2E_HOME/.ssh/known_hosts
  StrictHostKeyChecking accept-new
  BatchMode yes
CONFIG
  local tool
  for tool in ssh scp sftp; do
    printf '#!/bin/sh\nexec %s -F %s "$@"\n' "$(command -v "$tool")" "$E2E_HOME/.ssh/config" >"$E2E_WORK/ssh-bin/$tool"
    chmod +x "$E2E_WORK/ssh-bin/$tool"
  done
}

# E2E_WORK/adopter <command...>: a command in the copy with the run's home, as the run runs its own; --keep prints it.
e2e_host_adopter_script() {
  {
    echo '#!/bin/sh'
    printf 'cd %q || exit 1\n' "$E2E_PROJECT"
    printf 'exec env HOME=%q PATH=%q SOPS_AGE_KEY_FILE=%q AUTARK8S_PLATFORM=%q ANSIBLE_SSH_CONTROL_PATH_DIR=%q \\\n' \
      "$E2E_HOME" "$E2E_WORK/ssh-bin:$PATH" "$SOPS_AGE_KEY_FILE" "$AUTARK8S_PLATFORM" "$E2E_RUNS/cp-$E2E_NS"
    printf '  MISE_DATA_DIR=%q MISE_CACHE_DIR=%q MISE_CONFIG_DIR=%q MISE_STATE_DIR=%q "$@"\n' \
      "${MISE_DATA_DIR:-$HOME/.local/share/mise}" "${MISE_CACHE_DIR:-$HOME/.cache/mise}" "${MISE_CONFIG_DIR:-$HOME/.config/mise}" "${MISE_STATE_DIR:-$HOME/.local/state/mise}"
  } >"$E2E_WORK/adopter"
  chmod +x "$E2E_WORK/adopter"
}

# The copy made ready for a host: the collection from this tree, an admin whose key the run holds, the namespace's resolver and
# the root the project trusts (--break trust names another root, one the namespace's services were not signed by).
e2e_host_project() {
  local tarball p=$E2E_PROJECT gateway=${E2E_GATEWAY%/*}
  local root=$p/trust/dev-platform-root.pem
  ansible-galaxy collection build "$E2E_ROOT/ansible/ansible_collections/autark8s/host" --output-path "$E2E_WORK/dist" --force >"$E2E_WORK/collection-build.log" 2>&1 \
    || e2e_fail install "the host collection did not build (log $E2E_WORK/collection-build.log)"
  tarball=$E2E_WORK/dist/autark8s-host-0.0.0.tar.gz
  [[ -f $tarball ]] || e2e_fail install "the host collection's tarball is not at $tarball"
  e2e_edit "$p/ansible/requirements.yml" "$tarball" -e "s#^  - name: .*autark8s-host-0.0.0.tar.gz#  - name: $tarball#"
  e2e_step "ansible-deps" "$E2E_WORK/ansible-deps.log" e2e_project ansible-galaxy collection install -r ansible/requirements.yml -p ansible/collections
  e2e_project autark8s admin add e2e --ssh "$E2E_WORK/host-key.pub" >&2
  yq -i ".dns.default.host.primary = \"$gateway\" | .dns.default.host.secondary = \"$gateway\"" "$p/autark8s.yaml"
  if [[ $E2E_HOST_BREAK == trust ]]; then
    openssl req -x509 -newkey ed25519 -nodes -subj /CN=e2e-other-root -days 1 -keyout "$E2E_WORK/other-root.key" -out "$root" 2>/dev/null
  fi
  git -C "$p" add -A
}

# The server, from the fixture's host: its description, Debian's cloud image, the run's key; and SSH to it as an adopter's first connection.
e2e_host_server() {
  local image module=$E2E_ROOT/dev-platform cache=${XDG_CACHE_HOME:-$HOME/.cache}/autark8s-e2e
  say() { e2e_say "$@"; }
  # shellcheck source=dev-platform/tests/lib/image.sh
  source "$module/tests/lib/image.sh"
  e2e_host_description
  image=$(fetch_debian) || e2e_die "Debian's cloud image could not be fetched"
  autark8s-dev server create --namespace "$E2E_NS" --name "$E2E_HOST_NAME" --description "$E2E_WORK/server.json" --image "$image" \
    --address "$E2E_HOST_ADDRESS" --ssh-key "$E2E_WORK/host-key.pub" >/dev/null || e2e_die "the server could not be made"
  e2e_wait 180 e2e_host_ssh true || e2e_die "the server does not answer on SSH at $E2E_HOST_ADDRESS"
}

# The host file: the fixture's, at the server's address, with what the server has in place of its stand-ins.
e2e_host_describe() {
  local p=$E2E_PROJECT file=topology/hosts/$E2E_HOST_NAME.yaml drive pool
  yq -i ".address = \"$E2E_HOST_ADDRESS\" | .libvirt_uri = \"qemu+ssh://root@$E2E_HOST_ADDRESS/system\"" "$p/$file"
  # The first pull writes the hardware and refuses the CPU pools; the server's CPUs go into the pool, and the second must match.
  e2e_project autark8s host pull "$E2E_HOST_NAME" >/dev/null 2>&1 || true
  pool=$(seq -s, 0 $(($(e2e_host_ssh nproc) - 1)))
  drive=$(yq '.hardware.drives[0].id' "$p/$file")
  [[ $drive == nvme-* || $drive == ata-* || $drive == scsi-* ]] || e2e_fail describe "autark8s host pull read no drive from the server"
  yq -i ".cpus.shared = [$pool] | .storage.system.on = \"$drive\" | .storage.volume_groups.vms.on = \"$drive\"" "$p/$file"
  e2e_project autark8s host pull "$E2E_HOST_NAME" >&2 || e2e_fail describe "autark8s host pull does not match the server to the host file"
  e2e_project autark8s check --only topology-schema --only host-capacity >&2 || e2e_fail describe "the host file fails its checks"
  git -C "$p" add -A
}

# The SSH key the install recorded for the host, as its known_hosts line holds it.
e2e_recorded_key() {
  awk -v a="$E2E_HOST_ADDRESS" '$1 == a && $2 == "ssh-ed25519" { print $3 }' "$E2E_HOME/.ssh/known_hosts"
}

# The ED25519 key the host's SSH serves.
e2e_served_key() {
  e2e_adopter ssh-keyscan -t ed25519 "$E2E_HOST_ADDRESS" 2>/dev/null | awk '$2 == "ssh-ed25519" { print $3 }'
}

e2e_serves_key() {
  [[ $(e2e_served_key) == "$1" ]]
}

# Install: the host answers on SSH as the installed system, with the key the install recorded, and its volume groups are on LUKS.
# --break install records another key for the host.
e2e_judge_install() {
  local recorded vg vgs pvs
  recorded=$(e2e_recorded_key)
  [[ -n $recorded ]] || e2e_fail install "the install recorded no ED25519 key for $E2E_HOST_ADDRESS in known_hosts"
  if [[ $E2E_HOST_BREAK == install ]]; then
    ssh-keygen -q -t ed25519 -N '' -f "$E2E_WORK/other-host-key"
    sed -i "s#ssh-ed25519 $recorded#ssh-ed25519 $(awk '{ print $2 }' "$E2E_WORK/other-host-key.pub")#" "$E2E_HOME/.ssh/known_hosts"
    recorded=$(e2e_recorded_key)
  fi
  # The system's own SSH starts a while after the unlock, so the key it serves is waited for.
  e2e_wait 90 e2e_serves_key "$recorded" || e2e_fail install "the host serves $(e2e_served_key), not the key the install recorded"
  [[ $(e2e_host_ssh '. /etc/os-release && echo "$ID"') == almalinux ]] || e2e_fail install "the host does not answer as the installed system (AlmaLinux)"
  vgs=$(yq '(select(.storage.system.encrypted == true) | "system"), (.storage.volume_groups | to_entries | .[] | select(.value.encrypted == true) | .key)' \
    "$E2E_PROJECT/topology/hosts/$E2E_HOST_NAME.yaml")
  [[ -n $vgs ]] || e2e_fail install "the host file declares no encrypted volume group"
  while IFS= read -r vg; do
    pvs=$(e2e_host_ssh "pvs --noheadings -o pv_name -S vg_name=$vg")
    [[ $pvs == */dev/mapper/luks-* ]] || e2e_fail install "volume group $vg is not on encrypted storage: $pvs"
  done <<<"$vgs"
  e2e_say "install: the host answers as AlmaLinux with the recorded key, and its volume groups ($(tr '\n' ' ' <<<"$vgs")) are on LUKS"
}

# Configure: a second run reports no change. --break configure stops a service the setup keeps running, which the run puts back.
e2e_judge_configure() {
  local log=$E2E_WORK/configure-again.log changed
  if [[ $E2E_HOST_BREAK == configure ]]; then
    e2e_host_ssh systemctl stop chronyd
  fi
  e2e_step "configure again" "$log" e2e_project autark8s host configure "$E2E_HOST_NAME" --apply
  changed=$(sed -En "s/^$E2E_HOST_NAME +:.* changed=([0-9]+) .*/\1/p" "$log")
  [[ -n $changed ]] || e2e_fail configure "the second run printed no recap"
  [[ $changed == 0 ]] || e2e_fail configure "a second configure changed $changed tasks"
  e2e_say "configure: a second run changed nothing"
}

# Trust: the host reaches the namespace's S3 service over HTTPS, the certificate checked against its trust store, which `host configure`
# filled from trust.roots. An HTTP answer of any code counts: the request is unsigned.
e2e_judge_trust_host() {
  local endpoint
  endpoint=$(e2e_s3 .endpoint)
  e2e_host_ssh "curl -sS --max-time 20 -o /dev/null $endpoint/" 2>"$E2E_WORK/host-curl.err" \
    || e2e_fail trust "the host did not reach $endpoint over HTTPS: $(head -n 1 "$E2E_WORK/host-curl.err")"
  e2e_say "trust: the host reached $endpoint with the certificate checked"
}

# VMs: libvirt answers the project's libvirt_uri, over SSH with the host key the run recorded, and each volume group of the host file exists.
# --break vms stops libvirt's daemons and sockets. The provider cannot stand in: it reads the user's own ~/.ssh/known_hosts.
e2e_judge_vms() {
  local uri vg answer
  if [[ $E2E_HOST_BREAK == vms ]]; then
    e2e_host_ssh "systemctl stop 'virtproxyd*' 'virtqemud*'"
  fi
  uri=$(yq .libvirt_uri "$E2E_PROJECT/topology/hosts/$E2E_HOST_NAME.yaml")
  answer=$(e2e_adopter virsh -c "$uri?proxy=native&no_tty=1&keyfile=$E2E_WORK/host-key&known_hosts=$E2E_HOME/.ssh/known_hosts&known_hosts_verify=normal" uri 2>&1) \
    || e2e_fail vms "libvirt does not answer at $uri: ${answer##*$'\n'}"
  for vg in $(yq '.storage.volume_groups | keys | .[]' "$E2E_PROJECT/topology/hosts/$E2E_HOST_NAME.yaml"); do
    e2e_host_ssh "vgs --noheadings -o vg_name $vg" >/dev/null 2>&1 || e2e_fail vms "the volume group $vg does not exist on the host"
  done
  e2e_say "vms: libvirt answers at $uri and the volume groups exist"
}

# The host stage, after the services: server, host file, install, unlock, configure, and what each judges.
e2e_host_stage() {
  e2e_host_home
  e2e_host_adopter_script
  e2e_host_project
  e2e_host_server
  e2e_host_describe
  e2e_step "install" "$E2E_WORK/install.log" e2e_project autark8s host install "$E2E_HOST_NAME" --apply -- \
    -e 'install_installer_args=console=ttyS0,115200n8' -e '{"install_system_args": "console=tty0 console=ttyS0,115200n8"}'
  e2e_step "unlock" "$E2E_WORK/unlock.log" e2e_project autark8s host unlock "$E2E_HOST_NAME"
  e2e_wait 300 e2e_host_ssh true || e2e_fail install "the installed system does not answer on SSH after the unlock"
  e2e_judge_install
  e2e_step "configure" "$E2E_WORK/configure.log" e2e_project autark8s host configure "$E2E_HOST_NAME" --apply
  e2e_judge_configure
  e2e_judge_trust_host
  e2e_judge_vms
}
