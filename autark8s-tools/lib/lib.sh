# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Shared helpers for the autark8s-tools scripts. Source this file; don't run it.
# It sets no shell options: each script sets its own.

# The scripts need bash 5 or later. macOS's /bin/bash is 3.2; Homebrew's is
# current, and `brew shellenv` puts it first on PATH. This test parses in
# bash 3.2, so it refuses there with a message rather than a syntax error.
if [ -z "${BASH_VERSINFO-}" ] || [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
  printf 'the scripts need bash 5 or later, and this is bash %s: install bash 5: brew install bash, and put it first on PATH\n' "${BASH_VERSION-?}" >&2
  exit 1
fi

# die <msg>: print the message to stderr and exit 1.
die() {
  printf '%s\n' "$*" >&2
  exit 1
}

# print_header <file>: print a tool's header, the comments after its licence up to the first line that isn't one, without the leading "# ".
print_header() {
  awk 'NR == 1 || /^# (This Source Code Form|License, v\. 2\.0|file, You can obtain)/ { next }
    !started && /^$/ { next }
    /^#/ { started = 1; sub(/^# ?/, ""); print; next }
    started { exit }' "$1"
}

# observability_remote_url <root>: the base URL hosts and clusters send to: observability.base_remote_url of the
# project file, else https://observability.<DNS_DOMAIN> from kubernetes/settings/dns-vars.yaml, else nothing.
# Dies on a value that isn't https://<host>[/<path>] with no port, query or trailing slash.
observability_remote_url() {
  local root=$1 url domain
  url=$(yq '.observability.base_remote_url // ""' "$root/autark8s.yaml") || die "can't read $root/autark8s.yaml"
  if [[ -n $url ]]; then
    [[ $url =~ ^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+)*$ ]] \
      || die "observability.base_remote_url in autark8s.yaml: $url isn't https://<host>[/<path>], with no port, query or trailing slash"
    echo "$url"
    return
  fi
  [[ -f $root/kubernetes/settings/dns-vars.yaml ]] || return 0
  domain=$(yq '.data.DNS_DOMAIN // ""' "$root/kubernetes/settings/dns-vars.yaml")
  [[ -z $domain ]] || echo "https://observability.$domain"
}

# tools_root: print the absolute path of the autark8s-tools tree this file belongs to.
tools_root() {
  cd -P -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P
}

