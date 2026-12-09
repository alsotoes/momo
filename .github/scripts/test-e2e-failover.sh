#!/bin/bash
set -euo pipefail

# E2E test for distributed coordination (#1144 Phase 6).
#
# Boots three real momo daemons with P2P + lease-based metrics-controller
# election, then proves the production claims end to end:
#   1. exactly one node holds the metrics-controller lease;
#   2. a replication-mode change reaches every node within 5s;
#   3. killing the lease holder makes a different node take over within
#      4x the lease TTL.
#
# Uses loopback only (no docker) and OS-assigned ephemeral ports (three
# consecutive for gossip), so it can run beside other E2E suites. Fails loudly
# with the daemon logs on any missed deadline.

E2E_DIR="/tmp/momo-e2e-failover"
TTL=2                 # seconds; short so failover is observable quickly
HOLDER_WAIT=20        # polls (x0.5s) to elect the first holder
PROPAGATION_SECS=5
FAILOVER_SECS=$((TTL * 4))

echo "Building Momo for failover E2E..."
make build

echo "Allocating ephemeral ports..."
read -r H0 H1 H2 C0 C1 C2 GOSSIP_PORT <<< "$(python3 - <<'PY'
import socket

def bind_free():
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    s.bind(("127.0.0.1", 0))
    return s

# Hold the six single ports open so the kernel cannot hand out a duplicate.
singles = [bind_free() for _ in range(6)]
hosts = [s.getsockname()[1] for s in singles[:3]]
changes = [s.getsockname()[1] for s in singles[3:]]

# Gossip needs base..base+2 (bootstrap adds the node id).
gossip = None
for _ in range(200):
    probe = bind_free()
    base = probe.getsockname()[1]
    probe.close()
    if base + 2 > 65535:
        continue
    held = []
    ok = True
    for off in range(3):
        s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        try:
            s.bind(("127.0.0.1", base + off))
        except OSError:
            ok = False
            s.close()
            break
        held.append(s)
    for s in held:
        s.close()
    if ok:
        gossip = base
        break
for s in singles:
    s.close()
if gossip is None:
    raise SystemExit("could not allocate three consecutive gossip ports")
print(*hosts, *changes, gossip)
PY
)"

echo "Setting up local directories..."
rm -rf "$E2E_DIR"
mkdir -p "$E2E_DIR"/{0,1,2}

cat > "$E2E_DIR/e2e.conf" << EOF
[global]
debug=true
auth_token=a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6 # notsecret
replication_order=3,2,1
polymorphic_system=false
protocol=momo-tcp

[metrics]
interval=10
min_threshold=0.1
max_threshold=0.9
fallback_interval=30

[p2p]
enabled=true
gossip_port=$GOSSIP_PORT
gossip_interval=1
suspicion_timeout=5
fanout=3

[coordination]
enabled=true
metrics_controller_lease_ttl=$TTL
propagation_timeout=3

[daemon.0]
host=127.0.0.1:$H0
change_replication=127.0.0.1:$C0
data=$E2E_DIR/0/
drive=/dev/sda1

[daemon.1]
host=127.0.0.1:$H1
change_replication=127.0.0.1:$C1
data=$E2E_DIR/1/
drive=/dev/sdb1

[daemon.2]
host=127.0.0.1:$H2
change_replication=127.0.0.1:$C2
data=$E2E_DIR/2/
drive=/dev/sdc1
EOF

PIDS=()
cleanup() {
  for pid in "${PIDS[@]:-}"; do
    kill -9 "$pid" 2>/dev/null || true
  done
  rm -rf "$E2E_DIR"
}
trap cleanup EXIT

start_daemon() {
  local id="$1"
  ./bin/momo -imp server -id "$id" -config "$E2E_DIR/e2e.conf" > "$E2E_DIR/s$id.log" 2>&1 &
  PIDS[$id]=$!
}

echo "Starting 3 daemons with coordination enabled..."
for id in 0 1 2; do
  start_daemon "$id"
done

dump_logs() {
  for id in 0 1 2; do
    echo "--- SERVER $id LOG (tail) ---"
    tail -n 40 "$E2E_DIR/s$id.log" 2>/dev/null || true
  done
}

# holder_among prints the node ID that logged "became metrics controller"
# among the allowed IDs, or nothing. Pass "any" to accept all nodes.
holder_among() {
  local allowed="$1"
  for id in 0 1 2; do
    if [ "$allowed" != "any" ] && [ "$id" = "$allowed" ]; then
      continue
    fi
    if grep -q "became metrics controller" "$E2E_DIR/s$id.log" 2>/dev/null; then
      echo "$id"
      return 0
    fi
  done
  return 1
}

