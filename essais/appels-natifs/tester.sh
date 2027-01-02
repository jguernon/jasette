#!/usr/bin/env bash
# Run from the isolated worktree. Requires the dependencies in README.md.
set -euo pipefail
cd "$(dirname "$0")/../.."
ulimit -c 0
export PYTHONDONTWRITEBYTECODE=1
for ((i=1;i<=${1:-1};i++)); do
 for bridge in telegram signal; do
  for mode in audio video; do
   flags=()
   if [[ "$mode" == video ]]; then flags+=(--video); fi
   echo "Testing $i $bridge $mode"
   if [[ "$bridge" == telegram ]]; then
    timeout 35 .cache/venv/bin/python -u essais/appels-natifs/telegram.py "${flags[@]}"
   else
    timeout 35 /usr/bin/python3 essais/appels-natifs/test_ringrtc.py "${flags[@]}"
   fi
   echo "Passed $i $bridge $mode"
  done
 done
done
