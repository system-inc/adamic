#!/usr/bin/env bash
# Which test reads each path, and how: `bash scaffold/proof.sh`. A scaffold of #wpfk7e4, never landed.
set -u
failed=0
source go/setup/sandboxed-job.sh || exit 1
sandboxed_npm adamic/language/api adamic/language/typescript || echo "no npm"
watch() { python3 -I scaffold/watch.py "$1" "$2" || { echo "FAIL $1"; failed=1; }; }
watch go/compiler/build_cache "$(git ls-files | grep -E '(^|/)\.gitignore$' | tr '\n' ',').gitmodules,dedication/dedication.s,go/command/adamic_stock_js/transpile.cjs,go/command/steward/unit_key/build_floor/baseline.json,go/compiler/build_cache"
watch go/internal/compiler_census dedication/dedication.s,go/performance/unwinding/unwinding.c,go/performance/workers/handler/wait4.c,go/internal/compiler_census
watch go/compiler/build_cache/location go/compiler/build_cache/location
watch go/command/adamic_test262 go/command/adamic_test262,go/command/adamic
watch go/command/steward/policy go/command/steward/policy
watch go/progress/meter go/progress/meter,go/progress/meter/runs,go/progress/census/latent,go/progress/census/latent/state_copy,go/progress/census/latent/declared
watch go/progress/meter_daily go/progress/meter_daily,go/progress/meter/runs
watch go/progress/agreement_daily go/progress/agreement_daily
watch go/progress/census/scan-all go/progress/census/scan-all,go/progress/census/latent
watch go/tests/typescript/fixtures adamic/language
watch go/compiler/bridge/typescript_go go/command/adamic,go/command/adamic/tree_walk,go/command
[ "$failed" = 0 ] && echo KIT PASS || { echo KIT FAIL; exit 1; }
