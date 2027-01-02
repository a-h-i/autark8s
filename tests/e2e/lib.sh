# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run: what a run needs and what it judges.
#   e2e_say <text>                  a progress line on stderr
#   e2e_die <text>                  a refusal: the run could not start
#   e2e_fail <step> <text>          a judgement that failed: "FAIL <step>: <text>", exit 1
#   e2e_wait <seconds> <cmd...>     runs a command until it succeeds, for at most that long
#   e2e_preflight                   refuses, saying what to do, when the dev platform or a tool is not ready
#   e2e_broken <stage:step>         true when this run was asked to make that step fail
#   e2e_branch_label                the checked-out branch as one namespace label
#   e2e_namespace_name              a name for this run's namespace
#   e2e_leftovers                   removes what killed runs left, and names the namespaces of other runs that are gone
#   e2e_judge_<step>                one step's judgement; each calls e2e_fail
# Set here: E2E_RUNS (where each run's pid file, the path of its work folder and kept logs are) and E2E_BUCKET (the state's bucket).
# The caller sets E2E_STAGE (services, host, cluster, cluster-3-cp, move, move3, lost3, quorum, restore, lost, rebuild, deadhost, deadhost-snapshot, deadhost-no-snapshot, volumes, schedule, worker, worker-shared, init or full), E2E_NS (the namespace), E2E_ROOT (the repo), E2E_WORK (the run's folder),
# E2E_PROJECT (the copy of the fixture), E2E_GATEWAY (the namespace's gateway with its prefix, made by e2e_gateway) and
# E2E_BREAK (a step of the stage to make fail, or empty).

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

# e2e_broken <stage:step>: true when this run was asked to break that step, such as services:trust or host:trust.
e2e_broken() {
  [[ $E2E_BREAK == "$1" ]]
}

# What a run calls: the repo's tools, which `mise install` gives, and the system's, which the machine's package manager does.
E2E_MISE_TOOLS=(go jq yq age-keygen sops talosctl tofu)
E2E_SYSTEM_TOOLS=(git ssh ssh-keygen curl python3)

# e2e_has_cluster: whether the stage builds a cluster, as every stage but services and host does.
e2e_has_cluster() {
  [[ -n ${E2E_STAGE:-} && $E2E_STAGE != services && $E2E_STAGE != host ]]
}

# e2e_need_tools <mise|system> <tool...>: refuses, saying how to get the first tool that is missing.
e2e_need_tools() {
  local kind=$1 tool
  shift
  for tool in "$@"; do
    command -v "$tool" >/dev/null && continue
    if [[ $kind == mise ]]; then
      e2e_die "$tool is not on PATH: run mise install in the repo ($E2E_DOC)"
    fi
    e2e_die "$tool is not on PATH: install it with your package manager"
  done
}

# Bound platform calls outside the timed steps.
e2e_dev() {
  python3 -c 'import subprocess, sys
try:
    result = subprocess.run(["autark8s-dev", *sys.argv[2:]], timeout=int(sys.argv[1]))
except subprocess.TimeoutExpired:
    sys.exit(124)
sys.exit(result.returncode)' "$@"
}

e2e_preflight() {
  local out
  command -v autark8s-dev >/dev/null || e2e_die "autark8s-dev is not installed: install the dev platform's package (dev-platform/README.md, \"Install it\")"
  e2e_need_tools mise "${E2E_MISE_TOOLS[@]}"
  e2e_need_tools system "${E2E_SYSTEM_TOOLS[@]}"
  # `ca show` is the one request that opens the network daemon's socket, which a session older than its group cannot.
  if ! out=$(e2e_dev 30 ca show 2>&1); then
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

# The logs of a failed run, with the console of its servers, copied to E2E_RUNS before the work folder goes; says where.
e2e_keep_logs() {
  local dir=$E2E_RUNS/logs-$E2E_NS id
  mkdir -p "$dir" || return 1
  cp -- "$E2E_WORK"/*.log "$dir"/ 2>/dev/null || true
  if [[ -n ${E2E_NS:-} ]]; then
    for id in $(e2e_dev 30 server ls --namespace "$E2E_NS" --json 2>/dev/null | jq -r '.servers[]?.id' 2>/dev/null); do
      cp -- "$(e2e_dev 30 server show "$id" --json 2>/dev/null | jq -r .files)/console.log" "$dir/console-$id.log" 2>/dev/null || true
    done
  fi
  if [[ -z $(ls -A "$dir") ]]; then
    rmdir "$dir"
  else
    e2e_say "logs of this run: $dir"
  fi
}

# Removes what a killed run of this user left, unless it ran with --keep, and names the namespaces it can't tell the run of.
e2e_leftovers() {
  local names record name pid work killed=()
  # Without XDG_RUNTIME_DIR, which is private, others may write records.
  if [[ -n ${XDG_RUNTIME_DIR:-} && -d $E2E_RUNS ]]; then
    find "$E2E_RUNS" -maxdepth 1 -type d -name 'logs-*' -mtime +2 -exec rm -rf -- {} + || true
    # Before the namespaces are listed: a run that starts and dies after that is the next run's.
    for record in "$E2E_RUNS"/e2e-*.work; do
      name=$(basename "$record" .work)
      pid=$(cat "$E2E_RUNS/$name.pid" 2>/dev/null || true)
      [[ -z $pid || -e $E2E_RUNS/$name.kept ]] || kill -0 "$pid" 2>/dev/null || killed+=("$name")
    done
  fi
  names=$(e2e_dev 30 namespace ls --json 2>/dev/null | jq -er '.namespaces | map(.name | select(startswith("e2e-"))) | join("\n")') || return 0
  for name in "${killed[@]}"; do
    record=$E2E_RUNS/$name
    if grep -qxF -- "$name" <<<"$names"; then
      e2e_say "removing the namespace $name of a run that was killed"
      names=$(grep -vxF -- "$name" <<<"$names" || true)
      if ! e2e_dev 180 namespace rm "$name" >/dev/null 2>&1; then
        e2e_say "it was not removed: autark8s-dev namespace rm $name"
        continue
      fi
    elif [[ -z $(find "$record.pid" -mmin +30 2>/dev/null) ]]; then
      # The platform may still be making it: a run asks for 12 minutes, and the engine works on a request for 10.
      continue
    fi
    work=$(cat "$record.work" 2>/dev/null || true)
    [[ $work != /*/e2e.?????? ]] || rm -rf -- "$work"
    rm -rf -- "${E2E_RUNS:?}/cp-$name"
    rm -f -- "$record.work" "$record.pid"
  done
  for name in $names; do
    pid=$(cat "$E2E_RUNS/$name.pid" 2>/dev/null || true)
    if [[ -n $pid ]] && kill -0 "$pid" 2>/dev/null; then
      continue
    elif [[ -e $E2E_RUNS/$name.kept ]]; then
      e2e_say "namespace $name was kept by a run (--keep): leave it to whoever kept it, or autark8s-dev namespace rm $name"
    else
      e2e_say "namespace $name is left over from a run that is gone: autark8s-dev namespace rm $name"
      [[ ! -e $E2E_RUNS/cp-$name ]] || e2e_say "its run folder may hold a snapshot with every Secret of the cluster: rm -rf -- $E2E_RUNS/cp-$name"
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

