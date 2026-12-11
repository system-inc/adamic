'use strict';
// node test.cjs STOCK ADAPTED: STOCK is TypeScript 6.0.3's own typescript.js, adamic/language/api's, and ADAPTED the
// typescript.js the adapted tree builds (built/local/typescript.js in go/progress/adapted_tree's product), as
// TestWasmCryptoImportLoadsBothCompilers hands them. Each check prints `--- PASS: <name>` or
// `--- FAIL: <name> (<why>)`, and any failure exits 1.
//
// The adapter moves sys.ts's crypto load from a guarded `require("crypto")` inside getNodeSystem to a module-scope
// `import * as _crypto from "node:crypto"`, so the built compiler loads node:crypto when it loads, and the Node host's
// hash stores stop testing whether it loaded (#a63qc3y). Each check loads a compiler in a Node of its own, so no load
// sees another's module cache:
//   TestCryptoHashesAsStock: with node:crypto present, both compilers load, and ts.sys.createHash and
//     ts.sys.createSHA256Hash give Node's own SHA-256 of the same inputs, stock's and adapted's alike.
//   TestCryptoAbsentStopsTheAdaptedLoad: with crypto made absent, stock loads and falls back to djb2, with no
//     createSHA256Hash, and the adapted compiler stops at its load with the module-not-found error for `crypto`, the
//     specifier its bundle requires, the JavaScript change the ledger declares.
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');

assert.equal(process.argv.length, 4, 'usage: node test.cjs STOCK ADAPTED');
const [stock, adapted] = process.argv.slice(2).map((file) => path.resolve(file));

// What one load says, as JSON on its last line: the error that stopped it, or the host's hashes of each input. With
// absent set, a require of crypto or node:crypto throws Node's own module-not-found error first.
const probe = `
const Module = require('node:module');
const [compiler, absent, inputs] = [process.argv[1], process.argv[2] === 'absent', JSON.parse(process.argv[3])];
if (absent) {
    const load = Module._load;
    Module._load = function (request, ...rest) {
        if (request === 'crypto' || request === 'node:crypto') {
            const error = new Error("Cannot find module '" + request + "'");
            error.code = 'MODULE_NOT_FOUND';
            throw error;
        }
        return load.call(this, request, ...rest);
    };
}
let ts;
try {
    ts = require(compiler);
}
catch (error) {
    console.log(JSON.stringify({ stopped: { code: error.code, message: error.message.split('\\n')[0] } }));
    process.exit(0);
}
console.log(JSON.stringify({
    version: ts.version,
    createHash: inputs.map((input) => ts.sys.createHash(input)),
    createSHA256Hash: typeof ts.sys.createSHA256Hash === 'function'
        ? inputs.map((input) => ts.sys.createSHA256Hash(input))
        : null,
}));
`;
const inputs = ['', 'adamic', 'export const x = 1;\n', 'ü\u{1F600}'];
function load(compiler, absent) {
    const side = absent ? 'absent' : 'present';
    const ran = spawnSync(process.execPath, ['-e', probe, compiler, side, JSON.stringify(inputs)], {
        encoding: 'utf8',
        timeout: 120000,
    });
    assert.equal(ran.error, undefined, `${compiler}: node didn't run: ${ran.error}`);
    assert.equal(ran.status, 0, `${compiler}: the probe exited ${ran.status}: ${ran.stderr.trim().split('\n').at(-1)}`);
    return JSON.parse(ran.stdout.trim().split('\n').at(-1));
}

let failed = 0;
const verdicts = [];
function check(name, body) {
    try {
        body();
        verdicts.push(`--- PASS: ${name}`);
    }
    catch(error) {
        failed++;
        verdicts.push(`--- FAIL: ${name} (${String(error?.message).split('\n').join(' | ')})`);
    }
}

const sha256 = (input) => crypto.createHash('sha256').update(input).digest('hex');

check('TestCryptoHashesAsStock', () => {
    const want = inputs.map(sha256);
    for(const [label, compiler] of [
        ['stock', stock],
        ['adapted', adapted],
    ]) {
        const said = load(compiler, false);
        assert.equal(said.stopped, undefined, `${label} stopped at its load: ${JSON.stringify(said.stopped)}`);
        assert.equal(said.version, '6.0.3', `${label}'s version`);
        assert.deepEqual(said.createHash, want, `${label}'s createHash is not SHA-256`);
        assert.deepEqual(said.createSHA256Hash, want, `${label}'s createSHA256Hash is not SHA-256`);
    }
});

check('TestCryptoAbsentStopsTheAdaptedLoad', () => {
    const stockSaid = load(stock, true);
    assert.equal(stockSaid.stopped, undefined, `stock stopped at its load: ${JSON.stringify(stockSaid.stopped)}`);
    assert.equal(stockSaid.createSHA256Hash, null, "stock's createSHA256Hash without crypto");
    stockSaid.createHash.forEach((hash, index) =>
        assert.notEqual(hash, sha256(inputs[index]), "stock's createHash without crypto is still SHA-256"),
    );
    // The adapter writes `import * as _crypto from "node:crypto"` into sys.ts, but TypeScript's build bundles for the
    // Node its package.json names, `>=14.17`, which predates the `node:` scheme in require, so esbuild drops the
    // prefix: the built compiler requires `crypto`, as stock's own bundle requires `fs` and `os`, and its load stops
    // naming `crypto`. The bundle's text says so first, so a build that kept the prefix is red here, not passed.
    const bundle = fs.readFileSync(adapted, 'utf8');
    assert(!bundle.includes('"node:crypto"'), 'the adapted bundle names node:crypto; the expected stop is wrong');
    assert(bundle.includes('require("crypto")'), 'the adapted bundle requires no crypto');
    const adaptedSaid = load(adapted, true);
    assert.deepEqual(
        adaptedSaid.stopped,
        { code: 'MODULE_NOT_FOUND', message: "Cannot find module 'crypto'" },
        `the adapted compiler without crypto: ${JSON.stringify(adaptedSaid)}`,
    );
});

// The verdicts are the run's last lines, since verify's Mutants step reads a run's last 30.
for(const verdict of verdicts) console.log(verdict);
console.log(failed === 0 ? 'test.cjs: PASS' : `test.cjs: FAIL (${failed})`);
process.exit(failed === 0 ? 0 : 1);
