#!/usr/bin/env bash
# Builds lute-airgap-demo, the image docs/demo's scripts run in (Dockerfile).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
docker build -q -t lute-airgap-demo "$here" >/dev/null
