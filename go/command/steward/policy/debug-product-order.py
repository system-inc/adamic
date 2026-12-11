#!/usr/bin/env python3
"""Declare the debug corpus products from their generated family wrappers."""
import argparse
import json
import pathlib
import re
# It takes no argument, and one it's given exits 2 before the order is read or written, so a flag it doesn't
# know, a --check among them, can't rewrite it and pass (#rqse3a8).
argparse.ArgumentParser(description=__doc__, allow_abbrev=False).parse_args()
root = pathlib.Path(__file__).resolve().parents[4]
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
for name in re.findall(r'func (TestProduct_Debug\w+)\(', (root/'go/compiler/native/source_lines_families_generated_test.go').read_text()):
    order['waits']['go/compiler/native '+name] = []
order['waits']['go/compiler/native TestProduct_DebugLineTable'] = ['go/compiler/native TestProduct_WasiCompiler']
order['waits'].pop('go/compiler/native TestProduct_DebugTwoDirectories', None)
for name in ['Release', 'Sanitized', 'Debug', 'DebugSanitized']:
    order['waits']['go/compiler/native TestProduct_DebugRuntime'+name] = []
order['waits']['go/compiler/native TestProduct_DebugCommandDriver'] = ['go/command/adamic TestProduct_CommandRuntimeDebug']
order['waits']['go/compiler/native TestProduct_DebugRuntimeSharing'] = ['go/compiler/native TestProduct_WasiCompiler']
order['waits']['go/command/adamic TestProduct_CommandRuntimeDebug'] = []
path.write_text(json.dumps(order, indent=2)+'\n')
