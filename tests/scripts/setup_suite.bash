# The tests choose their own project: one inherited from the caller must not reach them.
setup_suite() {
  unset AUTARK8S_PROJECT
}
