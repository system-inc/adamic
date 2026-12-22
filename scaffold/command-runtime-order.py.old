#!/usr/bin/env python3
"""Regenerate command runtime owner waits from runtimes_test.go's declarations."""
import argparse
import json
import pathlib
import re

# It takes no argument, and one it's given exits 2 before the order is read or written, so a flag it doesn't
# know, a --check among them, can't rewrite it and pass (#rqse3a8).
argparse.ArgumentParser(description=__doc__, allow_abbrev=False).parse_args()
root = pathlib.Path(__file__).resolve().parents[4]
source = (root / 'go/command/adamic/runtimes_test.go').read_text()
products = dict(re.findall(
    r'func (TestProduct_\w+)\(t \*testing.T\)\s*\{\s*t.Parallel\(\);?\s*'
    r'(?:debugDriverEnvironment\(t\)\s*)?commandRuntimeProduct\(t, "([^"]+)"\)', source))
tests = {name: test for test, name in products.items()}
table = source.split('var commandRuntimes = []commandRuntimeSpec{', 1)[1].split('\n}', 1)[0]
table = '\n'.join(line for line in table.splitlines() if not line.strip().startswith('//'))
owners = re.findall(r'\{"([^"]+)", native.Options\{[^}]*\}, nil, "([^"]*)"\}', table)
if not owners or len(owners) != len(table.strip().splitlines()):
    raise SystemExit('unsupported command runtime declaration; no order was written')
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
for name, owner in owners:
    test = 'go/command/adamic ' + tests[name]
    if owner:
        waits = order['waits'].setdefault(test, [])
        if owner not in waits:
            waits.append(owner)
path.write_text(json.dumps(order, indent=2) + '\n')
