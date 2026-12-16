# The tests choose their own project: one inherited from the caller must not reach them. Nor does an
# autark8s CLI installed on this machine: they run the one built from this checkout.
setup_suite() {
  unset AUTARK8S_PROJECT
  local dir mirror entry path='' n=0
  while IFS= read -r -d : dir; do
    if [[ -x $dir/autark8s ]]; then
      mirror=$BATS_SUITE_TMPDIR/path-$((n += 1))
      mkdir -p "$mirror"
      for entry in "$dir"/*; do
        [[ ${entry##*/} == autark8s ]] || ln -s "$entry" "$mirror/"
      done
      dir=$mirror
    fi
    path+=${path:+:}$dir
  done <<<"$PATH:"
  go build -C "$BATS_TEST_DIRNAME/../../cli" -o "$BATS_SUITE_TMPDIR/cli/autark8s" ./autark8s || return 1
  export PATH=$BATS_SUITE_TMPDIR/cli:$path
}
