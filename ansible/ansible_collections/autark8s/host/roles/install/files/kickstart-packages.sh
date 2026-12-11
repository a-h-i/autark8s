# shellcheck shell=bash disable=SC2154 # a kickstart fragment: its variables are set where the template includes it
# The kickstart's %post, in the new system: the autark8s key and repository, as the autark8s_repo role keeps them, then every package a host needs.
# dnf checks each package's signature, and the autark8s repository's metadata too.
printf '%s\n' "$autark8s_key" >"$key_file"
printf '%s\n' "$autark8s_repo" >"$repo_file"
dnf install -y epel-release
dnf install -y --setopt=install_weak_deps=False autark8s-host
