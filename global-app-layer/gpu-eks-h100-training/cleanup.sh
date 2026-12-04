#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=./lib.sh
source "${SCRIPT_DIR}/lib.sh"

require_cub
begin_log_capture cleanup

if ! state_exists; then
  echo "No state file found. Nothing to clean up." >&2
  exit 1
fi

load_state

echo "==> Deleting spaces for ExampleChain=${PREFIX}"
# --recursive-force, because a Release puts the Released delete gate on each Unit it deploys,
# which --recursive would stop at. These Spaces are the example's own; what live mode deployed
# from them stays on the cluster until you remove it there.
cub space delete --where "Labels.ExampleChain = '${PREFIX}'" --recursive-force
rm -rf "${STATE_DIR}"

echo "Cleaned up global-app-layer gpu-eks-h100-training chain for prefix ${PREFIX}."
