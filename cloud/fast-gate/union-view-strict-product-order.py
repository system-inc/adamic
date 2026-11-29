#!/usr/bin/env python3
"""Regenerate the union view strict hand-off's independent mutant producer rows (#bvrdq84)."""
import json
import sys
from pathlib import Path
path = Path(__file__).resolve().parent / 'product-order.json'
order = json.loads(path.read_text())
assert order['version'] == 1
for name in ['Fallback', 'Registered']:
    order['waits']['internal/lower TestProduct_UnionViewStrict' + name + 'Mutant'] = []
if '--check' in sys.argv:
    if json.loads(path.read_text()) != order:
        raise SystemExit('run cloud/fast-gate/union-view-strict-product-order.py')
else:
    path.write_text(json.dumps(order, indent=2) + '\n')
