#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# How a cluster gets its DNS records and certificates end to end: a new cluster by stating `dns`, a cluster from v0.1
# that lists the v0.1 components until its project moves it, and the reference project, which is on the stated way.
# The fixture project and the reference project are copied; sync, check and the layers' builds run on the copies.

setup_file() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  (cd "$repo/cli" && go build -ldflags "-X main.version=v0.2.0" -o "$BATS_FILE_TMPDIR/bin/autark8s" ./autark8s)
  # The reference project pins the driver's release; the images its generated files name carry that version.
  local pinned
  pinned=$(yq -p toml -oy '.tools."autark8s-dns-route53"[0].version' "$repo/examples/reference/mise.lock")
  (cd "$repo/adi/drivers/route53" && go build -ldflags "-X main.version=$pinned" -o "$BATS_FILE_TMPDIR/bin/autark8s-dns-route53" ./cmd/autark8s-dns-route53)
}

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  PATH=$BATS_FILE_TMPDIR/bin:$PATH
  export KUBECONFORM_CACHE=${KUBECONFORM_CACHE:-$repo/.cache/kubeconform}
  export AUTARK8S_PLATFORM=$repo/kubernetes HOME=$BATS_TEST_TMPDIR
  fx=$BATS_TEST_TMPDIR/project
}

# copy_project <name>: a copy of fixture-projects/<name> or, for "reference", of examples/reference, in $fx, without its tool pins so the CLI runs the tools on PATH.
copy_project() {
  if [ "$1" = reference ]; then
    cp -R "$repo/examples/reference" "$fx"
  else
    cp -R "$repo/fixture-projects/$1" "$fx"
  fi
  rm -f "$fx/mise.toml" "$fx/mise.lock"
  export AUTARK8S_PROJECT=$fx
  cd "$fx" || return
}

# v01_entries <cluster>: the v0.1 DNS entries the cluster's own controllers and configs kustomizations list, one per line.
v01_entries() {
  local layer
  for layer in controllers configs; do
    yq -N '(.resources // []) + (.components // []) | .[]' "kubernetes/$1/$layer/kustomization.yaml"
  done | rg '^\.\./\.\./autark8s/(controllers/external-dns|configs/letsencrypt-dns01)(/provider/.*)?$' || true
}

# generated_dns <cluster>: fails unless sync's generated folders list the cluster's external-dns, the bridge and the DNS-01 issuer.
generated_dns() {
  local listed
  listed=$(yq -N '.resources[]' "kubernetes/$1/controllers/generated/kustomization.yaml" "kubernetes/$1/configs/generated/kustomization.yaml")
  local want
  for want in external-dns-main controllers/adi-bridge configs/letsencrypt-dns01; do
    [[ $listed == *"$want"* ]] || {
      echo "the generated folders of $1 do not list $want:"
      echo "$listed"; return 1
    }
  done
}

@test "a cluster that lists v0.1's DNS entries and has no writer file is left alone by check and sync" {
  copy_project forgejo
  [ "$(v01_entries observability | wc -l)" -eq 4 ]
  run autark8s cluster sync observability --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  run autark8s check --only kustomize --only dns-provider
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "a cluster moves to its writer file alone, and the cluster that has not moved is as it was" {
  copy_project forgejo
  local controllers=kubernetes/observability/controllers configs=kubernetes/observability/configs
  autark8s secret new --k8s-secret external-dns/dns-main "$controllers/dns-main.sops.yaml" access_key_id secret_access_key >/dev/null
  yq -i 'del(.resources[] | select(test("controllers/external-dns$|external-dns-aws"))) | del(.components[] | select(test("external-dns/provider/")))' "$controllers/kustomization.yaml"
  yq -i 'del(.resources[] | select(test("letsencrypt-dns01$|cert-manager-route53"))) | del(.components)' "$configs/kustomization.yaml"
  run autark8s cluster sync observability --files-only
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(v01_entries observability)" = "" ]
  generated_dns observability
  run autark8s check --only kustomize
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(v01_entries production | wc -l)" -eq 4 ]
  run autark8s cluster sync production --check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "a project made by init states its domain and ACME address in autark8s.yaml, has no DNS settings file and passes check" {
  autark8s init "$fx" >/dev/null
  rm "$fx/mise.toml"
  git -C "$fx" init -q
  [ ! -e "$fx/kubernetes/settings/azure-dns-vars.yaml" ]
  [ ! -e "$fx/kubernetes/settings/dns-vars.yaml" ]
  [ "$(yq '.dns.infra.zone + " " + .dns.acme_email' "$fx/autark8s.yaml")" = "infra.example.com admin@example.com" ]
  cd "$fx" || return
  run autark8s check
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "a cluster of a new project gets external-dns, the bridge and the issuer by stating dns, and passes check" {
  local S=$BATS_TEST_TMPDIR
  age-keygen -o "$S/age.key" 2>/dev/null
  export SOPS_AGE_KEY_FILE=$S/age.key
  fx=$S/new
  export AUTARK8S_PROJECT=$fx
  autark8s init "$fx" >/dev/null
  rm "$fx/mise.toml"
  mkdir -p "$fx/topology/hosts"
  cp "$repo/fixture-projects/forgejo/topology/hosts/ryzen-8700.yaml" "$fx/topology/hosts/"
  cd "$fx" || return
  git init -q
  printf 'repo:\n  url: ssh://git@github.com/example-org/example-project\n' >>autark8s.yaml
  autark8s admin add ada --age "$(age-keygen -y "$S/age.key")" >/dev/null
  yq -i '.dns.infra = {"zone": "infra.example.com", "provider": "main"} | .dns.providers.main = {"driver": "route53", "settings": {"region": "us-east-1"}, "credentials": "dns/main.sops.yaml"}' autark8s.yaml
  run autark8s cluster add web --host ryzen-8700 --api-hostname k8s.web.infra.example.com \
    --state-s3-bucket tofu-state --state-s3-endpoint https://s3.example.com --state-s3-region region-1 --modules "$repo/tofu/modules" \
    --digest "sha256:$(printf "ab%.0s" {1..32})"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  autark8s cluster component add web infra:alloy:write-local >/dev/null
  autark8s secret new dns/main.sops.yaml access_key_id secret_access_key >/dev/null
  autark8s secret new --k8s-secret external-dns/dns-main kubernetes/web/controllers/dns-main.sops.yaml access_key_id secret_access_key >/dev/null
  run autark8s cluster sync web --files-only
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  generated_dns web
  yq -e '.providers.main.driver == "route53"' kubernetes/web/controllers/generated/bridge.yaml
  local file key
  for file in tofu/clusters/web/backend.sops.yaml dns/main.sops.yaml; do
    for key in access_key_id secret_access_key; do sops set "$file" "[\"$key\"]" '"throwaway"'; done
  done
  for key in access_key_id secret_access_key; do sops set kubernetes/web/controllers/dns-main.sops.yaml "[\"stringData\"][\"$key\"]" '"throwaway"'; done
  run autark8s check --skip tofu-validate
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "the reference project is on the stated way: no v0.1 DNS entry, no difference from sync, and its layers build" {
  copy_project reference
  local c
  for c in ci observability production; do
    [ "$(v01_entries "$c")" = "" ] || {
      echo "$c lists $(v01_entries "$c")"; return 1
    }
    run autark8s cluster sync "$c" --check
    [ "$status" -eq 0 ] || {
      echo "$c: $output"; return 1
    }
  done
  run autark8s check --only kustomize
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}