# Trusted roots: the project names a file that holds the user's root (e2e_make_project wrote it), and its checks and sync accept it.
# --break trust names a root cut short, which the trust-roots check must refuse. The ConfigMap sync writes for trust-manager holds the root.
e2e_judge_trust() {
  local ca roots file written named=false
  ca=$(e2e_ca_pem)
  [[ -n $ca ]] || e2e_fail trust "autark8s-dev ca show printed no root"
  if e2e_broken services:trust; then
    printf '%s\n' "$ca" | head -n 3 >"$E2E_PROJECT/$E2E_ROOT_FILE"
  fi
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

# The user's root, as a file of the copy that trust.roots names.
E2E_ROOT_FILE=trust/dev-platform-root.pem

# The copy of the fixture, with its state kept in the namespace's bucket and the user's root in trust.roots.
# The fixture's own test key decrypts its secrets.
e2e_make_project() {
  local endpoint p=$E2E_PROJECT modules
  go build -C "$E2E_ROOT/cli" -o "$E2E_WORK/bin/autark8s" ./autark8s
  mkdir -p "$p"
  cp -a "$E2E_ROOT/fixture-projects/small/." "$p/"
  git -C "$p" init -q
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
  mkdir -p "$p/trust"
  e2e_ca_pem >"$p/$E2E_ROOT_FILE"
  yq -i ".trust.roots = [\"$E2E_ROOT_FILE\"]" "$p/autark8s.yaml"
  git -C "$p" add -A
}

# The state's bucket: tofu keeps the cluster's state in the namespace's S3 store, and an object lands there.
e2e_judge_state() {
  local endpoint id secret objects bucket=$E2E_BUCKET
  endpoint=$(e2e_s3 .endpoint)
  id=$(e2e_s3 .access_key.id)
  secret=$(e2e_s3 .access_key.secret)
  if e2e_broken services:state; then
    autark8s-dev service stop s3 --namespace "$E2E_NS" >/dev/null
  fi
  e2e_wait 60 e2e_https_answers "$endpoint/" || true
  local tofu=(autark8s --project "$E2E_PROJECT" tofu clusters/small --)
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

e2e_git() {
  local ssh
  printf -v ssh 'ssh -F /dev/null -i %q -o IdentitiesOnly=yes -o IdentityAgent=none -o UserKnownHostsFile=%q -o GlobalKnownHostsFile=/dev/null -o StrictHostKeyChecking=yes -o BatchMode=yes' "$E2E_WORK/git-key" "$E2E_WORK/known_hosts"
  env -u SSH_AUTH_SOCK GIT_SSH_COMMAND="$ssh" git "$@"
}

# The repository: the copy goes to the namespace's Git service with the adopter's commands and reads back the same.
e2e_judge_repository() {
  local svc address known pushed read key=$E2E_WORK/git-key
  ssh-keygen -q -t ed25519 -N '' -C e2e -f "$key"
  autark8s-dev git-key add e2e --namespace "$E2E_NS" --key "$key.pub" --access write >/dev/null
  autark8s-dev repo add small --namespace "$E2E_NS" >/dev/null
  if e2e_broken services:repository; then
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
  git -C "$E2E_PROJECT" add -A
  git -C "$E2E_PROJECT" -c user.name=e2e -c user.email=e2e@example.invalid commit -q -m "the project under test"
  e2e_git -C "$E2E_PROJECT" push -q "ssh://git@$address/small.git" HEAD:refs/heads/main \
    || e2e_fail repository "the project could not be pushed to the Git service"
  pushed=$(git -C "$E2E_PROJECT" rev-parse HEAD)
  e2e_git clone -q "ssh://git@$address/small.git" "$E2E_WORK/readback" || e2e_fail repository "the repository could not be cloned"
  read=$(git -C "$E2E_WORK/readback" rev-parse HEAD)
  [[ $read == "$pushed" ]] || e2e_fail repository "the clone is at $read, not at what was pushed ($pushed)"
  e2e_say "repository: pushed and read back at ${pushed:0:12}"
}

# The issuer: its discovery document answers over a certificate the user's root signed, with the system's trust.
e2e_judge_issuer() {
  local issuer doc
  if e2e_broken services:issuer; then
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
# What the stage does, in the order an adopter runs it, after the services stage has made the copy:
#   e2e_host_stage                  the whole stage
#   e2e_host_preflight              refuses a machine that cannot run it, before anything is made
#   e2e_adopter <command...>        a command in the copy as the run runs its own (HOME of the run, its ssh first on PATH)
#   e2e_host_ssh <command>          a command on the host as root
#   e2e_step <name> <log> <cmd...>  a step with its time; on failure its log's tail, "FAIL <name>", exit 1
#   e2e_judge_<step>                install, configure, trust_host, vms
#   e2e_host_kept                   what --keep prints
# The run uses only its own key: the adopter's commands run without the user's agent, askpass or ssh override.
# Stand-ins, each for a fault of the platform, in the copy and never in the fixture: the server's hardware for the host file's stand-in
# drive and CPUs; the run's throwaway admin key; the namespace's resolver; the run's own HOME, with ssh wrappers, since OpenSSH takes
# `~` from the password file; and in e2e_judge_vms the libvirt URI's knownhosts and keyfile, and the host's other keys in known_hosts.
# Set here: E2E_HOME (the HOME of the adopter's commands), E2E_HOST_NAME (the host's name in the project), E2E_HOST_ADDRESS, E2E_HOST_FILE.
E2E_HOSTS=(small-host small-host-2)
# The hosts with a second drive, for a data disk, and its type (ssd or hdd). The drive's volume group is `data`.
declare -A E2E_DATA_DRIVES=()
E2E_DATA_DRIVE_GIB=32
# The hosts on the larger server, of 16 GiB.
E2E_LARGE_HOSTS=(small-host-2)
E2E_HOST_NAME=small-host
E2E_HOST_FILE=topology/hosts/$E2E_HOST_NAME.yaml
E2E_HOST_MEMORY_MIB=${E2E_HOST_MEMORY_MIB:-26624}
E2E_HOST_DISK_GIB=${E2E_HOST_DISK_GIB:-32}

# e2e_gateway <private|documentation>: sets E2E_GATEWAY, a gateway no namespace of this workstation holds.
# The host stage takes a /28 of a documentation range, 16 to each of the three /24s, so runs sit side by side: the fixture's host
# address is in one, and the cluster stage's namespace will need one (dev-platform/README.md).
e2e_gateway() {
  local prefixes=(192.0.2 198.51.100 203.0.113) prefix
  if [[ $1 == documentation ]]; then
    prefix=${prefixes[RANDOM % 3]}
    E2E_GATEWAY="$prefix.$((RANDOM % 16 * 16 + 1))/28"
  else
    E2E_GATEWAY="10.$((RANDOM % 100 + 130)).$((RANDOM % 250 + 1)).1/24"
  fi
}

# The host's address in the /28 of E2E_GATEWAY: four or five above the gateway.
e2e_host_address() {
  local address=${E2E_GATEWAY%/*}
  echo "${address%.*}.$((${address##*.} + ${1:-4}))"
}

# e2e_dev_offers <noun> <command> <pattern>: the installed build has the command, and its help matches the pattern.
e2e_dev_offers() {
  local help
  help=$(e2e_dev 30 "$1" "$2" --help 2>&1) || return 1
  # shellcheck disable=SC2053 # The third argument is a pattern.
  [[ $help == *$3* ]]
}

# Refuses, before anything is made, a machine the host stage cannot run on.
e2e_host_preflight() {
  local free state
  e2e_need_tools mise ansible-galaxy ansible-playbook
  e2e_need_tools system ssh-keyscan openssl
  # A command's help says what this build can do: a build without --version still has it.
  e2e_dev_offers server create "server create *--description*--ssh-key" \
    || e2e_die "this dev platform cannot make a server the host stage needs: install the current autark8s-dev package (dev-platform/README.md, \"Install it\")"
  { e2e_dev_offers vswitch create "vswitch create" && e2e_dev_offers vswitch attach "vswitch attach"; } \
    || e2e_die "install the current autark8s-dev package for vSwitch support"
  if e2e_has_cluster; then
    e2e_need_tools mise flux kubectl
    e2e_need_tools system getent
    { e2e_dev_offers service show "service show dns*registry" && e2e_dev_offers user add "user add"; } \
      || e2e_die "the $E2E_STAGE stage needs DNS, registry and OIDC users: install the current autark8s-dev package (dev-platform/README.md)"
  fi
  [[ $E2E_STAGE != cluster ]] || e2e_need_tools system dig nsupdate
  free=$(awk '/^MemAvailable:/ { print int($2 / 1024) }' /proc/meminfo)
  ((free >= E2E_HOST_MEMORY_MIB)) \
    || e2e_die "the $E2E_STAGE stage needs ${E2E_HOST_MEMORY_MIB} MiB of free memory and this machine has ${free} MiB: stop other VMs or wait (free -m)"
  state=${XDG_STATE_HOME:-$HOME/.local/state}
  [[ -d $state ]] || state=$HOME
  free=$(df --output=avail -k "$state" | awk 'NR == 2 { print int($1 / 1048576) }')
  ((free >= E2E_HOST_DISK_GIB)) \
    || e2e_die "the $E2E_STAGE stage needs ${E2E_HOST_DISK_GIB} GiB of free disk under $state and this machine has ${free} GiB: free some (df -h $state)"
}

# The adopter's home, the run's SSH key, the ssh the adopter's commands find first, and `adopter`, the one place that says how
# a command runs as the adopter: --keep prints it, and e2e_adopter calls it.
# OpenSSH takes `~` from the password file, not $HOME, so the run's known_hosts and key reach it through wrappers that name a config file.
e2e_host_home() {
  ssh-keygen -q -t ed25519 -N '' -C e2e -f "$E2E_WORK/host-key" || e2e_fail setup "ssh-keygen could not make the run's key"
  e2e_adopter_home
}

e2e_adopter_home() {
  local tool suffix=${1:-}
  E2E_HOME=$E2E_WORK/home$suffix
  E2E_ADOPTER=$E2E_WORK/adopter$suffix
  mkdir -p "$E2E_HOME/.ssh" "$E2E_WORK/ssh-bin$suffix" "$E2E_RUNS/cp-$E2E_NS"
  chmod 700 "$E2E_HOME/.ssh" "$E2E_RUNS/cp-$E2E_NS"
  cat >"$E2E_HOME/.ssh/config" <<CONFIG
Host *
  IdentityFile $E2E_WORK/host-key
  IdentitiesOnly yes
  UserKnownHostsFile $E2E_HOME/.ssh/known_hosts
  StrictHostKeyChecking accept-new
  BatchMode yes
CONFIG
  for tool in ssh scp sftp; do
    printf '#!/bin/sh\nexec %s -F %s "$@"\n' "$(command -v "$tool")" "$E2E_HOME/.ssh/config" >"$E2E_WORK/ssh-bin$suffix/$tool"
    chmod +x "$E2E_WORK/ssh-bin$suffix/$tool"
  done
  {
    echo '#!/usr/bin/env bash'
    printf 'cd %q || exit 1\n' "$E2E_PROJECT"
    printf 'exec env -u SSH_AUTH_SOCK -u SSH_ASKPASS -u SSH_ASKPASS_REQUIRE -u GIT_SSH -u GIT_SSH_COMMAND HOME=%q PATH=%q SOPS_AGE_KEY_FILE=%q AUTARK8S_PLATFORM=%q ANSIBLE_SSH_CONTROL_PATH_DIR=%q \\\n' \
      "$E2E_HOME" "$E2E_WORK/ssh-bin$suffix:$PATH" "$SOPS_AGE_KEY_FILE" "$AUTARK8S_PLATFORM" "$E2E_RUNS/cp-$E2E_NS"
    if e2e_has_cluster; then
      printf '  XDG_RUNTIME_DIR=%q ' "$E2E_RUNS/cp-$E2E_NS"
    fi
    printf '  MISE_DATA_DIR=%q MISE_CACHE_DIR=%q MISE_CONFIG_DIR=%q MISE_STATE_DIR=%q "$@"\n' \
      "${MISE_DATA_DIR:-$HOME/.local/share/mise}" "${MISE_CACHE_DIR:-$HOME/.cache/mise}" "${MISE_CONFIG_DIR:-$HOME/.config/mise}" "${MISE_STATE_DIR:-$HOME/.local/state/mise}"
  } >"$E2E_ADOPTER"
  chmod +x "$E2E_ADOPTER"
}

e2e_adopter() {
  "$E2E_ADOPTER" "$@"
}

# e2e_runbook <commands>: prints the commands, then runs them as the adopter in the project's root, with the kubeconfig and talosconfig
# of the shell that ran step 1 (KUBECONFIG and TALOSCONFIG).
e2e_runbook() {
  printf '$ %s\n' "$1"
  e2e_adopter bash -euo pipefail -c "$1"
}

# <file>.plain: what a sync printed, with the colours of OpenTofu's plan taken off.
e2e_plain() {
  sed 's/\x1b\[[0-9;]*m//g' "$1" >"$1.plain"
}

e2e_host_ssh() {
  e2e_adopter ssh "root@$E2E_HOST_ADDRESS" "$@"
}

# e2e_stop_step: ends the running step and everything it started (its process group).
e2e_stop_step() {
  if [[ -n ${E2E_TIMER:-} ]]; then
    kill -KILL "$E2E_TIMER" 2>/dev/null || true
    wait "$E2E_TIMER" 2>/dev/null || true
    E2E_TIMER=
  fi
  if [[ -n $E2E_STEP_PID ]] && kill -- "-$E2E_STEP_PID" 2>/dev/null; then
    sleep 1
    kill -KILL -- "-$E2E_STEP_PID" 2>/dev/null || true
  fi
  E2E_STEP_PID=
}

# e2e_step <name> <log> <command...>: runs a step as a process group of its own, so a signal ends the run at once and
# e2e_stop_step ends the step with its children; says how long it took, and on failure the log's tail.
e2e_step() {
  local name=$1 log=$2 start=$SECONDS status=0 runner=$BASHPID limit=${E2E_STEP_SECONDS:-2400}
  shift 2
  e2e_say "$name: running (log $log)"
  set -m
  "$@" >"$log" 2>&1 &
  E2E_STEP_PID=$!
  trap 'e2e_stop_step; e2e_fail "$name" "timed out after $limit s (log $log)"' USR1
  python3 -c 'import os, signal, sys, time
time.sleep(int(sys.argv[1]))
os.kill(int(sys.argv[2]), signal.SIGUSR1)' "$limit" "$runner" &
  E2E_TIMER=$!
  set +m
  wait "$E2E_STEP_PID" || status=$?
  kill -KILL "$E2E_TIMER" 2>/dev/null || true
  wait "$E2E_TIMER" 2>/dev/null || true
  E2E_TIMER=
  trap - USR1
  if ((status != 0)); then
    e2e_stop_step
    tail -n 25 "$log" >&2
    e2e_fail "$name" "the command failed (log $log)"
  fi
  E2E_STEP_PID=
  e2e_say "$name: $((SECONDS - start)) s"
}

# Debian's cloud image and the drive type this QEMU can make, as "<image> <drive>". The cache is shared by runs, so one fetches at a time.
e2e_host_image() {
  (
    module=$E2E_ROOT/dev-platform cache=${XDG_CACHE_HOME:-$HOME/.cache}/autark8s-e2e
    say() { e2e_say "$@"; }
    mkdir -p "$cache"
    exec 9>"$cache/.lock"
    flock 9
    # shellcheck source=dev-platform/tests/lib/image.sh
    source "$module/tests/lib/image.sh"
    image=$(fetch_debian) || exit 1
    echo "$image $fast_drive"
  )
}

# The copy made ready for a host: the collection from this tree, an admin whose key the run holds, the namespace's resolver and
# the root the project trusts. --break trust names another root, one the namespace's services were not signed by.
e2e_host_project() {
  local tarball p=$E2E_PROJECT gateway=${E2E_GATEWAY%/*}
  ansible-galaxy collection build "$E2E_ROOT/ansible/ansible_collections/autark8s/host" --output-path "$E2E_WORK/dist" --force >"$E2E_WORK/collection-build.log" 2>&1 \
    || e2e_fail setup "the host collection did not build (log $E2E_WORK/collection-build.log)"
  tarball=$(find "$E2E_WORK/dist" -name 'autark8s-host-*.tar.gz' | head -n 1)
  [[ -f $tarball ]] || e2e_fail setup "the host collection's tarball is not in $E2E_WORK/dist"
  e2e_edit "$p/ansible/requirements.yml" "$tarball" -e "s#^  - name: .*autark8s-host-.*\.tar\.gz#  - name: $tarball#"
  e2e_adopter ansible-galaxy collection install --no-deps -r ansible/requirements.yml -p ansible/collections
  e2e_adopter autark8s admin add e2e --ssh "$E2E_WORK/host-key.pub" >&2 || e2e_fail setup "autark8s admin add refused the run's key"
  yq -i ".dns.default.host.primary = \"$gateway\" | .dns.default.host.secondary = \"$gateway\"" "$p/autark8s.yaml"
  if e2e_broken host:trust; then
    openssl req -x509 -newkey ed25519 -nodes -subj /CN=e2e-other-root -days 1 -keyout "$E2E_WORK/other-root.key" -out "$p/$E2E_ROOT_FILE" 2>/dev/null \
      || e2e_fail setup "openssl could not make another root"
  fi
  # The installer's and the systems' boots show on the serial port.
  mkdir -p "$p/ansible/inventory/group_vars"
  printf '%s\n' 'install_installer_args: console=ttyS0,115200n8' 'install_system_args: console=tty0 console=ttyS0,115200n8' \
    >"$p/ansible/inventory/group_vars/hosts.yaml"
  git -C "$p" add -A
}

# The server, from the fixture's host: Debian's cloud image, the run's key; and SSH to it as an adopter's first connection.
e2e_host_server() {
  local image drive log=$E2E_WORK/$E2E_HOST_NAME-server.log id
  read -r image drive < <(e2e_host_image) || e2e_fail server "Debian's cloud image could not be fetched"
  jq --arg type "$drive" --arg data "${E2E_DATA_DRIVES[$E2E_HOST_NAME]:-}" --argjson gib "$E2E_DATA_DRIVE_GIB" \
    '.drives[0].type = $type | if $data != "" then .drives += [{type: $data, capacity_gib: $gib}] else . end' "$E2E_ROOT/tests/e2e/$E2E_DESCRIPTION-server.json" >"$E2E_WORK/server.json"
  autark8s-dev server create --namespace "$E2E_NS" --name "$E2E_HOST_NAME" --description "$E2E_WORK/server.json" --image "$image" \
    --address "$E2E_HOST_ADDRESS" --ssh-key "$E2E_WORK/host-key.pub" >"$log" 2>&1 \
    || e2e_fail server "the server was not made: $(tail -n 1 "$log")"
  id=$(autark8s-dev server ls --namespace "$E2E_NS" --json | jq -er --arg host "$E2E_HOST_NAME" '.servers[] | select(.name == $host) | .id')
  autark8s-dev vswitch attach "$E2E_SWITCH" "$id" >/dev/null || e2e_fail server "cannot attach $id to $E2E_SWITCH"
  e2e_wait 180 e2e_host_ssh true || e2e_fail server "the server does not answer on SSH at $E2E_HOST_ADDRESS"
}

# The host file: the fixture's, at the server's address, with what the server has in place of its stand-ins.
e2e_host_describe() {
  local p=$E2E_PROJECT file=$E2E_HOST_FILE drive data pool cpus
  yq -i ".address = \"$E2E_HOST_ADDRESS\" | .libvirt_uri = \"qemu+ssh://root@$E2E_HOST_ADDRESS/system\"" "$p/$file"
  # The first pull writes the hardware and refuses the CPU pools; the server's CPUs go into the pool, and the second must match.
  e2e_adopter autark8s host pull "$E2E_HOST_NAME" >"$E2E_WORK/$E2E_HOST_NAME-pull.log" 2>&1 || true
  cpus=$(e2e_host_ssh nproc) || e2e_fail describe "the server's CPUs could not be counted"
  pool=$(seq -s, 0 $((cpus - 1)))
  # The server's own drive is the larger one: a data drive has E2E_DATA_DRIVE_GIB.
  drive=$(yq '.hardware.drives | sort_by(.capacity_gib) | .[-1].id' "$p/$file")
  [[ $drive == nvme-* || $drive == ata-* || $drive == scsi-* ]] || {
    tail -n 5 "$E2E_WORK/$E2E_HOST_NAME-pull.log" >&2
    e2e_fail describe "autark8s host pull read no drive from the server"
  }
  yq -i ".cpus.shared = [$pool] | .storage.system.on = \"$drive\" | .storage.volume_groups.vms.on = \"$drive\"" "$p/$file"
  if [[ -n ${E2E_DATA_DRIVES[$E2E_HOST_NAME]:-} ]]; then
    data=$(DRIVE=$drive yq '.hardware.drives | map(select(.id != strenv(DRIVE))) | .[].id' "$p/$file")
    [[ -n $data && $data != *$'\n'* ]] || e2e_fail describe "$E2E_HOST_NAME must have one drive beside its own; it has: ${data:-none}"
    DRIVE=$data yq -i '.storage.volume_groups.data = {"on": strenv(DRIVE), "encrypted": true}' "$p/$file"
  fi
  e2e_adopter autark8s host pull "$E2E_HOST_NAME" >&2 || e2e_fail describe "autark8s host pull does not match the server to the host file"
  e2e_adopter autark8s check --only topology-schema --only host-capacity >&2 || e2e_fail describe "the host file fails its checks"
  git -C "$p" add -A
}

# Describes the run's hosts after the fixture's two in the copy, each like small-host. Their passphrase is the fixture's test value for small-host-2.
e2e_extra_hosts() {
  local p=$E2E_PROJECT host n=0
  for host in "${E2E_HOSTS[@]:2}"; do
    n=$((n + 1))
    cp "$p/topology/hosts/small-host.yaml" "$p/topology/hosts/$host.yaml"
    HOST=$host ADDRESS=198.51.100.$((22 + n)) DRIVE=EXAMPLE_NVME_256GB_S000000$((2 + n)) yq -i '
      .name = strenv(HOST) | .address = strenv(ADDRESS) | .libvirt_uri = "qemu+ssh://root@" + strenv(ADDRESS) + "/system" |
      .storage.system.on = "nvme-" + strenv(DRIVE) | .storage.volume_groups.vms.on = "nvme-" + strenv(DRIVE)' "$p/topology/hosts/$host.yaml"
    cp "$p/ansible/inventory/host_vars/small-host-2.sops.yaml" "$p/ansible/inventory/host_vars/$host.sops.yaml"
  done
}

# e2e_data_disk <node> <disk> <GiB>: gives a node of the copy's small cluster a data disk in the volume group `data` of its host.
e2e_data_disk() {
  NODE=$1 DISK=$2 GIB=$3 yq -i '(.node_pools[].nodes | select(has(strenv(NODE))) | .[strenv(NODE)].data_disks[strenv(DISK)]) = {"gib": env(GIB), "storage_pool": "data"}' \
    "$E2E_PROJECT/topology/clusters/small.yaml"
}

# The ED25519 key the install recorded for the host, and the one its SSH serves.
e2e_recorded_key() {
  awk -v a="$E2E_HOST_ADDRESS" '$1 == a && $2 == "ssh-ed25519" { print $3 }' "$E2E_HOME/.ssh/known_hosts"
}

e2e_served_key() {
  e2e_adopter ssh-keyscan -t ed25519 "$E2E_HOST_ADDRESS" 2>/dev/null | awk '$2 == "ssh-ed25519" { print $3 }'
}

# The system that unlocks the storage serves the same key as the installed one, and only it has /etc/initrd-release.
e2e_installed_answers() {
  e2e_adopter ssh -o ConnectTimeout=10 "root@$E2E_HOST_ADDRESS" 'test ! -e /etc/initrd-release'
}

# Install: the host serves the key the install recorded, answers as the installed system, and each volume group of its host file
# exists, on LUKS where the file says `encrypted`. --break install records another key for the host.
e2e_judge_install() {
  local recorded vg encrypted pvs line
  recorded=$(e2e_recorded_key)
  [[ -n $recorded ]] || e2e_fail install "the install recorded no ED25519 key for $E2E_HOST_ADDRESS in known_hosts"
  if [[ $E2E_HOST_NAME == small-host ]] && e2e_broken host:install; then
    ssh-keygen -q -t ed25519 -N '' -f "$E2E_WORK/other-host-key" || e2e_fail install "ssh-keygen failed"
    sed -i "s#ssh-ed25519 $recorded#ssh-ed25519 $(awk '{ print $2 }' "$E2E_WORK/other-host-key.pub")#" "$E2E_HOME/.ssh/known_hosts"
    recorded=$(e2e_recorded_key)
  fi
  [[ $(e2e_served_key) == "$recorded" ]] || e2e_fail install "the host serves $(e2e_served_key), not the key the install recorded"
  [[ $(e2e_host_ssh '. /etc/os-release && echo "$ID"') == almalinux ]] || e2e_fail install "the host does not answer as the installed system (AlmaLinux)"
  while read -r vg encrypted; do
    pvs=$(e2e_host_ssh "pvs --noheadings -o pv_name -S vg_name=$vg") || e2e_fail install "the host could not list the physical volumes of $vg"
    [[ -n $pvs ]] || e2e_fail install "the volume group $vg does not exist on the host"
    [[ $encrypted == true ]] || continue
    while read -r line; do
      [[ $line == /dev/mapper/luks-* ]] || e2e_fail install "volume group $vg is not all on encrypted storage: $line"
    done <<<"$pvs"
  done < <(yq '(select(.storage.system) | "system " + (.storage.system.encrypted // false | tostring)), (.storage.volume_groups | to_entries | .[] | .key + " " + (.value.encrypted // false | tostring))' "$E2E_PROJECT/$E2E_HOST_FILE")
  e2e_say "install: the host answers as AlmaLinux with the recorded key, and its volume groups exist, on LUKS where declared"
}

# Configure: a second run reports no change. --break configure stops a service the setup keeps running, which the run puts back.
e2e_judge_configure() {
  local log=$E2E_WORK/$E2E_HOST_NAME-configure-again.log changed
  if e2e_broken host:configure; then
    e2e_host_ssh systemctl stop chronyd || e2e_fail configure "chronyd could not be stopped"
  fi
  e2e_host_command configure-again configure --apply
  changed=$(sed -En "s/^$E2E_HOST_NAME +:.* changed=([0-9]+) .*/\1/p" "$log")
  [[ -n $changed ]] || e2e_fail configure "the second run printed no recap"
  [[ $changed == 0 ]] || e2e_fail configure "a second configure changed $changed tasks"
  e2e_say "configure: a second run changed nothing"
}

# Trust: the host reaches the namespace's S3 service over HTTPS, the certificate checked against its trust store, which `host configure`
# filled from trust.roots (e2e_make_project wrote it; --break trust swaps the root in e2e_host_project). An HTTP answer of any code
# counts: the request is unsigned. curl's exit code 60 is a certificate it does not trust, and the break must fail with that.
e2e_judge_trust_host() {
  local endpoint rc=0
  endpoint=$(e2e_s3 .endpoint) || e2e_fail trust "the namespace's S3 endpoint could not be read"
  e2e_host_ssh "curl -sS --max-time 20 -o /dev/null $endpoint/" 2>"$E2E_WORK/$E2E_HOST_NAME-curl.err" || rc=$?
  if e2e_broken host:trust; then
    [[ $rc == 60 ]] || e2e_fail trust "--break trust should fail on the certificate (curl exit 60), and curl exited $rc: $(head -n 1 "$E2E_WORK/$E2E_HOST_NAME-curl.err")"
    e2e_fail trust "the host does not trust the certificate of $endpoint: $(head -n 1 "$E2E_WORK/$E2E_HOST_NAME-curl.err")"
  fi
  case $rc in
    0) ;;
    60) e2e_fail trust "the host does not trust the certificate of $endpoint: $(head -n 1 "$E2E_WORK/$E2E_HOST_NAME-curl.err")" ;;
    *) e2e_fail trust "the host did not reach $endpoint (curl exit $rc): $(head -n 1 "$E2E_WORK/$E2E_HOST_NAME-curl.err")" ;;
  esac
  e2e_say "trust: the host reached $endpoint with the certificate checked"
}

# VMs: the libvirt provider the cluster's OpenTofu uses reaches the host's libvirt, by the host file's libvirt_uri, and the volume
# groups of the host file exist. `tofu plan` of the cluster is the adopter's own path to it.
# Two stand-ins, each for a fault the platform has (a report, not a fix here): the provider reads known_hosts from the password-file
# home, so the URI names the run's file; and it negotiates key types the install did not record (only ED25519), so the run adds the
# host's other keys to its known_hosts. --break vms stops libvirt's daemons on the host.
e2e_libvirt() {
  local file=$E2E_PROJECT/$E2E_HOST_FILE vg
  if e2e_broken host:vms; then
    e2e_host_ssh "systemctl stop 'virtproxyd*' 'virtqemud*'" || e2e_fail vms "libvirt's daemons could not be stopped"
  fi
  e2e_adopter ssh-keyscan "$E2E_HOST_ADDRESS" 2>/dev/null | awk '!/^#/' >>"$E2E_HOME/.ssh/known_hosts"
  yq -i ".libvirt_uri = \"qemu+ssh://root@$E2E_HOST_ADDRESS/system?knownhosts=$E2E_HOME/.ssh/known_hosts&keyfile=$E2E_WORK/host-key\"" "$file"
  for vg in $(yq '.storage.volume_groups | keys | .[]' "$file"); do
    e2e_host_ssh "vgs --noheadings -o vg_name $vg" >/dev/null 2>&1 || e2e_fail vms "the volume group $vg does not exist on the host"
  done
}

e2e_judge_vms() {
  local name log=$E2E_WORK/vms-plan.log
  for name in "${E2E_HOSTS[@]}"; do
    e2e_select_host "$name"
    e2e_libvirt
  done
  e2e_adopter autark8s tofu clusters/small -- plan -input=false -no-color >"$log" 2>&1 \
    || e2e_fail vms "the libvirt provider does not reach the cluster's hosts: $(grep -A3 '^Error' "$log" | tr '\n' ' ' | cut -c1-300)"
  grep -qE '^Plan: |^No changes' "$log" || e2e_fail vms "tofu plan of the cluster printed no plan (log $log)"
  e2e_say "vms: the libvirt provider reaches the host and plans the cluster, and the volume groups exist"
}

# What --keep prints for a host.
e2e_host_kept() {
  local name
  if [[ -n ${E2E_GATEWAY:-} ]]; then
    for name in "${E2E_HOSTS[@]:1}"; do
      e2e_select_host "$name"
      e2e_say "$name: ssh -F $E2E_HOME/.ssh/config root@$E2E_HOST_ADDRESS"
    done
    e2e_select_host small-host
  fi
  e2e_say "the host: ssh -F $E2E_HOME/.ssh/config root@$E2E_HOST_ADDRESS"
  e2e_say "its commands, as the run ran them: $E2E_WORK/adopter autark8s host unlock $E2E_HOST_NAME (after a reboot)"
  printf 'e2e: to remove everything: autark8s-dev namespace rm %q && rm -rf -- %q %q %q\n' \
    "$E2E_NS" "${E2E_WORK:?}" "${E2E_RUNS:?}/cp-$E2E_NS" "$E2E_RUNS/$E2E_NS.kept" >&2
}

# The host's address is four above the gateway for the first host, five for the second, and so on; the second runs the worker.
e2e_select_host() {
  local i
  E2E_HOST_NAME=$1
  E2E_HOST_FILE=topology/hosts/$1.yaml
  E2E_DESCRIPTION=host
  [[ " ${E2E_LARGE_HOSTS[*]} " != *" $1 "* ]] || E2E_DESCRIPTION=worker
  [[ $E2E_STAGE != init && $E2E_STAGE != full ]] || E2E_DESCRIPTION=$E2E_STAGE
  E2E_HOST_ADDRESS=''
  for i in "${!E2E_HOSTS[@]}"; do
    [[ ${E2E_HOSTS[i]} != "$1" ]] || E2E_HOST_ADDRESS=$(e2e_host_address $((i + 4)))
  done
  [[ -n $E2E_HOST_ADDRESS ]] || e2e_fail host "$1 is not a host of this run"
}

e2e_switch() {
  local E2E_GATEWAY
  for _ in 1 2 3 4 5 6; do
    e2e_gateway documentation
    if E2E_SWITCH=$(autark8s-dev vswitch create --namespace "$E2E_NS" --vlan 4000 --gateway "$E2E_GATEWAY" --json 2>"$E2E_WORK/switch.log" | jq -er .id); then
      return
    fi
    grep -qE 'overlap|route for .* already' "$E2E_WORK/switch.log" || break
  done
  e2e_fail server "cannot make the vSwitch: $(tail -1 "$E2E_WORK/switch.log")"
}

e2e_host_command() {
  local step=$1 command=$2 start=$SECONDS log=$E2E_WORK/$E2E_HOST_NAME-$1.log
  shift 2
  e2e_adopter autark8s host "$command" "$E2E_HOST_NAME" "$@" >"$log" 2>&1 || {
    tail -25 "$log" >&2
    e2e_fail "$step" "$E2E_HOST_NAME failed (log $log)"
  }
  e2e_say "$E2E_HOST_NAME $step: $((SECONDS - start)) s"
}

e2e_install_host() {
  e2e_select_host "$1"
  local shared=$E2E_HOME
  e2e_adopter_home "-$1"
  cp "$shared/.ssh/known_hosts" "$E2E_HOME/.ssh/known_hosts"
  e2e_host_command install install --apply
  e2e_host_command unlock unlock
  e2e_installed_answers || e2e_fail install "the installed system does not answer on SSH after the unlock"
  e2e_judge_install
  printf '%s ssh-ed25519 %s\n' "$E2E_HOST_ADDRESS" "$(e2e_recorded_key)" >"$E2E_WORK/$1.known_hosts"
  e2e_host_command configure configure --apply
  e2e_judge_configure
  e2e_judge_trust_host
}

# Every installation shares the step's process group.
e2e_install_pair() {
  local name pids=() pid
  for name in "${E2E_HOSTS[@]}"; do
    e2e_install_host "$name" &
    pids+=($!)
  done
  for pid in "${pids[@]}"; do
    wait "$pid"
  done
}

e2e_host_stage() {
  e2e_select_host small-host
  export E2E_ON_KEEP=e2e_host_kept
  e2e_host_home
  e2e_step host-project "$E2E_WORK/host-project.log" e2e_host_project
  if e2e_has_cluster; then
    e2e_step dns "$E2E_WORK/dns.log" e2e_cluster_dns
  fi
  e2e_step servers "$E2E_WORK/servers.log" e2e_servers
  e2e_step hosts "$E2E_WORK/hosts.log" e2e_install_pair
  cat "$E2E_WORK"/small-host*.known_hosts >"$E2E_HOME/.ssh/known_hosts"
  cat "$E2E_WORK/hosts.log" >&2
  e2e_step vms "$E2E_WORK/vms.log" e2e_judge_vms
}

e2e_servers() {
  local name
  e2e_switch
  for name in "${E2E_HOSTS[@]}"; do
    e2e_select_host "$name"
    e2e_host_server
    e2e_host_describe
  done
}

# The RFC 2136 driver writes the API record into the namespace's existing zone.
e2e_cluster_dns() {
  local suffix address
  suffix=$(autark8s-dev namespace ls --json | jq -er --arg ns "$E2E_NS" '.namespaces[] | select(.name == $ns) | .suffix | select(length > 0)') \
    || e2e_fail dns "the namespace has no DNS suffix"
  address=$(e2e_service dns | jq -er '.address | select(test("^[0-9.]+:[0-9]+$"))') \
    || e2e_fail dns "the namespace has no DNS server address"
  go build -C "$E2E_ROOT/adi/drivers/rfc2136" -o "$E2E_WORK/bin/autark8s-dns-rfc2136" ./cmd/autark8s-dns-rfc2136
  mkdir -p "$E2E_PROJECT/dns"
  e2e_service dns | jq -e '.key | {tsig_key_name:.name,tsig_secret:.secret,tsig_algorithm:.algorithm}' \
    | e2e_adopter sops encrypt --filename-override dns/main.sops.yaml --input-type json --output-type yaml /dev/stdin >"$E2E_PROJECT/dns/main.sops.yaml" \
    || e2e_fail dns "could not encrypt the DNS credentials"
  SUFFIX=$suffix SERVER=${address%:*} PORT=${address##*:} yq -i '
    .dns.default.cluster = .dns.default.host |
    .dns.infra = {"zone":strenv(SUFFIX),"provider":"main"} |
    .dns.providers.main = {"driver":"rfc2136","settings":{"server":strenv(SERVER),"port":env(PORT)},"credentials":"dns/main.sops.yaml"}
  ' "$E2E_PROJECT/autark8s.yaml"
  API_NAME=api.small.$suffix yq -i '.api_hostname = strenv(API_NAME)' "$E2E_PROJECT/topology/clusters/small.yaml"
}

e2e_api_resolves() {
  getent ahostsv4 "$1" | awk -v host="$E2E_HOST_ADDRESS" '$1 == host { found=1 } END { exit !found }'
}
