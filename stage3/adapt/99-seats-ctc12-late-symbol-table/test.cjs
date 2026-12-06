'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const test = require('node:test');
const { plan } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
const tree = process.argv[2];
const ref = 'refs/stage3/' + path.basename(__dirname);
const checker = 'src/compiler/checker.ts';
const utilities = 'src/compiler/utilities.ts';
const originalCall = 'const lateSymbols = createSymbolTable() as Map<__String, TransientSymbol>;';
const typedCall = 'const lateSymbols = createSymbolTable<TransientSymbol>();';
const signature = 'export function createSymbolTable(symbols?: readonly Symbol[]): SymbolTable {';
const generic =
    'export function createSymbolTable<S extends Symbol = Symbol>(symbols?: readonly NoInfer<S>[]): Map<__String, S> {';
const oldMap = '    const result = new Map<__String, Symbol>();';
const newMap = '    const result = new Map<__String, S>();';

function snapshot(side) {
    return Object.fromEntries(
        [checker, utilities].map((file) => [
            file,
            execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${file}`], {
                encoding: 'utf8',
                maxBuffer: 8 * 1024 * 1024,
            }),
        ]),
    );
}
const before = snapshot('before');
const after = snapshot('after');

function once(text, original, replacement) {
    assert.equal(text.split(original).length, 2, 'one snapshot anchor');
    return text.replace(original, replacement);
}

test('site 1 family 188: specialized call and producer types', () => {
    assert.equal(after[checker].split(typedCall).length, 2, 'one specialized call in after');
    assert.equal(after[checker], once(before[checker], originalCall, typedCall));
    const newline = before[utilities].includes('\r\n') ? '\r\n' : '\n';
    assert.equal(after[utilities], once(before[utilities], signature + newline + oldMap, generic + newline + newMap));
    assert.deepEqual(plan(before), after);
});

test('second apply refuses', () => {
    assert.throws(() => plan(after), /lateSymbols: already adapted/);
});

test('changed lateSymbols statement refuses', () => {
    const changed = once(before[checker], originalCall, originalCall.replace('TransientSymbol', 'Symbol'));
    assert.throws(() => plan({ ...before, [checker]: changed }), /lateSymbols: statement drift/);
});

test('changed allocation refuses', () => {
    const newline = before[utilities].includes('\r\n') ? '\r\n' : '\n';
    const changed = once(
        before[utilities],
        signature + newline + oldMap,
        signature + newline + oldMap.replace('Symbol>()', 'TransientSymbol>()'),
    );
    assert.throws(() => plan({ ...before, [utilities]: changed }), /createSymbolTable: producer snapshot drift/);
});

test('additional producer return refuses', () => {
    const changed = once(before[utilities], signature, signature + ' if (!symbols) return new Map();');
    assert.throws(() => plan({ ...before, [utilities]: changed }), /createSymbolTable: return paths drift/);
});
