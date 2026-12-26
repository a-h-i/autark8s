#!/usr/bin/env bash
# Spike: create a docker cluster, then try upgrade-k8s on it and keep what it prints.
set -uo pipefail
out=$1
mkdir -p "$out"
export TALOSCONFIG="$out/talosconfig" KUBECONFIG="$out/kubeconfig"
cp_ip=10.5.0.2
failures=0

step() { # name, command...; the output and the time go to files
  local name=$1 started=$SECONDS code
  shift
  echo "::group::$name"
  "$@" 2>&1 | tee "$out/$name.log"
  code=${PIPESTATUS[0]}
  echo "::endgroup::"
  echo "$name exit=$code seconds=$((SECONDS - started))" | tee -a "$out/times.txt"
  return "$code"
}
expect() { "$@" || {
  failures=$((failures + 1))
  echo "FAILED: $1" | tee -a "$out/failures.txt"
}; }
refused() { ! step "$@"; }
upgrade() { talosctl -n "$cp_ip" upgrade-k8s "$@"; }
versions() {
  kubectl get nodes -o wide
  kubectl get pods -n kube-system -o jsonpath='{range .items[*]}{.metadata.name}{" "}{.spec.containers[0].image}{"\n"}{end}'
}

(while true; do
  echo "$(date +%s) used_mib=$(free -m | awk '/^Mem:/{print $3}') $(docker stats --no-stream --format '{{.Name}}={{.MemUsage}}' | tr '\n' ' ')"
  sleep 5
done) >"$out/memory.txt" 2>/dev/null &
sampler=$!

{
  nproc
  free -m
  df -h /
  docker version --format '{{.Server.Version}}'
  talosctl version --client
} >"$out/runner.txt" 2>&1

step create talosctl cluster create docker --name spike --kubernetes-version 1.37.3 --workers 1 \
  --talosconfig-destination "$TALOSCONFIG" || exit 1
talosctl config info
expect step kubeconfig talosctl -n "$cp_ip" kubeconfig --force "$KUBECONFIG"
expect step ready kubectl wait --for=condition=Ready nodes --all --timeout=5m
expect step versions-before versions

# The dry run, with the two streams apart, to see where talosctl writes.
echo "::group::dry-run"
started=$SECONDS
upgrade --to 1.37.4 --dry-run >"$out/dry-run.stdout" 2>"$out/dry-run.stderr"
code=$?
echo "::endgroup::"
echo "dry-run exit=$code seconds=$((SECONDS - started))" | tee -a "$out/times.txt"
[ "$code" = 0 ] || failures=$((failures + 1))
head -100 "$out/dry-run.stdout" "$out/dry-run.stderr"
expect step versions-after-dry-run versions

expect refused skipped-minor-dry upgrade --to 1.39.0 --dry-run
expect refused skipped-minor upgrade --to 1.39.0
expect refused lower-minor upgrade --to 1.36.0

# Interrupt once the control plane's API server is updated.
started=$SECONDS
env --default-signal=INT talosctl -n "$cp_ip" upgrade-k8s --to 1.37.4 >"$out/interrupted.log" 2>&1 &
pid=$!
while kill -0 "$pid" 2>/dev/null && ! grep -q "\"$cp_ip\": successfully updated" "$out/interrupted.log"; do sleep 0.2; done
kill -INT "$pid"
wait "$pid"
code=$?
echo "interrupted exit=$code seconds=$((SECONDS - started))" | tee -a "$out/times.txt"
[ "$code" != 0 ] || {
  failures=$((failures + 1))
  echo "FAILED: interrupt" | tee -a "$out/failures.txt"
}
cat "$out/interrupted.log"
expect step versions-after-interrupt versions
sleep 120
expect step versions-after-interrupt-120s versions

expect step resume upgrade --to 1.37.4
expect step versions-after-resume versions
expect step noop-dry-run upgrade --to 1.37.4 --dry-run
expect step noop upgrade --to 1.37.4
# A whole uninterrupted upgrade, back within the minor, so every step's lines are in one log.
expect step clean upgrade --to 1.37.3
expect step versions-end versions

kill "$sampler"
docker stats --no-stream >"$out/stats-end.txt"
step destroy talosctl cluster destroy --name spike
echo "failures=$failures" | tee -a "$out/times.txt"
rm -f "$TALOSCONFIG" "$KUBECONFIG"
[ "$failures" = 0 ]
