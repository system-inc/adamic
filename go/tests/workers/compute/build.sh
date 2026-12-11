#!/usr/bin/env bash
set -euo pipefail
if [[ $# != 1 ]]; then
  echo 'usage: go/tests/workers/compute/build.sh <out-directory>' >&2
  exit 2
fi
"${ADAMIC:-adamic}" worker go/tests/workers/compute/handler.a --out "$1"
