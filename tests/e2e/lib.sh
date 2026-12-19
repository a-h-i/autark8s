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
