#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the smartctl_exporter role's smart-selftest script, rendered by Ansible on this machine and run against a
# stub smartctl that plays two drives, one of them still running a self-test.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  stub=$BATS_TEST_TMPDIR/smartctl
  calls=$BATS_TEST_TMPDIR/calls
  script=$BATS_TEST_TMPDIR/smart-selftest
  # The drives are two character devices that exist everywhere; /dev/zero is the one that is busy.
  cat >"$stub" <<EOS
#!/bin/sh
echo "\$*" >>"$calls"
case \$1 in
  --scan) printf '/dev/null -d scsi # /dev/null, SCSI device\n/dev/zero -d scsi # /dev/zero, SCSI device\n'; exit 0 ;;
esac
for arg in "\$@"; do dev=\$arg; done
[ "\$dev" = /dev/zero ] && [ ! -e "$BATS_TEST_TMPDIR/idle" ] || exit 0
# Like smartctl: -q errorsonly silences the message, the exit status stays.
case "\$*" in *errorsonly*) ;; *) printf "Can't start self-test without aborting current test (90%% remaining),\nadd '-t force' option to override, or run 'smartctl -X' to abort test.\n" ;; esac
exit 4
EOS
  chmod +x "$stub"
  render
}

# render: renders the script into $script, calling the stub in place of /usr/sbin/smartctl.
render() {
  run ansible localhost -i localhost, -c local -m ansible.builtin.template \
    -a "src=$repo/ansible/ansible_collections/autark8s/host/roles/smartctl_exporter/templates/smart-selftest.j2 dest=$script.tmpl mode=0755"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  sed "s|/usr/sbin/smartctl|$stub|g" "$script.tmpl" >"$script"
  chmod +x "$script"
}

@test "a drive that refuses the test fails the run, and the log says why" {
  run "$script" long
  [ "$status" -eq 1 ] || {
    echo "status $status: $output"; return 1
  }
  [[ $output == *"/dev/zero: the long self-test didn't start"* ]]
  [[ $output == *"Can't start self-test without aborting current test"* ]]
  [[ $output == *"exit 4"* ]]
}

@test "a drive that refuses the test doesn't stop the others from getting it" {
  run "$script" short
  [ "$status" -eq 1 ]
  grep -qx -- "-t short /dev/null" <(sed 's/-q errorsonly //' "$calls")
}

@test "a run where every drive starts the test is silent and succeeds" {
  touch "$BATS_TEST_TMPDIR/idle"
  run "$script" long
  [ "$status" -eq 0 ] || {
    echo "status $status: $output"; return 1
  }
  [ -z "$output" ]
}
