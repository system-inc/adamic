#!/usr/bin/env python3
"""Regenerate the stdout-columns probe product's runtime-owner dependencies."""
import argparse
import json
from pathlib import Path
# It takes no argument, and one it's given exits 2 before the order is read or written, so a flag it doesn't
# know, a --check among them, can't rewrite it and pass (#rqse3a8).
argparse.ArgumentParser(description=__doc__, allow_abbrev=False).parse_args()
root = Path(__file__).resolve().parents[4]
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
assert order['version'] == 1
order['waits']['go/tests/oracle TestProduct_StdoutColumnsProbes'] = [
    'go/tests/oracle TestProduct_NativeRuntimesSanitized' + str(shard)
    for shard in range(3)
] + [
    'go/tests/oracle TestProduct_NativeRuntimesRelease0',
    'go/tests/oracle TestProduct_NativeRuntimesCounted0',
]
path.write_text(json.dumps(order, indent=2) + chr(10))
