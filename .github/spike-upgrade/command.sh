#!/usr/bin/env bash
# Spike: can a throwaway project make `autark8s cluster talosconfig` reach a docker cluster?
set -euo pipefail
work=$(mktemp -d)
project=$work/project
ip=10.32.9.2
export TALOSCONFIG="$work/talosconfig" SOPS_AGE_KEY_FILE="$work/age.key" XDG_RUNTIME_DIR=/dev/shm/spike-runtime
mkdir -p "$project/topology/clusters" "$project/talos/cmd" "$XDG_RUNTIME_DIR"
go build -C cli -o "$work/autark8s" ./autark8s

talosctl cluster create docker --name cmd --kubernetes-version 1.37.3 --workers 1 --subnet 10.32.9.0/24 \
  --talosconfig-destination "$TALOSCONFIG"

: >"$project/autark8s.yaml"
cat >"$project/topology/clusters/cmd.yaml" <<YAML
name: cmd
id: 9
api_hostname: $ip
node_pools:
  controlplane:
    role: controlplane
    nodes:
      cmd-cp-1: { ip_last_octet: 2 }
  services:
    role: worker
    nodes:
      cmd-worker-1: { ip_last_octet: 3 }
YAML

# The cluster's own OS CA, read back from the control plane, becomes the project's secrets.
secrets=$project/talos/cmd/secrets.sops.yaml
talosctl -n "$ip" get mc v1alpha1 -o yaml | yq 'select(.spec != null) | .spec' \
  | yq 'select(.machine.ca.key != null) | {"certs": {"os": .machine.ca}}' >"$secrets"
[ -s "$secrets" ]
age-keygen -o "$SOPS_AGE_KEY_FILE"
sops encrypt --age "$(age-keygen -y "$SOPS_AGE_KEY_FILE")" --in-place "$secrets"

talosconfig=$("$work/autark8s" --project "$project" cluster talosconfig cmd)
talosctl --talosconfig "$talosconfig" version
talosctl --talosconfig "$talosconfig" upgrade-k8s --to 1.37.4 --dry-run | head -20
echo "REACHED: the command's talosconfig drives the docker cluster"
talosctl cluster destroy --name cmd
rm -rf "$work" "$XDG_RUNTIME_DIR"
