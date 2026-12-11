#!/usr/bin/env python3
"""Regenerate fs.watch products' rows in the product order, and their waits on the shared runtime archive owners."""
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
for key in list(order['waits']):
    if key.startswith(('go/compiler/native TestProduct_FsWatch', 'go/tests/oracle TestProduct_FsWatch')):
        del order['waits'][key]
sets_source = (root / 'go/compiler/native/runtime_products/runtimeproducts.go').read_text()
groups = int(re.search(r'const Groups = (\d+)', sets_source)[1])
for package, filename in [('go/compiler/native', 'fswatch_test.go'),
                          ('go/tests/oracle', 'library_node_watch_test.go')]:
    source = (root / package / filename).read_text()
    names = re.findall(r'^func (TestProduct_FsWatch\w+)\(', source, re.M)
    if not names:
        raise SystemExit('no fs.watch products in ' + filename)
    for name in names:
        waits = []
        if package == 'go/compiler/native':
            # The harness builds its runtime archive inside its own product, as the timer, watchFile
            # and readiness-source harnesses do, and its mutant a private copy there too.
            if name not in ('TestProduct_FsWatchHarnessRelease', 'TestProduct_FsWatchHarnessSanitized', 'TestProduct_FsWatchSharedHarness') and 'Mutant' not in name:
                raise SystemExit('unclassified native fs.watch product: ' + name)
        elif 'Mutant' not in name:
            # A program's control links the shared Node-host runtime archive, as watchFile's do.
            waits = ['go/tests/oracle TestProduct_NativeRuntimesSanitized' + str(i) for i in range(groups)]
        # Mutants build their own private archive inside their product.
        order['waits'][package + ' ' + name] = waits
if arguments.check:
    if json.loads(path.read_text()) != order:
        raise SystemExit('fs.watch product order is stale; run go/command/steward/policy/fswatch-product-order.py')
else:
    path.write_text(json.dumps(order, indent=2) + '\n')
