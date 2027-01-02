# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# shellcheck shell=bash disable=SC2034
# What the journey's projects are made with, whatever the version. Sourced by make/ and by the manual steps.
# The journey sets JOURNEY_AGE_RECIPIENT and JOURNEY_SSH_KEY, the admin's public keys.
set -euo pipefail

zone=platform.example.com
acme_email=ops@example.com
idp=login.example.com
repository=example-org/platform
clusters=(obs edge ci)
# An adopter's cluster keeps its versions through an update, so the older project and the new one are given the same.
cluster_versions=(--talos-version v1.14.7 --kubernetes-version v1.37.3)
# The cluster with resolvers of its own.
resolvers='{"primary": "192.0.2.53", "secondary": "192.0.2.54"}'
# The clusters that keep their DNS at a provider.
dns_clusters=(obs edge)
bucket=state
bucket_region=region-1
bucket_endpoint=https://s3.example.com

# fill FILE KEY...: gives each key of an encrypted file a dummy value.
fill() {
  local file=$1 key
  shift
  for key in "$@"; do sops set "$file" "[\"$key\"]" "\"value-$key\""; done
}

# fill_secret FILE KEY...: the same for a Kubernetes Secret.
fill_secret() {
  local file=$1 key
  shift
  for key in "$@"; do sops set "$file" "[\"stringData\"][\"$key\"]" "\"value-$key\""; done
}

# asked_secrets LOG COMMAND...: makes each Secret the CLI's output in LOG asks for, with COMMAND, and fills it. It reads the line of
# v0.2 and the command that later releases give.
asked_secrets() {
  local log=$1 file name keys
  shift
  while IFS='|' read -r file name keys; do
    [[ ! -e $file ]] || continue
    # The keys are separate words.
    # shellcheck disable=SC2086
    "$@" "$name" "$file" $keys </dev/null
    # shellcheck disable=SC2086
    fill_secret "$file" $keys
  done < <(sed -nE -e 's/^ +add +([^ ]+\.sops\.yaml): the Secret ([^,]+), with (.*)$/\1|\2|\3/p' \
    -e 's/^.*`autark8s secret new ([^ ]+\.sops\.yaml) (.+) --k8s-secret ([^ `]+)`$/\1|\3|\2/p' "$log" | sort -u)
}

# describe_host FILE: the hardware and the storage of the project's one host.
describe_host() {
  yq -i '.reserve_mib = 16384
    | .storage = {"system": {"on": "nvme-A", "boot_gib": 1, "root_gib": 40, "encrypted": true, "fs": "xfs"},
        "volume_groups": {"vms": {"on": "nvme-A", "encrypted": true}, "data": {"on": "nvme-B", "encrypted": true}}}
    | .hardware.uplink.mac = "00:00:5e:00:53:01"
    | .hardware.drives = [{"id": "nvme-A", "capacity_gib": 1788, "type": "nvme", "model": "M"},
        {"id": "nvme-B", "capacity_gib": 1788, "type": "nvme", "model": "M"}]' "$1"
}

# add_workers CLUSTER: a worker with a data disk.
add_workers() {
  name=$1-w1 yq -i '.node_pools.workers = {"role": "worker", "nodes": {strenv(name): {"host": "h1", "vcpu": 4,
    "cpu_pool": "shared", "cpu_shares": 1024, "memory_mib": 8192, "storage_pool": "vms", "system_disk_gib": 40,
    "data_disks": {"nvme": {"gib": 200, "storage_pool": "data"}}, "ip_last_octet": 21}}}' "topology/clusters/$1.yaml"
}

# address_vswitch FILE: the addresses of the ingress vSwitch.
address_vswitch() {
  yq -i '.subnets = [{"ip": "192.0.2.0", "mask": 29, "gateway": "192.0.2.1"}]
    | .clusters.obs.addresses = [{"ip": "192.0.2.2", "prefix": 32}] | .clusters.edge.addresses = []' "$1"
}

# use_idp: the project's OpenID Connect provider.
use_idp() {
  local file
  for file in kubernetes/settings/operator-oidc-vars.yaml talos/oidc.yaml; do
    sed "s/idp\.example\.com/$idp/g" "$file" >"$file.new"
    cat "$file.new" >"$file"
    rm "$file.new"
  done
}

# use_store: the object store of the stack of obs.
use_store() {
  local file
  for file in kubernetes/obs/apps/lgtm/object-storage.yaml kubernetes/obs/apps/lgtm/object-storage-egress.yaml; do
    sed 's/s3\.region-1\.example\.com/objects.example.net/g; s/example-observability-/journey-/g' "$file" >"$file.new"
    cat "$file.new" >"$file"
    rm "$file.new"
  done
}

# lock_providers: each root's provider lock, made once the plugin cache has the providers: OpenTofu records more hashes of one it
# downloads than of one it finds there. One at a time: the cache is not safe to fill twice at once.
lock_providers() {
  local cluster root
  for cluster in "${clusters[@]}"; do
    root=tofu/clusters/$cluster
    flock "$TF_PLUGIN_CACHE_DIR/.lock" tofu -chdir="$root" init -backend=false -input=false >/dev/null
    rm "$root/.terraform.lock.hcl"
    flock "$TF_PLUGIN_CACHE_DIR/.lock" tofu -chdir="$root" init -backend=false -input=false >/dev/null
  done
}

# state_dns: states the project's DNS provider and each cluster's writer, and pins the provider's driver.
# The project has one provider for its infra zone, so the cluster that v0.1 had at Azure moves to Route 53.
state_dns() {
  local cluster
  yq -i '.dns.infra.provider = "main" | .dns.providers.main = {"driver": "route53",
    "settings": {"region": "us-east-1"}, "credentials": "dns/main.sops.yaml"}' autark8s.yaml
  for cluster in "${dns_clusters[@]}"; do
    arn=arn:aws:iam::123456789012:user/autark8s-$cluster yq -i '.dns.writers.main = strenv(arn)' "topology/clusters/$cluster.yaml"
  done
  awk '
    /^\[tools\]\r?$/ {
      print "[tools.autark8s-dns-route53]\nversion = \"0.2\"\nversion_prefix = \"adi/drivers/route53/v\""
      print "matching_regex = \"^autark8s-dns-route53-\"\n"
    }
    { print }
    /^\[tool_alias\]\r?$/ { print "autark8s-dns-route53 = \"github:a-h-i/autark8s\"" }
  ' mise.toml >mise.toml.new
  cat mise.toml.new >mise.toml
  rm mise.toml.new
  mise install --quiet autark8s-dns-route53
  mise lock --quiet
  autark8s secret new dns/main.sops.yaml access_key_id secret_access_key
  fill dns/main.sops.yaml access_key_id secret_access_key
}

# give_writer CLUSTER: the credentials the cluster writes its DNS with.
give_writer() {
  local file=kubernetes/$1/controllers/dns-main.sops.yaml
  autark8s secret new --k8s-secret external-dns/dns-main "$file" access_key_id secret_access_key
  fill_secret "$file" access_key_id secret_access_key
}

# sync_files: every cluster's derived files. Never a sync that reaches a provider.
sync_files() {
  local cluster
  for cluster in "${clusters[@]}"; do autark8s cluster sync "$cluster" --files-only; done
}

# own_script COMMAND...: the adopter's own script, which runs each COMMAND.
own_script() {
  mkdir -p scripts
  printf '#!/usr/bin/env bash\nset -euo pipefail\n' >scripts/look.sh
  printf '%s\n' "$@" >>scripts/look.sh
  chmod +x scripts/look.sh
}
