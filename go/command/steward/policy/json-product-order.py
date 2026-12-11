#!/usr/bin/env python3
"""Regenerate JSON oracle runtime-owner waits from json_products_test.go."""
import argparse
import json
import pathlib
import re

# It takes no argument, and one it's given exits 2 before the order is read or written, so a flag it doesn't
# know, a --check among them, can't rewrite it and pass (#rqse3a8).
argparse.ArgumentParser(description=__doc__, allow_abbrev=False).parse_args()
root = pathlib.Path(__file__).resolve().parents[4]
source = (root / 'go/tests/oracle/json_products_test.go').read_text()
variants = re.findall(r'\{"(sanitized|release|counted)", "(\w+)"\}', source)
if len(variants) != 3 or {name for name, _ in variants} != {'sanitized', 'release', 'counted'}:
    raise SystemExit('unsupported JSON runtime variant table; no order was written')
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
if order.get('version') != 1:
    raise SystemExit('unsupported product order version')
order['waits']['go/tests/oracle TestProduct_JsonOracleRuntimes'] = [
    'go/tests/oracle TestProduct_NativeRuntimes' + owner + '0' for _, owner in variants
]
path.write_text(json.dumps(order, indent=2) + '\n')
