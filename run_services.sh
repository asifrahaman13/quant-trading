#!/usr/bin/env bash
set -euo pipefail

# Run Service A/B/C (+ optional D) together (Go SMC pipeline).
#
# Usage:
#   ./run_services.sh
#   ./run_services.sh --mode go
#   ./run_services.sh --mode bin
#   ./run_services.sh --a-config ./configs/service_a.yaml --b-config ./configs/service_b.yaml --c-config ./configs/service_c.yaml
#   ./run_services.sh --with-d true --d-config ./configs/service_d.yaml
#
# Notes:
# - Ctrl+C stops all services.
# - If you use --mode bin, build binaries first (or use the ones in ./bin).

MODE="go" # go | bin
A_CFG="./configs/service_a.yaml"
B_CFG="./configs/service_b.yaml"
C_CFG="./configs/service_c.yaml"
D_CFG="./configs/service_d.yaml"
WITH_D="true"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --mode)
      MODE="${2:-}"; shift 2 ;;
    --a-config)
      A_CFG="${2:-}"; shift 2 ;;
    --b-config)
      B_CFG="${2:-}"; shift 2 ;;
    --c-config)
      C_CFG="${2:-}"; shift 2 ;;
    --with-d)
      WITH_D="${2:-}"; shift 2 ;;
    --d-config)
      D_CFG="${2:-}"; shift 2 ;;
    -h|--help)
      sed -n '1,120p' "$0"
      exit 0
      ;;
    *)
      echo "Unknown arg: $1" >&2
      exit 2
      ;;
  esac
done

if [[ "$MODE" != "go" && "$MODE" != "bin" ]]; then
  echo "Invalid --mode: $MODE (expected: go|bin)" >&2
  exit 2
fi
if [[ "$WITH_D" != "true" && "$WITH_D" != "false" ]]; then
  echo "Invalid --with-d: $WITH_D (expected: true|false)" >&2
  exit 2
fi

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR"

PIDS=()

cleanup() {
  # Stop all child processes in this process group.
  # (Works for ctrl+c and normal exit.)
  if [[ ${#PIDS[@]} -gt 0 ]]; then
    for pid in "${PIDS[@]}"; do
      kill "$pid" >/dev/null 2>&1 || true
    done
  fi
  # Also ensure everything in this process group is terminated.
  kill 0 >/dev/null 2>&1 || true
}
trap cleanup INT TERM EXIT

run_one() {
  local name="$1"
  local cmd="$2"
  echo "▶ Starting $name: $cmd"
  bash -lc "$cmd" &
  PIDS+=("$!")
}

if [[ "$MODE" == "go" ]]; then
  run_one "service_a" "go run ./cmd/service_a --config \"$A_CFG\""
  run_one "service_b" "go run ./cmd/service_b --config \"$B_CFG\""
  run_one "service_c" "go run ./cmd/service_c --config \"$C_CFG\""
  if [[ "$WITH_D" == "true" ]]; then
    run_one "service_d" "go run ./cmd/service_d --config \"$D_CFG\""
  fi
else
  run_one "service_a" "./bin/service_a --config \"$A_CFG\""
  run_one "service_b" "./bin/service_b --config \"$B_CFG\""
  run_one "service_c" "./bin/service_c --config \"$C_CFG\""
  if [[ "$WITH_D" == "true" ]]; then
    if [[ -x "./bin/service_d" ]]; then
      run_one "service_d" "./bin/service_d --config \"$D_CFG\""
    else
      echo "ℹ️  ./bin/service_d not found; running service_d via go run"
      run_one "service_d" "go run ./cmd/service_d --config \"$D_CFG\""
    fi
  fi
fi

echo
echo "✅ All services started."
echo "   PIDs: ${PIDS[*]}"
echo "   Press Ctrl+C to stop."
echo

# Wait for any service to exit; if one exits, cleanup will stop the rest.
wait -n "${PIDS[@]}"
