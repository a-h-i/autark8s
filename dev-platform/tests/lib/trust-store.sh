# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The workstation's system trust store, Fedora's or Debian's, as the network daemon changes it. Sourced by a run script
# that defines `die`.
#   anchors          the folder of the store's anchors
#   bundle           the bundle TLS clients read
#   purpose_bundles  the bundles of other purposes, email and code signing; Debian's store has none
#   java_store       the Java keystore made from the store, which exists on Debian once Java is installed
# shellcheck shell=bash
# shellcheck disable=SC2034 # read by the scripts that source this file

if [[ -x /usr/bin/update-ca-trust ]]; then
  anchors=/etc/pki/ca-trust/source/anchors anchor_suffix=.pem
  bundle=/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem
  purpose_bundles=(/etc/pki/ca-trust/extracted/pem/{email,objsign}-ca-bundle.pem)
  java_store=/etc/pki/ca-trust/extracted/java/cacerts
  store_tool=(update-ca-trust extract)
else
  anchors=/usr/local/share/ca-certificates anchor_suffix=.crt
  bundle=/etc/ssl/certs/ca-certificates.crt
  purpose_bundles=()
  java_store=/etc/ssl/certs/java/cacerts
  store_tool=(update-ca-certificates --fresh)
fi

# require_store: ends the run unless the workstation has one of the two stores.
require_store() {
  command -v "${store_tool[0]}" >/dev/null || [[ -x /usr/sbin/${store_tool[0]} ]] || die "this proof needs Fedora's trust store (update-ca-trust) or Debian's (update-ca-certificates)"
  [[ -d $anchors ]] || die "the trust store has no folder $anchors"
}

# anchor_of <uid>: the file of a user's root in the store.
anchor_of() {
  echo "$anchors/autark8s-dev-uid-$1$anchor_suffix"
}

# rebuild_store: makes the bundles again from the anchors.
rebuild_store() {
  sudo "${store_tool[@]}"
}

# store_sums: the anchors of the store, the sums of its bundles, and on Debian the names OpenSSL finds a certificate by.
store_sums() {
  ls -1A "$anchors"
  sha256sum "$bundle" "${purpose_bundles[@]}"
  [[ $bundle != /etc/ssl/certs/* ]] || ls -1A /etc/ssl/certs
}