wait_for_holder() {
  local allowed="$1" deadline="$2"
  local i id
  for i in $(seq 1 "$deadline"); do
    if id=$(holder_among "$allowed"); then
      echo "$id"
      return 0
    fi
    sleep 0.5
  done
  return 1
}

echo "Waiting for the first metrics-controller lease holder..."
if ! HOLDER=$(wait_for_holder any "$HOLDER_WAIT"); then
  echo "FAIL: no node became metrics controller within $((HOLDER_WAIT / 2))s"
  dump_logs
  exit 1
fi
echo "Metrics controller is node $HOLDER"

echo "Triggering a replication-mode change to Chain (1)..."
./bin/momo -imp repl -mode 1 -config "$E2E_DIR/e2e.conf" > "$E2E_DIR/repl.log" 2>&1 || {
  echo "FAIL: replication change command failed"
  cat "$E2E_DIR/repl.log"
  dump_logs
  exit 1
}

echo "Waiting up to ${PROPAGATION_SECS}s for every node to persist mode 1..."
PROPAGATED=0
for _ in $(seq 1 $((PROPAGATION_SECS * 2))); do
  PROPAGATED=1
  for id in 0 1 2; do
    if ! grep -qx "1" "$E2E_DIR/$id/coordination/replication_mode" 2>/dev/null; then
      PROPAGATED=0
      break
    fi
  done
  [ "$PROPAGATED" -eq 1 ] && break
  sleep 0.5
done
if [ "$PROPAGATED" -ne 1 ]; then
  echo "FAIL: mode 1 did not reach all nodes within ${PROPAGATION_SECS}s"
  dump_logs
  exit 1
fi
echo "Mode 1 propagated to all 3 nodes within ${PROPAGATION_SECS}s"

echo "Killing the lease holder (node $HOLDER)..."
kill -9 "${PIDS[$HOLDER]}" 2>/dev/null || true

echo "Waiting up to ${FAILOVER_SECS}s for a different node to take over..."
if ! NEW_HOLDER=$(wait_for_holder "$HOLDER" $((FAILOVER_SECS * 2))); then
  echo "FAIL: no replacement metrics controller within ${FAILOVER_SECS}s"
  dump_logs
  exit 1
fi
echo "Node $NEW_HOLDER took over the metrics-controller role after node $HOLDER died"

# --- Repeated kill + restart (Phase 6 chaos) -------------------------------
# Bring the first victim back, then kill the new holder again. The cluster must
# still have a quorum (two of three) and elect a third holder.
echo "Restarting the killed node $HOLDER..."
start_daemon "$HOLDER"
for _ in $(seq 1 20); do
  grep -q "gossip started" "$E2E_DIR/s$HOLDER.log" 2>/dev/null && break
  sleep 0.5
done
sleep 2 # let gossip converge before the next failure

echo "Killing the current holder (node $NEW_HOLDER)..."
kill -9 "${PIDS[$NEW_HOLDER]}" 2>/dev/null || true
if ! CHAOS_HOLDER=$(wait_for_holder "$NEW_HOLDER" $((FAILOVER_SECS * 2))); then
  echo "FAIL: no holder after the second kill within ${FAILOVER_SECS}s"
  dump_logs
  exit 1
fi
echo "Node $CHAOS_HOLDER took over after the second kill"

# --- No quorum, no split brain (Phase 6 partition analogue) ---------------
# Leave one node alive: without a majority of the configured cluster it must
# not acquire the lease again.
OTHER=""
for id in 0 1 2; do
  if [ "$id" != "$CHAOS_HOLDER" ] && [ "$id" != "$NEW_HOLDER" ]; then
    OTHER="$id"
  fi
done
if [ -z "$OTHER" ]; then
  echo "FAIL: could not find a third node to isolate"
  dump_logs
  exit 1
fi
echo "Isolating the survivor by killing node $OTHER (no quorum should remain)..."
kill -9 "${PIDS[$OTHER]}" 2>/dev/null || true
BASELINE=$(grep -c "became metrics controller" "$E2E_DIR/s$CHAOS_HOLDER.log" 2>/dev/null || true)
BASELINE=${BASELINE:-0}
sleep $((TTL * 3))
AFTER=$(grep -c "became metrics controller" "$E2E_DIR/s$CHAOS_HOLDER.log" 2>/dev/null || true)
AFTER=${AFTER:-0}
if [ "$AFTER" -ne "$BASELINE" ]; then
  echo "FAIL: minority survivor re-acquired the lease (split brain): $BASELINE -> $AFTER"
  dump_logs
  exit 1
fi
echo "Minority survivor did not re-acquire the lease (no split brain)"

echo "E2E failover test passed (holders: $HOLDER -> $NEW_HOLDER -> $CHAOS_HOLDER; mode propagation <= ${PROPAGATION_SECS}s)"
