#!/usr/bin/env python3
"""Regenerate family 17's independent enumeration accessor reach mutant producer rows."""
import argparse
import json
from pathlib import Path
# Parsed strictly and first: an argument it doesn't know exits 2 before the order is read or written, so a
# mistyped --check can't rewrite it and pass (#rqse3a8).
parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
parser.add_argument('--check', action='store_true', help='fail if product-order.json is stale, writing nothing')
arguments = parser.parse_args()
path = Path(__file__).resolve().parent / 'product-order.json'
order = json.loads(path.read_text())
assert order['version'] == 1
for name in ['WholeGraph', 'UnionMembers', 'DeepReach', 'DiscriminatedUnion', 'GenericLiteral', 'LiteralTypeParameter', 'DeclaredOwner', 'GenericClass', 'AnyInstance', 'Contextual', 'ContextualScope', 'OneWay', 'ViewPass']:
    order['waits']['go/compiler/lower TestProduct_EnumerationReach' + name + 'Mutant'] = []
if arguments.check:
    if json.loads(path.read_text()) != order:
        raise SystemExit('run go/command/steward/policy/enumeration-reach-product-order.py')
else:
    path.write_text(json.dumps(order, indent=2) + '\n')
