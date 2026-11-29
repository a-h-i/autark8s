# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests of the macOS RAM disk (`load macos-stubs`).

# macos_stubs: puts stubs of macOS's uname, df, hdiutil and diskutil in
# $BATS_TEST_TMPDIR/bin, which the test puts first on PATH, so the RAM-disk
# code runs on Linux, in the BSD-userland image and on a Mac alike.
#   - uname -s prints Darwin; findmnt, which macOS lacks, fails.
#   - diskutil image attach --noMount ram://<n> prints /dev/disk4 and marks it
#     attached; STUB_ATTACH_FAILS=1 makes it fail. diskutil eject <disk or
#     volume> marks it detached.
#   - diskutil erasevolume HFS+ <name> <dev> creates $RAMDISK_VOLUMES/<name>
#     and $STUB_RAM_MOUNT (the RAM disk's mount); STUB_ERASE_FAILS=1 makes it fail.
#   - hdiutil info lists a disk image at /dev/disk3 that isn't a RAM disk and,
#     once attached, the RAM disk at /dev/disk4. hdiutil does nothing else.
#   - df -P <path> says /dev/disk4 for a path under $STUB_RAM_MOUNT, /dev/disk3s1
#     under $STUB_IMAGE_MOUNT, and /dev/disk1s1 for anything else.
# Every call is logged, one line each, to $BATS_TEST_TMPDIR/calls.
macos_stubs() {
  local bin=$BATS_TEST_TMPDIR/bin
  mkdir -p "$bin"
  export STUB_STATE=$BATS_TEST_TMPDIR/stub-state
  mkdir -p "$STUB_STATE"
  cat > "$bin/uname" <<'EOF'
#!/bin/sh
echo Darwin
EOF
  cat > "$bin/hdiutil" <<'EOF'
#!/bin/sh
echo "hdiutil $*" >> "$BATS_TEST_TMPDIR/calls"
case $1 in
  info)
    printf 'framework       : 671\ndriver          : 10.0\n================================================\n'
    printf 'image-path      : /Users/someone/Downloads/tool.dmg\nimage-alias     : /Users/someone/Downloads/tool.dmg\n'
    printf '/dev/disk3\tGUID_partition_scheme\t\n/dev/disk3s1\tApple_HFS\t/Volumes/tool\n'
    if [ -e "$STUB_STATE/attached" ]; then
      printf '================================================\nimage-path      : ram://131072\nshadow-path     : <none>\n'
      printf '/dev/disk4\t\t/Volumes/autark8s-runtime\n'
    fi
    ;;
  *) exit 1 ;;
esac
EOF
  cat > "$bin/diskutil" <<'EOF'
#!/bin/sh
echo "diskutil $*" >> "$BATS_TEST_TMPDIR/calls"
case $1 in
  image)
    [ "$2 $3" = "attach --noMount" ] || exit 1
    [ "${STUB_ATTACH_FAILS-}" = 1 ] && { echo "diskutil: attach failed" >&2; exit 1; }
    touch "$STUB_STATE/attached"
    printf '/dev/disk4\n'
    ;;
  eject) rm -f "$STUB_STATE/attached"; echo "Disk $2 ejected" ;;
  erasevolume)
    [ "${STUB_ERASE_FAILS-}" = 1 ] && { echo "diskutil: erase failed" >&2; exit 1; }
    mkdir -p "$RAMDISK_VOLUMES/$3" ${STUB_RAM_MOUNT:+"$STUB_RAM_MOUNT"}
    echo "Finished erase on $4 ($3)"
    ;;
  *) exit 1 ;;
esac
EOF
  cat > "$bin/df" <<'EOF'
#!/bin/sh
for p; do :; done
dev=/dev/disk1s1
case $p in
  "${STUB_RAM_MOUNT:-/nonexistent}"*) [ -n "${STUB_RAM_MOUNT-}" ] && dev=/dev/disk4 ;;
  "${STUB_IMAGE_MOUNT:-/nonexistent}"*) [ -n "${STUB_IMAGE_MOUNT-}" ] && dev=/dev/disk3s1 ;;
esac
printf 'Filesystem 512-blocks Used Available Capacity Mounted on\n%s 131072 100 130972 1%% %s\n' "$dev" "$p"
EOF
  printf '#!/bin/sh\necho "findmnt: not on macOS" >&2\nexit 127\n' > "$bin/findmnt"
  chmod +x "$bin/uname" "$bin/hdiutil" "$bin/diskutil" "$bin/df" "$bin/findmnt"
}
