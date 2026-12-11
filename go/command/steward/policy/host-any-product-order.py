#!/usr/bin/env python3
"""Regenerate the performance host-any audit mutant's product order row."""
import argparse
import json
from pathlib import Path
# Parsed strictly and first: an argument it doesn't know exits 2 before the order is read or written, so a
# mistyped --check can't rewrite it and pass (#rqse3a8).
parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
parser.add_argument('--check', action='store_true', help='fail if product-order.json is stale, writing nothing')
arguments = parser.parse_args()
root = Path(__file__).resolve().parents[4]
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
order['waits']['go/compiler/lower TestProduct_HostAnyPerformanceToJsonMutant'] = []
if arguments.check:
    if json.loads(path.read_text()) != order:
        raise SystemExit('host-any product order is stale; run go/command/steward/policy/host-any-product-order.py')
else:
    path.write_text(json.dumps(order, indent=2) + '\n')
