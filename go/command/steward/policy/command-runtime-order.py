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
# Each product test by the row of the table its body asks for. A body ends at the brace in the first column.
products = {}
for test, body in re.findall(r'^func (TestProduct_\w+)\(\w+ \*testing\.T\) \{\n(.*?)^\}', source, re.M | re.S):
    asked = re.findall(r'\bcommandRuntimeProduct\(\w+, "([^"]+)"\)', body)
    if len(asked) != 1:
        raise SystemExit('unsupported command runtime product test ' + test + '; no order was written')
    products[test] = asked[0]
tests = {name: test for test, name in products.items()}
table = source.split('var commandRuntimes = []commandRuntimeSpec{', 1)[1].split('\n}', 1)[0]
table = '\n'.join(line for line in table.splitlines() if not line.strip().startswith('//'))
# A row sits on one line or on several, as cohere lays it out, so the rows read are counted by their options.
owners = re.findall(r'\{\s*"([^"]+)",\s*native_runtime\.Options\{[^}]*\},\s*nil,\s*"([^"]*)",?\s*\}', table)
if not owners or len(owners) != table.count('native_runtime.Options{') or {name for name, _ in owners} != set(tests):
    raise SystemExit('unsupported command runtime declaration; no order was written')
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
for name, owner in owners:
    test = 'go/command/adamic ' + tests[name]
    # The owner is all a command runtime product waits for, so one it no longer names leaves the order.
    order['waits'][test] = [owner] if owner else []
path.write_text(json.dumps(order, indent=2) + '\n')
