#!/usr/bin/env bash
# Every recipe's answer, with the products each test asked for before a build said beside them. Never landed.
set -u
git apply scaffold/handed.patch || exit 3
bash go/command/steward/product_recipes/cover.sh --every 2> "$TMPDIR/handed.err"; code=$?
echo "=== HANDED"; grep -a '^HANDED' "$TMPDIR/handed.err" | sort -u; echo "=== rest"; grep -av '^HANDED' "$TMPDIR/handed.err" | tail -20
exit $code
