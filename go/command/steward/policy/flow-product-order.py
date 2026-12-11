#!/usr/bin/env python3
"""Regenerate flow corpus product declarations from the family table."""
import argparse
import json
import pathlib
import re

# It takes no argument, and one it's given exits 2 before the order is read or written, so a flag it doesn't
# know, a --check among them, can't rewrite it and pass (#rqse3a8).
argparse.ArgumentParser(description=__doc__, allow_abbrev=False).parse_args()
root = pathlib.Path(__file__).resolve().parents[4]
source = (root / 'go/internal/flow/families_test.go').read_text()
products = re.findall(r'\{"(TestProduct_FlowCorpusRemainder)", "\w+", (\d+), true\}', source)
if len(products) != 1:
    raise SystemExit('unsupported flow product family; no order was written')
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
for key in list(order['waits']):
    if key.startswith('go/internal/flow TestProduct_FlowCorpusRemainder_'):
        del order['waits'][key]
for name, shards in products:
    for shard in range(int(shards)):
        order['waits'][f'go/internal/flow {name}_{shard:03}'] = []
path.write_text(json.dumps(order, indent=2) + '\n')
