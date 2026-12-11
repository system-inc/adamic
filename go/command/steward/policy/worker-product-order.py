#!/usr/bin/env python3
"""Regenerate Worker product waits from the Worker family declarations."""
import argparse
import json
import pathlib
import re

# It takes no argument, and one it's given exits 2 before the order is read or written, so a flag it doesn't
# know, a --check among them, can't rewrite it and pass (#rqse3a8).
argparse.ArgumentParser(description=__doc__, allow_abbrev=False).parse_args()
root = pathlib.Path(__file__).resolve().parents[4]
source = (root / 'go/internal/worker/families_test.go').read_text()
products = dict((name, int(count)) for name, count in re.findall(
    r'\{"(TestProduct_\w+)", "\w+", (\d+), \w+, true\}', source))
expected = {'TestProduct_WorkerWasm', 'TestProduct_WorkerMutants', 'TestProduct_WorkerWasmMutants', 'TestProduct_WorkerJSON'}
if set(products) != expected:
    raise SystemExit('unsupported Worker product families; no order was written')
prefix = 'go/internal/worker '
compiler = prefix + 'TestProduct_WorkerCompiler'
checks = prefix + 'TestProduct_WorkerChecks'
seed = prefix + 'TestProduct_WorkerWasmTransform'
waits = {compiler: ['go/compiler/native TestProduct_WasiCompiler'], checks: [compiler], seed: [compiler]}
waits[prefix + "TestProduct_WorkerJsonTypes"] = []
waits[prefix + "TestProduct_WorkerDecodeJsonCorpus"] = []
waits[prefix + "TestProduct_WorkerEncodeJsonCorpus"] = []
waits[prefix + "TestProduct_WorkerComputeCorpus"] = [compiler]
waits[prefix + "TestProduct_WorkerComputeSieveMutant"] = [compiler]
waits[prefix + "TestProduct_WorkerdJavaScript"] = [compiler]
waits[prefix + "TestProduct_WorkerdWebAssembly"] = [compiler]
waits[prefix + "TestProduct_WorkerdAsync"] = [compiler]
waits[prefix + "TestProduct_WorkerdEnvironment"] = [compiler]
waits[prefix + "TestProduct_WorkerdEnvironmentWasm"] = [compiler, seed]
for name in ["Validation", "Projection", "Contract", "Privacy", "WasmNeedle", "Shape", "Holder", "Write", "LocalDestructure", "ParameterDestructure", "OptionalRead", "AsyncContainer", "TemporarySlots", "Parenthesized", "Discovery", "Intersection", "Empty"]:
    waits[prefix + "TestProduct_WorkerEnvironment" + name + "Mutant"] = [checks]
for name in ["Slot", "Function", "Registration", "Ingress", "Field", "Purity", "Suspended", "SuspendedCallee"]:
    waits[prefix + "TestProduct_WorkerKV" + name + "Mutant"] = [checks]
for name in ["Catch", "Finally", "Unset", "Trap"]:
    waits[prefix + "TestProduct_WorkerPanic" + name + "Mutant"] = [checks]
for name in ["Await", "Try", "Contract", "Wasm", "Needle"]:
    waits[prefix + "TestProduct_WorkerAsync" + name + "Mutant"] = [checks]
# The Wasm shards build different variants with the one unmutated compiler and the one wasm32-wasi runtime, so each
# waits on what it reads and nothing else: the compiler, and the transform seed, which builds that runtime first and
# which the counted variant copies (products_test.go's workerWasmProduct). The shards ran one after another, each on
# the last, to keep two processes from compiling the identical runtime at once; CachedRuntime's lock per archive key
# (go/compiler/native_runtime/library.go, #0p6x7t7) does that now, and every product builds in a directory of its own, so they
# run beside each other (#a87r8sj: the chain set a compiler tree's products span, 953 s, its last 150 s one at a time).
for index in range(products['TestProduct_WorkerWasm']):
    waits[prefix + f'TestProduct_WorkerWasm_{index:03}'] = [seed, compiler]
for index in range(products['TestProduct_WorkerMutants']):
    waits[prefix + f'TestProduct_WorkerMutants_{index:03}'] = [compiler, checks]
for index in range(products['TestProduct_WorkerJSON']):
    waits[prefix + f'TestProduct_WorkerJSON_{index:03}'] = [compiler]
waits['go/internal/worker/wasm TestProduct_WorkersWasmInputs'] = [compiler]
waits['go/internal/worker/wasm TestProduct_GeneratedCrossingInputs'] = [compiler, 'go/internal/worker/wasm TestProduct_WorkersWasmInputs']
waits['go/internal/split TestProduct_SplitOracleFixtures'] = ['go/tests/oracle TestProduct_OracleCompilingFixtures']
# A Wasm mutant shard builds its own mutated compiler, worker.test and, for two checks, its own mutated transform
# and counted Workers, each keyed by its mutation and laid in an overlay and a build directory of its own (go_plan's
# Run, build_cache's place). It reads the unmutated compiler, the checks' worker.test and the runtime the seed builds,
# and no other shard's product, so it waits on those three and runs beside the other shards (#a87r8sj).
for index in range(products['TestProduct_WorkerWasmMutants']):
    waits[prefix + f'TestProduct_WorkerWasmMutants_{index:03}'] = [compiler, checks, seed]
path = root / 'go/command/steward/policy/product-order.json'
order = json.loads(path.read_text())
order['waits'] = {key: waits.get(key, value) for key, value in order['waits'].items()
                  if not key.startswith(prefix) or key in waits}
order['waits'].update(waits)
path.write_text(json.dumps(order, indent=2) + '\n')
