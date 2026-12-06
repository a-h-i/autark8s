#!/bin/sh
# Prints the flag that loads initialize.hcl: on openbao-0 only, and only while no other replica is initialised.
[ "$(hostname)" = openbao-0 ] || exit 0
for peer in openbao-1 openbao-2; do
  if wget -qO- -T 3 "http://$peer.openbao-internal:8200/v1/sys/init" 2>/dev/null | grep -q '"initialized": *true'; then
    exit 0
  fi
done
echo "-config=/openbao/userconfig/openbao-initialize/initialize.hcl"
