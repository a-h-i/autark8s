# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every alert a cluster's folders build has a severity of critical, warning or none, a summary and a
# description. A runbook_url, when it has one, names a file that exists: under the project's own
# URL (REPO_SYNC_URL of kubernetes/settings/repo-vars.yaml, at the branch Flux syncs), a file of
# the project; under another URL of the same form, a file of the platform's sources, checked when
# they are at hand ($AUTARK8S_PLATFORM is their kubernetes/ folder). A page of https://autark8s.org/
# is accepted as it is. Every PrometheusRule also passes
# `promtool check rules`, or `lokitool rules lint` when it is labelled autark8s.org/ruler: loki,
# whose expressions are LogQL. Passes when the project has no cluster on Flux.
check_alert_rules() {
  local c d dir built rule alert severity summary description url path repo_url bad=0
  local settings=kubernetes/settings/repo-vars.yaml sync ref name ruler tool tmp out tree sources=
  c=$(flux_clusters | head -n 1)
  [[ -n $c ]] || return 0
  sync=$(yq -N '.data.REPO_SYNC_URL' "$settings" 2>/dev/null)
  if [[ -z $sync || $sync == null ]]; then
    echo "$settings: no REPO_SYNC_URL to build the runbook_url prefix from"
    return 1
  fi
  tree=$(cluster_tree "$c") || return 0 # the kustomize check reports it
  ref=$(yq -N 'select(.kind == "FluxInstance") | .spec.sync.ref' "$tree/kubernetes/autark8s/cluster/flux-system/flux-instance.yaml" 2>/dev/null)
  sync=${sync#ssh://git@}
  repo_url=https://${sync%.git}/blob/${ref#refs/heads/}/
  [[ -z ${AUTARK8S_PLATFORM:-} ]] || sources=$(cd -- "$AUTARK8S_PLATFORM/.." && pwd -P)
  tmp=$(mktemp -d)
  while IFS=$'\t' read -r _ d dir; do
    built=$(kustomize build "$dir" 2>/dev/null) || continue # the kustomize check reports it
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
      if [[ $path != "$url" ]]; then
        [[ -f ${path%%#*} || (-n $sources && -f $sources/${path%%#*}) ]] || {
          echo "$d: $rule, alert $alert: runbook_url names ${path%%#*}, which doesn't exist"
          bad=1
        }
      elif [[ $url =~ ^https://[^/]+/[^/]+/[^/]+/blob/[^/]+/(.+)$ ]]; then
        path=${BASH_REMATCH[1]}
        [[ -z $sources || -f $sources/${path%%#*} ]] || {
          echo "$d: $rule, alert $alert: runbook_url names ${path%%#*}, which the platform's sources lack"
          bad=1
        }
      elif [[ $url != https://autark8s.org/?* ]]; then
        echo "$d: $rule, alert $alert: runbook_url is neither a page of https://autark8s.org/ nor a file's URL in a repository (https://<host>/<owner>/<repo>/blob/<branch>/<path>)"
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
  done < <(cluster_builds)
  rm -rf "$tmp"
  return "$bad"
}
