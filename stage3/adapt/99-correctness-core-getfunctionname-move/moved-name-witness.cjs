'use strict';
const fs = require('fs'),
    assert = require('assert/strict'),
    ts = require('/workspace/adamic/stage3/api/node_modules/typescript');
const s = '/workspace/scratch/core-finish';
const before = require(s + '/head1/built/local/typescript.js'),
    normalAfter = require(s + '/head2/built/local/typescript.js');
assert.equal(typeof before.Debug.getFunctionName, 'function');
assert.equal(normalAfter.Debug.getFunctionName, undefined);
assert(!Object.hasOwn(normalAfter.Debug, 'getFunctionName'));
assert.equal(normalAfter.getFunctionName, undefined);
assert(!Object.hasOwn(normalAfter, 'getFunctionName'));
assert.deepEqual(Object.getOwnPropertyNames(before).sort(), Object.getOwnPropertyNames(normalAfter).sort());
assert.deepEqual(
    Object.getOwnPropertyNames(before.Debug)
        .filter((k) => k !== 'getFunctionName')
        .sort(),
    Object.getOwnPropertyNames(normalAfter.Debug).sort(),
);
const file = s + '/measure-after/built/local/typescript.js';
let text = fs.readFileSync(file, 'utf8');
const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
let found = [];
function visit(n) {
    if(ts.isFunctionDeclaration(n) && n.name?.text === 'getFunctionName') found.push(n);
    ts.forEachChild(n, visit);
}
visit(source);
assert.equal(found.length, 1);
const n = found[0];
text = text.slice(0, n.end) + ';globalThis.__movedNameWitness=getFunctionName;' + text.slice(n.end);
fs.writeFileSync(s + '/raw/moved-control-library.cjs', text);
require(s + '/raw/moved-control-library.cjs');
assert.equal(typeof globalThis.__movedNameWitness, 'function');
const deleted = function deletedName() {};
delete deleted.name;
const anonymous = () => {};
Object.defineProperty(anonymous, 'name', { value: '' });
const rows = [];
for(const [kind, value] of [
    ['named', function namedWitness() {}],
    ['arrow', () => {}],
    ['bound', function boundWitness() {}.bind(null)],
    ['empty name', anonymous],
    ['deleted own name', deleted],
    ['nonfunction', null],
]) {
    const original = before.Debug.getFunctionName(value),
        moved = globalThis.__movedNameWitness(value);
    assert.equal(original, moved);
    rows.push({ kind, original, moved });
}
fs.writeFileSync(
    s + '/raw/moved-name-witness.json',
    JSON.stringify(
        {
            passed: true,
            normalDebugLosesOnlyGetFunctionName: true,
            normalTsRootKeysUnchanged: true,
            noRootOrDebugReexport: true,
            actualMovedFunctionExposedOnlyInControlCopy: true,
            cases: rows,
        },
        null,
        2,
    ) + '\n',
);
console.log(
    'actual moved helper returns same names in six edge classes; normal ts.Debug loses only the helper, no root re-export',
);
