#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by the scripts of this folder, which run from the repository's root. It ends the script when
# packaging/distributions.yaml or a unit.yaml is in a form yaml_list does not read, or a unit.yaml names no distribution.
#   units                    every unit: a folder of packaging/ with a unit.yaml
#   yaml_list FILE KEY       the items of the line `KEY: [item, ...]` of FILE, one a line
#   package_format DIST      the format of a distribution's packages: deb or rpm
#   built_for_format UNIT FORMAT  whether a distribution the unit is built for has packages of FORMAT
#   releases [UNIT...]       a line `DIST RELEASE` for each release packaging/distributions.yaml lists, or with a
#                            UNIT, for each of a distribution one of the units is built for
#   require_release DIST RELEASE [UNIT...]  ends the script unless releases has that line
#   package_versions FOLDER FORMAT  the packages a unit's folder makes, by its changelog: <name>-<version>-<release> for an
#                            RPM, without the release's distribution, and <name>_<version> for a deb. It refuses an
#                            epoch, which no file name holds
#   has_package PACKAGE FORMAT  whether the file names on stdin have the package, one of package_versions, for this architecture
#   rpm_primary REPOMD       the path of the package list a repomd.xml names
#   rpm_index TREE           the file names the index of an RPM repository's tree lists, one a line. Needs zstd
#   repo_folder DIST         the folder of a distribution in the RPM repository: its ID in /etc/os-release
#   repo_file DIST URL       the <folder>/autark8s.repo a machine adds the RPM repository at URL with
#   public_key               the packages' public key: the file the host collection gives the hosts

# shellcheck disable=SC2034 # Read by the scripts that source this file.
public_key=ansible/ansible_collections/autark8s/host/roles/autark8s_repo/files/RPM-GPG-KEY-autark8s

units() {
  local file
  for file in packaging/*/unit.yaml; do
    basename "$(dirname "$file")"
  done
}

yaml_list() {
  sed -nE "s/^$2:[[:space:]]*\[([^]]*)\].*/\1/p" "$1" | tr ',' '\n' | tr -d ' "' | sed '/^$/d'
}

package_format() {
  case $1 in
    debian | ubuntu) echo deb ;;
    *) echo rpm ;;
  esac
}

package_versions() {
  local packages
  packages=$("${2}_versions" "$1") || return 1
  [[ $packages != *:* ]] || {
    echo "$1: a version with an epoch is not supported: ${packages//$'\n'/ }" >&2
    return 1
  }
  [[ -z $packages ]] || echo "$packages"
}

deb_versions() {
  [[ -f $1/debian/changelog && -f $1/debian/control ]] || return 0
  awk 'NR == FNR { if (FNR == 1) { version = $2; gsub(/^\(|\)$/, "", version) } next }
    $1 == "Package:" { print $2 "_" version }' "$1/debian/changelog" "$1/debian/control"
}

rpm_versions() {
  local spec
  for spec in "$1"/*.spec; do
    [[ -f $spec ]] || continue
    awk '$1 == "Name:" { names[++n] = name = $2 }
      $1 == "%package" { names[++n] = $2 == "-n" ? $3 : name "-" $2 }
      $1 == "%changelog" { entries = 1 }
      entries && version == "" && $1 == "*" { version = $NF }
      END { for (i = 1; i <= n; i++) print names[i] "-" version }' "$spec"
  done
}

has_package() {
  awk -v package="$1" -v format="$2" '
    index($0, package) == 1 {
      rest = substr($0, length(package) + 1)
      if (rest ~ (format == "deb" ? "^_(amd64|all)[.]deb$" : "^[.][a-z][^-]*[.](x86_64|noarch)[.]rpm$")) found = 1
    }
    END { exit !found }'
}

rpm_primary() {
  sed -nE 's/.*<location href="(repodata\/[^"]*-primary\.xml\.(zst|gz))".*/\1/p' "$1"
}

rpm_index() {
  local primary unpack=(gzip)
  primary=$(rpm_primary "$1/repodata/repomd.xml")
  [[ $primary != *.zst ]] || unpack=(zstd --quiet)
  [[ -n $primary ]] && "${unpack[@]}" --decompress --stdout <"$1/$primary" >"$1/repodata/primary.xml" || return 1
  sed -nE 's/.*<location [^>]*href="([^"]*\/)?([^"/]+)".*/\2/p' "$1/repodata/primary.xml"
  rm "$1/repodata/primary.xml"
}

repo_folder() {
  case $1 in
    alma) echo almalinux ;;
    *) echo "$1" ;;
  esac
}

repo_file() {
  cat <<REPO
[autark8s]
name=autark8s
baseurl=$2/$(repo_folder "$1")/\$releasever/\$basearch/
enabled=1
gpgcheck=1
repo_gpgcheck=1
gpgkey=$2/RPM-GPG-KEY-autark8s
REPO
}

built_for_format() {
  local dist
  while IFS= read -r dist; do
    [[ $(package_format "$dist") != "$2" ]] || return 0
  done < <(yaml_list "packaging/$1/unit.yaml" distributions)
  return 1
}

releases() {
  local unit dist release wanted=''
  if [[ $# -eq 0 ]]; then
    wanted=$(sed -nE 's/^([a-z0-9-]+):.*/\1/p' packaging/distributions.yaml)
  fi
  for unit in "$@"; do
    [[ -f packaging/$unit/unit.yaml ]] || {
      echo "no unit: packaging/$unit/unit.yaml" >&2
      return 1
    }
    wanted+=$(yaml_list "packaging/$unit/unit.yaml" distributions)$'\n'
  done
  while IFS= read -r dist; do
    while IFS= read -r release; do
      echo "$dist $release"
    done < <(yaml_list packaging/distributions.yaml "$dist")
  done < <(sort -u <<<"$wanted" | sed '/^$/d')
}

require_release() {
  local dist=$1 release=$2 listed for=''
  shift 2
  [[ $# -eq 0 ]] || for=" that $* is built for"
  listed=$(releases "$@") || exit 1
  grep -qxF "$dist $release" <<<"$listed" || {
    echo "packaging/distributions.yaml lists no release $release of $dist$for" >&2
    exit 1
  }
}

# check_lists FILE: ends the script unless every line of FILE is blank, a comment or a list yaml_list reads.
check_lists() {
  local item='("[A-Za-z0-9._/-]+"|[A-Za-z0-9._/-]+)' bad
  bad=$(grep -nvE "^[[:space:]]*(#.*)?\$|^[a-z0-9-]+:[[:space:]]*\[ *($item( *, *$item)*)? *\][[:space:]]*(#.*)?\$" "$1") || [[ $? -eq 1 ]] || exit 1
  [[ -z $bad ]] || {
    echo "$1: every line must be \`key: [item, ...]\` or a comment, not:"$'\n'"$bad" >&2
    exit 1
  }
}

check_lists packaging/distributions.yaml
for file in packaging/*/unit.yaml; do
  check_lists "$file"
  [[ -n $(yaml_list "$file" distributions) ]] || {
    echo "$file: no distributions: [<distribution>, ...]" >&2
    exit 1
  }
done
unset file
