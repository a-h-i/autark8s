#!/usr/bin/env bash
# Spike, not to ship: what the kernel allows of eBPF in a rootless podman container with every capability.
set -uo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd -P)
"$repo/scripts/test-slice" $$
image=quay.io/cilium/cilium:v1.20.6
podman run --rm -i --name ciliumspike-probe --cgroups=disabled --cap-add all --security-opt seccomp=unconfined \
  --security-opt unmask=all --security-opt label=disable --entrypoint bash $image <<'IN'
grep CapEff /proc/self/status
echo "unprivileged_bpf_disabled=$(cat /proc/sys/kernel/unprivileged_bpf_disabled)"
mkdir -p /b && mount -t tmpfs t /b; echo "mount tmpfs: rc=$?"
mkdir -p /c && mount -t bpf bpf /c; echo "mount bpffs: rc=$?"
mount -t bpf -o delegate_cmds=any,delegate_maps=any,delegate_progs=any,delegate_attachs=any bpf /mnt; echo "mount bpffs with delegation: rc=$?"
bpftool map create /c/m type hash key 4 value 4 entries 8 name m; echo "map create: rc=$?"
echo 'int x(void *c) { return 0; } char l[] __attribute__((section("license"))) = "GPL";' >/b/p.c
clang -O2 -target bpf -c /b/p.c -o /b/p.o
bpftool prog load /b/p.o /c/p type classifier; echo "prog load: rc=$?"
ip link add dummy7 type dummy && tc qdisc add dev dummy7 clsact; echo "dummy link and clsact: rc=$?"
ip link add wg7 type wireguard; echo "wireguard link: rc=$?"
IN
