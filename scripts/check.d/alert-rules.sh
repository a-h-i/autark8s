# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every alert an overlay builds has a severity of critical, warning or none, a
# summary and a description, and a runbook_url, when it has one, that names a
# file of this repo: the repo's URL is REPO_SYNC_URL of kubernetes/clusters/settings/repo-vars.yaml. Every
# PrometheusRule also passes `promtool check rules`, or `lokitool rules lint`
# when it is labelled autark8s.org/ruler: loki, whose expressions are LogQL.
check_alert_rules() {
  local d built rule alert severity summary description url path repo_url bad=0
  local instance=kubernetes/clusters/base/flux-system/flux-instance.yaml settings=kubernetes/clusters/settings/repo-vars.yaml sync ref name ruler tool tmp out
  sync=$(yq -N '.data.REPO_SYNC_URL' "$settings" 2>/dev/null)
  ref=$(yq -N 'select(.kind == "FluxInstance") | .spec.sync.ref' "$instance" 2>/dev/null)
  if [[ -z $sync || $sync == null ]]; then
    echo "$settings: no REPO_SYNC_URL to build the runbook_url prefix from"
    return 1
  fi
  sync=${sync#ssh://git@}
  repo_url=https://${sync%.git}/blob/${ref#refs/heads/}/
  tmp=$(mktemp -d)
  for d in kubernetes/infrastructure/controllers/* kubernetes/infrastructure/configs/* \
    kubernetes/apps/* kubernetes/clusters/*; do
    [[ -d $d && ${d##*/} != base ]] || continue
    [[ -f $d/kustomization.yaml || -f $d/kustomization.yml || -f $d/Kustomization ]] || continue
    built=$(kustomize build "$d" 2>/dev/null) || continue # the kustomize check reports it
    while IFS=$'\t' read -r rule alert severity summary description url; do
      [[ -n $rule ]] || continue
      case $severity in
        critical | warning | none) ;;
        -)
          echo "$d: $rule, alert $alert: no severity label"
          bad=1
          ;;
        *)
          echo "$d: $rule, alert $alert: severity \"$severity\" is not critical, warning or none"
          bad=1
          ;;
      esac
      [[ $summary != 0 ]] || {
        echo "$d: $rule, alert $alert: no summary annotation"
        bad=1
      }
      [[ $description != 0 ]] || {
        echo "$d: $rule, alert $alert: no description annotation"
        bad=1
      }
      [[ $url == - ]] && continue
      path=${url#"$repo_url"}
      if [[ $path == "$url" ]]; then
        echo "$d: $rule, alert $alert: runbook_url doesn't start with $repo_url"
        bad=1
      elif [[ ! -f ${path%%#*} ]]; then
        echo "$d: $rule, alert $alert: runbook_url names ${path%%#*}, which doesn't exist"
        bad=1
      fi
    done < <(T=$'\t' yq -N 'select(.kind == "PrometheusRule")
      | ((.metadata.namespace // "") + "/" + .metadata.name) as $rule
      | .spec.groups[].rules[] | select(has("alert"))
      | $rule + strenv(T) + .alert + strenv(T) + (.labels.severity // "-")
        + strenv(T) + ((.annotations.summary // "") | length | tostring)
        + strenv(T) + ((.annotations.description // "") | length | tostring)
        + strenv(T) + (.annotations.runbook_url // "-")' <<<"$built")
    while IFS=$'\t' read -r name ruler; do
      NAME=$name yq -N 'select(.kind == "PrometheusRule" and (.metadata.namespace // "") + "/" + .metadata.name == strenv(NAME)) | .spec' <<<"$built" >"$tmp/rules.yaml"
      if [[ $ruler == loki ]]; then
        tool="lokitool rules lint"
        out=$(lokitool rules lint --dry-run "$tmp/rules.yaml" 2>&1) && continue
      else
        tool="promtool check rules"
        out=$(promtool check rules "$tmp/rules.yaml" 2>&1) && continue
      fi
      echo "$d: PrometheusRule $name: $tool failed"
      sed 's/^/  /' <<<"$out"
      bad=1
    done < <(T=$'\t' yq -N 'select(.kind == "PrometheusRule")
      | (.metadata.namespace // "") + "/" + .metadata.name + strenv(T) + (.metadata.labels["autark8s.org/ruler"] // "mimir")' <<<"$built")
  done
  rm -rf "$tmp"
  return "$bad"
}
