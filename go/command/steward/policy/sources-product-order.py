#!/usr/bin/env python3
"""Regenerate the readiness-source harness products' rows in the product order."""
import argparse
import json
import re
from pathlib import Path

# Parsed strictly and first: an argument it doesn't know exits 2 before the order is read or written, so a
# mistyped --check can't rewrite it and pass (#rqse3a8).
parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
parser.add_argument('--check', action='store_true', help='fail if product-order.json is stale, writing nothing')
arguments = parser.parse_args()
root = Path(__file__).resolve().parents[4]
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
assert order['version'] == 1
prefixes = ('go/compiler/native TestProduct_Sources', 'go/compiler/native TestProduct_SourceMutant')
for key in list(order['waits']):
    if key.startswith(prefixes):
        del order['waits'][key]
source = (root / 'go/compiler/native/sources_test.go').read_text()
names = re.findall(r'^func (TestProduct_Source\w+)\(', source, re.M)
if not names:
    raise SystemExit('no readiness-source products in sources_test.go')
for name in names:
    if name not in ('TestProduct_SourcesSanitized', 'TestProduct_SourcesRelease',
                    'TestProduct_SourcesCounted') and not name.startswith('TestProduct_SourceMutant'):
        raise SystemExit('unclassified readiness-source product: ' + name)
    # The harness builds its runtime archive inside its own product, as the
    # timer and watchFile harnesses do, and a mutant builds its private copy
    # there too, so none reads another product's archive or waits on one.
    order['waits']['go/compiler/native ' + name] = []
if arguments.check:
    if json.loads(path.read_text()) != order:
        raise SystemExit('readiness-source product order is stale; run go/command/steward/policy/sources-product-order.py')
else:
    path.write_text(json.dumps(order, indent=2) + '\n')