# project_root: print the project's absolute path: AUTARK8S_PROJECT, else the nearest
# folder from $PWD upward that holds autark8s.yaml, never above $HOME. Failure prints one
# line to stderr and returns 1: call it as root=$(project_root) || exit 1.
project_root() {
  local dir home
  if [[ -n ${AUTARK8S_PROJECT:-} ]]; then
    dir=$(cd -- "$AUTARK8S_PROJECT" 2>/dev/null && pwd -P)
    if [[ -n $dir && -f $dir/autark8s.yaml ]]; then
      printf '%s\n' "$dir"
      return 0
    fi
    printf 'AUTARK8S_PROJECT (%s) holds no autark8s.yaml\n' "$AUTARK8S_PROJECT" >&2
    return 1
  fi
  home=$(cd -- "${HOME:-}" 2>/dev/null && pwd -P) || home=
  if [[ -z ${HOME:-} || -z $home ]]; then
    printf 'HOME is not set to an existing folder: set it, or set AUTARK8S_PROJECT\n' >&2
    return 1
  fi
  dir=$(pwd -P)
  if [[ $dir != "$home" && $dir != "$home"/* ]]; then
    printf '%s is outside $HOME: run from inside your home folder, or set AUTARK8S_PROJECT\n' "$dir" >&2
    return 1
  fi
  while :; do
    if [[ -f $dir/autark8s.yaml ]]; then
      printf '%s\n' "$dir"
      return 0
    fi
    [[ $dir != "$home" && $dir != / ]] || break
    dir=$(dirname -- "$dir")
  done
  printf 'no autark8s.yaml in %s or any folder above it up to $HOME\n' "$(pwd -P)" >&2
  return 1
}

# cluster_dir <cluster>: a cluster's own folder, relative to the project root.
cluster_dir() {
  printf 'kubernetes/%s\n' "${1:?cluster_dir: cluster name required}"
}

# cluster_layer_dir <cluster> <controllers|configs|apps>: the cluster's folder for one Flux layer, relative to the project root.
cluster_layer_dir() {
  local cluster=${1:?cluster_layer_dir: cluster name required}
  case ${2:?cluster_layer_dir: layer required} in
    controllers | configs | apps) printf 'kubernetes/%s/%s\n' "$cluster" "$2" ;;
    *)
      printf 'cluster_layer_dir: unknown layer %s (controllers, configs or apps)\n' "$2" >&2
      return 1
      ;;
  esac
}

# settings_dir: the folder of the settings every cluster shares, relative to the project root.
settings_dir() {
  echo kubernetes/settings
}

# read_vars <file>...: set the array flux_vars to the entries of each file that exists, as key=value.
# Returns 1, with flux_vars incomplete, on a file yq can't read whole.
read_vars() {
  local f
  flux_vars=()
  for f; do
    [[ -f $f ]] || continue
    mapfile -d '' -t -O "${#flux_vars[@]}" flux_vars < <(yq -0 -N '.data | to_entries | .[] | .key + "=" + .value' "$f")
    wait "$!" || {
      echo "$f: its variables can't be read" >&2; return 1
    }
  done
}

# flux_clusters: the clusters of the project in the current folder that Flux runs, one per line:
# those with a kubernetes/<cluster>/<cluster>.autark8s.yaml.
flux_clusters() {
  local d c
  for d in kubernetes/*/; do
    c=${d%/}
    c=${c##*/}
    [[ -f kubernetes/$c/$c.autark8s.yaml ]] && printf '%s\n' "$c"
  done
  return 0
}

# release_commit <owner/repo> <tag>: print the commit <tag> names in github.com/<owner/repo>, or fail unless it is on main
# or on the release branch of the tag's own minor line, release/vX.Y.
release_commit() {
  local repo=${1:?} tag=${2:?} line branch body status sha auth=()
  [[ $tag =~ ^v([0-9]+)\.([0-9]+)\. ]] || {
    echo "$tag of $repo is not a release" >&2; return 1
  }
  line=release/v${BASH_REMATCH[1]}.${BASH_REMATCH[2]}
  [[ -n ${GITHUB_TOKEN:-} ]] && auth=(-K -)
  for branch in main "$line"; do
    body=$(printf 'header = "Authorization: Bearer %s"\n' "${GITHUB_TOKEN:-}" \
      | curl -fsS -m 30 ${auth[@]+"${auth[@]}"} -H 'Accept: application/vnd.github+json' \
        "https://api.github.com/repos/$repo/compare/${branch//\//%2F}...$tag?per_page=1" 2>&1) \
      || {
        echo "cannot ask GitHub whether $tag of $repo is on $branch: $body" >&2; return 1
      }
    status=$(yq -p json -N '.status' <<<"$body")
    sha=$(yq -p json -N '.merge_base_commit.sha' <<<"$body")
    if [[ ($status == behind || $status == identical) && $sha =~ ^[0-9a-f]{40}$ ]]; then
      echo "$sha"
      return 0
    fi
  done
  echo "$tag of $repo is on neither main nor $line" >&2
  return 1
}

# verify_platform <file> <ref> <insecure>: die unless cosign verifies <ref> against an identity of <file>'s keyless verify block.
# For oci://ghcr.io/<owner>/<repo>/kubernetes, the signature must also come from the workflow run on the file's tag, at that tag's
# commit, and the commit must be on the repository's main branch or its own minor line's release/vX.Y.
verify_platform() {
  local file=${1:?} ref=${2:?} insecure=${3:?} q='select(.kind == "OCIRepository") | .spec'
  local n i issuer subject said url tag repo sha args=()
  n=$(yq -N "$q.verify.matchOIDCIdentity | length" "$file")
  [[ $(yq -N "$q.verify.provider" "$file") == cosign && $(yq -N "$q.verify.secretRef // \"\"" "$file") == "" && $n -gt 0 ]] \
    || die "$file: its verify block is not keyless cosign with matchOIDCIdentity, which is all the autark8s tools verify"
  [[ $insecure == true ]] && args+=(--allow-insecure-registry --allow-http-registry)
  url=$(yq -N "$q.url" "$file")
  if [[ $url =~ ^oci://ghcr\.io/([a-z0-9._-]+/[a-z0-9._-]+)/kubernetes$ ]]; then
    repo=${BASH_REMATCH[1]}
    tag=$(yq -N "$q.ref.tag // \"\"" "$file")
    [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] || die "$file: its tag \"$tag\" is not a release, vX.Y.Z or vX.Y.Z-rc.N"
    sha=$(release_commit "$repo" "$tag") || die "$ref is not verified: $tag must name a commit on main or on its line's release branch"
    args+=(--certificate-github-workflow-repository "$repo" --certificate-github-workflow-ref "refs/tags/$tag"
      --certificate-github-workflow-sha "$sha")
  fi
  for ((i = 0; i < n; i++)); do
    issuer=$(yq -N "$q.verify.matchOIDCIdentity[$i].issuer" "$file")
    subject=$(yq -N "$q.verify.matchOIDCIdentity[$i].subject" "$file")
    said=$(cosign verify --certificate-oidc-issuer-regexp "$issuer" --certificate-identity-regexp "$subject" \
      ${args[@]+"${args[@]}"} "$ref" 2>&1 >/dev/null) && return 0
  done
  die "$ref has no valid signature from the identities in $file: $said"
}

# source_key <file>: a hash of all that verify_platform and the pull read from <file>'s OCIRepository.
source_key() {
  local file=${1:?} spec sum
  spec=$(yq -N -o=json -I=0 'select(.kind == "OCIRepository") | .spec | explode(.) | [.url, .ref.tag, .ref.digest, .insecure, .verify]' "$file") || return 1
  if command -v sha256sum >/dev/null; then
    sum=$(sha256sum <<<"$spec") || return 1
  else
    sum=$(shasum -a 256 <<<"$spec") || return 1
  fi
  printf '%s\n' "${sum%% *}"
}

# platform_dir <cluster>: the folder that holds the platform's Kubernetes files for the cluster:
# $AUTARK8S_PLATFORM when it is set, else the release that kubernetes/<cluster>/<cluster>.autark8s.yaml
# pins by digest, verified with cosign when the file has a verify block, and pulled once into
# ${XDG_CACHE_HOME:-$HOME/.cache}/autark8s/kubernetes/<digest>-<source_key>/.
platform_dir() {
  local cluster=${1:?platform_dir: cluster name required}
  if [[ -n ${AUTARK8S_PLATFORM:-} ]]; then
    [[ -d $AUTARK8S_PLATFORM/cluster ]] || die "AUTARK8S_PLATFORM ($AUTARK8S_PLATFORM) is not the platform's kubernetes folder: it has no cluster/"
    (cd -- "$AUTARK8S_PLATFORM" && pwd -P)
    return
  fi
  local root file url digest insecure key cache tmp q='select(.kind == "OCIRepository") | '
  root=${REPO_ROOT:-$(project_root)} || return 1
  file=$root/$(cluster_dir "$cluster")/$cluster.autark8s.yaml
  [[ -f $file ]] || die "no ${file#"$root/"}"
  url=$(yq -N "$q.spec.url" "$file")
  digest=$(yq -N "$q.spec.ref.digest // \"\"" "$file")
  insecure=$(yq -N "$q.spec.insecure // false" "$file")
  [[ $url == oci://* && $digest == sha256:* ]] || die "${file#"$root/"} pins no release by digest"
  key=$(source_key "$file") || die "${file#"$root/"}: cannot hash its OCIRepository"
  cache=${XDG_CACHE_HOME:-$HOME/.cache}/autark8s/kubernetes/${digest#sha256:}-$key
  if [[ ! -d $cache ]]; then
    if [[ $(yq -N "$q.spec.verify // \"\"" "$file") != "" ]]; then
      verify_platform "$file" "${url#oci://}@$digest" "$insecure" || return 1
    fi
    mkdir -p -- "${cache%/*}" || return 1
    tmp=$(mktemp -d "$cache.XXXXXX") || return 1
    local args=()
    [[ $insecure == true ]] && args+=(--insecure-registry)
    local said
    if ! said=$(flux pull artifact "$url@$digest" ${args[@]+"${args[@]}"} --output "$tmp" 2>&1); then
      rm -rf -- "$tmp"
      die "cannot pull $url@$digest: $said"
    fi
    # Two runs may pull at once: the first to finish keeps the name. BSD mv has no -T, so a run
    # that finds the name taken moves its pull inside the winner's folder, and removes it there.
    mv -- "$tmp" "$cache" 2>/dev/null || rm -rf -- "$tmp"
    rm -rf -- "${cache:?}/${tmp##*/}"
    [[ -d $cache ]] || die "cannot keep the pull of $url@$digest in $cache"
  fi
  printf '%s\n' "$cache"
}

# compose_cluster <cluster> <dir>: lay out in the empty folder <dir> the tree Flux builds the cluster
# from: the project's kubernetes/ folder, with the platform's files (platform_dir) as kubernetes/autark8s/.
compose_cluster() {
  local cluster=${1:?compose_cluster: cluster name required}
  local out=${2:?compose_cluster: folder required}
  local root platform
  root=${REPO_ROOT:-$(project_root)} || return 1
  platform=$(platform_dir "$cluster") || return 1
  mkdir -p -- "$out/kubernetes/autark8s" || return 1
  cp -R -- "$root/kubernetes/." "$out/kubernetes/" || return 1
  cp -R -- "$platform/." "$out/kubernetes/autark8s/"
}

# runtime_dir <cluster>: create $XDG_RUNTIME_DIR/autark8s/<cluster> with mode 0700
# and print it. Decrypted credentials live only here, so it refuses anything
# that isn't in memory: tmpfs on Linux, a RAM disk on macOS, which
# has no tmpfs (autark8s-ramdisk; design/secrets.md).
runtime_dir() {
  local cluster=${1:?runtime_dir: cluster name required}
  [[ -n ${XDG_RUNTIME_DIR:-} ]] || die "XDG_RUNTIME_DIR is not set"
  if [[ $(uname -s 2>/dev/null) == Darwin ]]; then
    on_ram_disk "$XDG_RUNTIME_DIR" \
      || die "XDG_RUNTIME_DIR ($XDG_RUNTIME_DIR) is not on a RAM disk: make one with autark8s-ramdisk, and set XDG_RUNTIME_DIR to the folder it prints (design/secrets.md)"
  else
    command -v findmnt >/dev/null 2>&1 \
      || die "cannot tell whether XDG_RUNTIME_DIR ($XDG_RUNTIME_DIR) is on tmpfs: no findmnt (util-linux). Decrypted credentials live only in memory (design/secrets.md)"
    local fstype
    fstype=$(findmnt -no FSTYPE --target "$XDG_RUNTIME_DIR" 2>/dev/null) || true
    [[ $fstype == tmpfs ]] || die "XDG_RUNTIME_DIR ($XDG_RUNTIME_DIR) is not on tmpfs"
  fi
  local dir=$XDG_RUNTIME_DIR/autark8s/$cluster
  (umask 077 && mkdir -p -- "$dir") || die "cannot create $dir"
  # The -- goes before the mode: BSD chmod reads one after it as a path.
  chmod -- 0700 "$XDG_RUNTIME_DIR/autark8s" "$dir" || die "cannot set mode 0700 on $dir"
  printf '%s\n' "$dir"
}

# on_ram_disk <path>: the path is on a disk attached from ram:// (macOS;
# autark8s-ramdisk attaches it with diskutil). df names the path's device; `hdiutil info` lists each attached
# image's image-path, then its devices.
on_ram_disk() {
  local dev
  dev=$(df -P -- "$1" 2>/dev/null | awk 'NR == 2 {print $1}') || return 1
  [[ $dev == /dev/disk* ]] || return 1
  hdiutil info 2>/dev/null | awk -v dev="$dev" -v whole="${dev%s[0-9]*}" '
    /^=+$/ { ram = 0 }
    $1 == "image-path" { ram = ($3 ~ /^ram:\/\//) }
    ram && ($1 == dev || $1 == whole) { found = 1 }
    END { exit !found }'
}

# Put the project's pinned tools (its mise.toml) first on PATH; with no project, tools come from PATH as they are.
if command -v mise >/dev/null 2>&1 && _project=$(project_root 2>/dev/null) && [[ -f $_project/mise.toml ]]; then
  eval "$(mise -C "$_project" env -s bash 2>/dev/null)" || true
fi
unset _project

# topo <cluster> <yq-expr>: evaluate the expression against
# topology/clusters/<cluster>.yaml. Fails when the expression matches nothing.
topo() {
  local cluster=${1:?topo: cluster name required}
  local expr=${2:?topo: yq expression required}
  local file root
  root=$(project_root) || return 1
  file=$root/topology/clusters/$cluster.yaml
  [[ -f $file ]] || die "no topology for cluster $cluster: $file"
  yq -e "$expr" "$file"
}

# The network rules for Ansible. The topology module (tofu/modules/topology) is
# the authority; the network-agreement check compares the two.

# node_cidr <cluster>: the cluster's node network, 10.32.<id>.0/24.
node_cidr() {
  topo "$1" '"10.32.\(.id).0/24"'
}

# node_ip <cluster> <node>: the node's address, 10.32.<id>.<ip_last_octet>.
node_ip() {
  local cluster=${1:?node_ip: cluster name required} node=${2:?node_ip: node name required} octet
  octet=$(N=$node topo "$cluster" '[.node_pools[].nodes | to_entries[] | select(.key == strenv(N)) | .value.ip_last_octet] | .[0]' 2>/dev/null) \
    || die "no node $node in cluster $cluster"
  echo "$(topo "$cluster" '"10.32.\(.id)"').$octet"
}

# first_controlplane <cluster>: the name of the first control plane by name.
first_controlplane() {
  topo "$1" '[.node_pools[] | select(.role == "controlplane") | .nodes | keys | .[]] | sort | .[0]'
}

# first_controlplane_ip <cluster>: the node address of the first control plane by name.
first_controlplane_ip() {
  local name
  name=$(first_controlplane "$1") || return 1
  node_ip "$1" "$name"
}

# controlplanes <cluster>: the names of the cluster's control planes, sorted, one per line.
controlplanes() {
  topo "$1" '[.node_pools[] | select(.role == "controlplane") | .nodes | keys | .[]] | sort | .[]'
}

# node_out_ip <cluster> <node>: the node's way-out address, 10.33.<id>.<ip_last_octet>.
node_out_ip() {
  local ip
  ip=$(node_ip "$1" "$2") || return 1
  echo "10.33.${ip#10.32.}"
}

# cluster_vswitch_file <cluster>: the path of the vSwitch file that lists the cluster, or nothing when none does.
cluster_vswitch_file() {
  local cluster=${1:?cluster_vswitch_file: cluster name required} f files=() root
  root=$(project_root) || return 1
  topo "$cluster" '.name' >/dev/null || return 1
  for f in "$root"/topology/vswitches/*.yaml; do
    [[ -e $f ]] || continue
    C=$cluster yq -e '(.clusters // {}) | has(strenv(C))' "$f" >/dev/null 2>&1 && files+=("$f")
  done
  ((${#files[@]} <= 1)) || die "cluster $cluster is in more than one vSwitch file: ${files[*]##*/}"
  ((${#files[@]} == 1)) || return 0
  echo "${files[0]}"
}

# cluster_vlan <cluster>: the VLAN of the vSwitch file that lists the cluster, or nothing when none does.
cluster_vlan() {
  local cluster=${1:?cluster_vlan: cluster name required} file f vlan root
  root=$(project_root) || return 1
  file=$(cluster_vswitch_file "$cluster") || return 1
  [[ -n $file ]] || return 0
  vlan=$(yq '.vlan // ""' "$file")
  [[ -n $vlan ]] || die "cluster $cluster is on vSwitch $(yq '.name' "$file"), which has no vlan"
  for f in "$root"/topology/vswitches/*.yaml; do
    [[ $f == "$file" || $(yq '.vlan // ""' "$f") != "$vlan" ]] || die "more than one vSwitch file has the vlan $vlan: ${file##*/} ${f##*/}"
  done
  echo "$vlan"
}

# cluster_addresses <cluster>: the cluster's address blocks in its vSwitch file, one JSON object per line, in file order.
cluster_addresses() {
  local cluster=${1:?cluster_addresses: cluster name required} file
  file=$(cluster_vswitch_file "$cluster") || return 1
  [[ -n $file ]] || return 0
  C=$cluster yq -o=json -I=0 '.clusters[strenv(C)].addresses[]' "$file"
}

# cluster_bridge <cluster>: the host bridge the cluster's VMs attach to: br-vlan<vlan> on a vSwitch, else br-local-<id>.
cluster_bridge() {
  local vlan
  vlan=$(cluster_vlan "$1") || return 1
  if [[ -n $vlan ]]; then
    echo "br-vlan$vlan"
  else
    topo "$1" '"br-local-\(.id)"'
  fi
}

# node_mtu: the MTU of every node network, its bridges and their VLANs.
node_mtu() {
  echo 1400
}
