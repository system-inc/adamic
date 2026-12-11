#!/usr/bin/env python3
"""Regenerate watchFile products' waits on the shared runtime archive owners."""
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
    if key.startswith(('go/compiler/native TestProduct_WatchFile',
                       'go/tests/oracle TestProduct_WatchFile')):
        del order['waits'][key]
sets_source = (root / 'go/compiler/native/runtime_products/runtimeproducts.go').read_text()
sets = sets_source.split('var Sets = []Set{', 1)[1].split('\n}', 1)[0]
entries = re.findall(r'^\s*\{(nil|\[\]string\{[^}]*\}), "[^"]+"\}', sets, re.M)
if entries.count('[]string{"ADAMIC_NODE_HOST"}') != 1:
    raise SystemExit('cannot identify the Node-host runtime owner')
groups = int(re.search(r'const Groups = (\d+)', sets_source)[1])
host_group = str(entries.index('[]string{"ADAMIC_NODE_HOST"}') % groups)
for package, filename in [('go/compiler/native', 'watchfile_test.go'),
                          ('go/tests/oracle', 'library_node_watch_file_test.go')]:
    source = (root / package / filename).read_text()
    names = re.findall(r'^func (TestProduct_WatchFile\w+)\(', source, re.M)
    if not names:
        raise SystemExit('no watchFile products in ' + filename)
    for name in names:
        waits = []
        if package == 'go/compiler/native':
            # Native's private harness builds its archive in this product, like
            # the timer harness. It does not make native's test binary a lean
            # runtime_products builder (the runtime census checks that boundary).
            if name not in ('TestProduct_WatchFileCustomHooks',
                            'TestProduct_WatchFileProviderSanitized') and not name.endswith('Mutant'):
                raise SystemExit('unclassified native watchFile product: ' + name)
        elif 'Mutant' not in name:
            waits = ['go/tests/oracle TestProduct_NativeRuntimesSanitized' + str(i)
                     for i in range(groups)]
        # Mutants build their own private archive inside their product.
        order['waits'][package + ' ' + name] = waits
if arguments.check:
    if json.loads(path.read_text()) != order:
        raise SystemExit('watchFile product order is stale; run go/command/steward/policy/watchfile-product-order.py')
else:
    path.write_text(json.dumps(order, indent=2) + '\n')
