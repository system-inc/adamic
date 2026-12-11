#!/usr/bin/env bash
set -eo pipefail
if [[ $# != 1 || ( $1 != entry && $1 != directory ) ]]; then
    echo "usage: $0 entry|directory" >&2
    exit 2
fi
probe=$(cd -- "$(dirname -- "$0")" && pwd -P)
cd "$(git -C "$probe" rev-parse --show-toplevel)"
began=$SECONDS
source /opt/adamic-block/environment.sh
source go/setup/sandboxed-job.sh
sandboxed_repositories
# Validate the laid revision and patch digests before installing shared inputs.
python3 -E -S -B "$probe/wave.py" --verify
sandboxed_npm adamic/language/api
sandboxed_typescript_source
echo "PHASE shared-setup wall_seconds=$((SECONDS - began))"
exec python3 -E -S -B "$probe/wave.py" "$1"
