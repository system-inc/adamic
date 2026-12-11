#!/usr/bin/env bash
set -euo pipefail
language=$(cd "$(dirname "$0")" && pwd)
exec python3 "$language/apply.py" "$@"
