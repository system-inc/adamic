#!/usr/bin/env python3
"""Regenerate Program product waits from the current product-test inventory."""
import argparse
import json
import pathlib
import re

# It takes no argument, and one it's given exits 2 before the order is read or written, so a flag it doesn't
# know, a --check among them, can't rewrite it and pass (#rqse3a8).
argparse.ArgumentParser(description=__doc__, allow_abbrev=False).parse_args()
root = pathlib.Path(__file__).resolve().parents[4]
products = set()
for package in ('go/compiler/lower', 'go/tests/oracle'):
    for source in (root / package).glob('*_test.go'):
        products.update(package + ' ' + name for name in re.findall(
            r'^func (TestProduct_\w+)\(\w+ \*testing\.T\)', source.read_text(), re.M))

path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())

def named(package, prefix):
    return sorted(p for p in products if p.startswith(package + ' ' + prefix))

# The owners this script writes, wherever they live. A product's other waits are another script's, or a hand's.
written = re.compile(r' TestProduct_(?:NativeRuntimes|ProgramRuntimes|ProgramTscSource|ProgramParse)')

def wait(product, owners):
    if product not in products or any(owner not in products for owner in owners):
        raise SystemExit('unknown Program product dependency: ' + product)
    waits = order['waits'].setdefault(product, [])
    # An owner of these that the product no longer names leaves, so a moved one isn't waited for in both places.
    waits[:] = [each for each in waits if each in owners or not written.search(each)]
    for owner in owners:
        if owner not in waits:
            waits.append(owner)

program_counted = named('go/tests/oracle', 'TestProduct_ProgramRuntimesCounted')
parse = ['go/tests/oracle TestProduct_ProgramParseOn', 'go/tests/oracle TestProduct_ProgramParseOff']
for product in named('go/tests/oracle', 'TestProduct_CountMeasurements'):
    wait(product, parse + program_counted)
for product in named('go/compiler/lower', 'TestProduct_ProgramRegionCensus'):
    wait(product, ['go/tests/oracle TestProduct_ProgramTscSource'])
for enabled in ('On', 'Off'):
    prefix = 'TestProduct_ProgramRuntimes' if enabled == 'On' else 'TestProduct_NativeRuntimes'
    for sanitized in (False, True):
        variant = 'Sanitized' if sanitized else 'Counted'
        product = 'go/tests/oracle TestProduct_ProgramParse' + ('Sanitized' if sanitized else '') + enabled
        wait(product, ['go/tests/oracle TestProduct_ProgramParseLower' + enabled] + named('go/tests/oracle', prefix + variant))
    wait('go/tests/oracle TestProduct_ProgramHost' + enabled, named('go/tests/oracle', prefix + 'Counted'))
    for variant in ('Counted', 'Sanitized'):
        product = 'go/tests/oracle TestProduct_ProgramMillionMeasured' + ('Sanitized' if variant == 'Sanitized' else '') + enabled
        wait(product, named('go/tests/oracle', prefix + variant))
path.write_text(json.dumps(order, indent=2) + '\n')
