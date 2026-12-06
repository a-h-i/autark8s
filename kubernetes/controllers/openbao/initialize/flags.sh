#!/bin/sh
# Prints the flag that loads initialize.hcl: on openbao-0 only, when each other replica is absent or uninitialised.
# A peer it can't settle within 60 seconds counts as initialised, so a doubt never starts a second Raft cluster.

log() { echo "flags.sh: $*" >&2; }

# Prints absent, uninitialised or initialised; returns 1 while it can't tell. The headless Service lists pods that
# aren't ready, so a name with no record is a pod that doesn't exist.
peer_state() {
  name=$1.openbao-internal.openbao.svc.cluster.local.
  dns=$(nslookup -type=a "$name" 2>&1)
  case $dns in
    *NXDOMAIN*)
      echo absent
      return 0
      ;;
    *Name:*Address*) ;;
    *) return 1 ;;
  esac
  init=$(wget -qO- -T 3 "http://$name:8200/v1/sys/init" 2>/dev/null) || return 1
  case $init in
    *'"initialized":true'* | *'"initialized": true'*) echo initialised ;;
    *'"initialized":false'* | *'"initialized": false'*) echo uninitialised ;;
    *) return 1 ;;
  esac
}

if [ "$(hostname)" != openbao-0 ]; then
  log "$(hostname) joins the cluster; only openbao-0 initialises"
  exit 0
fi
for peer in openbao-1 openbao-2; do
  tries=0
  until state=$(peer_state "$peer"); do
    tries=$((tries + 1))
    if [ "$tries" -ge 12 ]; then
      log "$peer could not be checked for 60 seconds; not initialising"
      exit 0
    fi
    sleep 5
  done
  if [ "$state" = initialised ]; then
    log "$peer is initialised; joining it instead"
    exit 0
  fi
  log "$peer is $state"
done
log "no other replica is initialised; loading initialize.hcl"
echo "-config=/openbao/userconfig/openbao-initialize/initialize.hcl"
