#!/bin/sh
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The static checks and the script tests, on the BSD tools.
# Runs inside the bsd-userland image, on the checkout mounted at /tmp/home/src
# (images/bsd-userland/run). Usage: bsd-userland-suite [CHECK ARGS...]
# CHECK ARGS go to autark8s-check for the platform's own files; the default leaves out
# talos-validate, which pulls an image and needs podman or Docker, and format, whose
# Prettier needs mise's node, which the image leaves out. Neither depends on the BSD tools. The example project's
# checks run after them.
# The kustomize check's schemas are cached in the checkout's .cache/, which the container
# shares; a cold cache needs the network once.
set -u
cd /tmp/home/src || exit 1

# Refuse an image that drifted: on GNU tools, everything would pass and prove
# nothing; on a bash older than 5, the scripts refuse to run.
version=$(bash -c 'echo "$BASH_VERSION"' 2>/dev/null)
case $version in
  [5-9].* | [1-9][0-9].*) ;;
  *)
    echo "bsd-userland: bash on PATH is ${version:-missing}, not 5 or later: install bash 5" >&2; exit 2
    ;;
esac
if sed --version >/dev/null 2>&1; then
  echo "bsd-userland: sed on PATH is GNU sed, not BSD sed" >&2
  exit 2
fi

# ssh-keygen refuses a uid with no passwd entry; the image leaves the file
# writable for this.
if ! getent passwd "$(id -u)" >/dev/null; then
  echo "dev:x:$(id -u):$(id -g):dev:$HOME:/bin/sh" >>/etc/passwd
fi

[ $# -gt 0 ] || set -- --skip talos-validate --skip format

# The Ansible collections ansible-lint resolves modules from; with them
# installed already, this does nothing.
mise run ansible-deps || exit 1
# Before the two parallel runs below, which both read the diagram generator's packages.
mise run diagrams-deps || exit 1

out=$(mktemp -d) || exit 1
{
  mise exec -- autark8s-check --root . --checks scripts/check.d "$@" \
    && mise exec -- scripts/check-fixture
} >"$out/check" 2>&1 &
check=$!
mise run test >"$out/test" 2>&1 &
test=$!
wait "$check"
check_status=$?
wait "$test"
test_status=$?

echo "== autark8s-check $*"
cat "$out/check"
echo "== bats tests/scripts"
cat "$out/test"
echo "== bsd-userland: bash $version; autark8s-check exited $check_status, the tests $test_status"
[ "$check_status" -eq 0 ] && [ "$test_status" -eq 0 ]
