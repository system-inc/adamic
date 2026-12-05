'use strict';
const fs = require('node:fs'),
    assert = require('node:assert/strict'),
    ts = require('/workspace/adamic/stage3/api/node_modules/typescript'),
    cp = require('node:child_process');
const dir = '/workspace/adamic/stage3/adapt/99-correctness-core-compare',
    adapter = require(dir + '/adapt.cjs'),
    pin = require(dir + '/owners.json')[0],
    text = fs
        .readFileSync('/workspace/scratch/core-compare-amend/before/src/compiler/core.ts', 'utf8')
        .replaceAll('\r\n', '\n');
const first = adapter.plan(text, ts);
assert.equal(first.edits, 1);
assert.equal(first.text, text.replace(pin.before, pin.after));
assert.equal(adapter.plan(first.text, ts).edits, 0);
const refusals = [];
for(const [name, owner] of [
    ['missing', ''],
    ['duplicate', pin.before + '\n' + pin.before],
    ['nested', 'namespace moved {\n' + pin.before + '\n}'],
    ['changed', pin.before.replace('return a === b', 'return a == b')],
    ['half adapted', pin.after.replace('typeof a === "number"', 'typeof a === "boolean"')],
    ['missing overload', pin.before.slice(pin.before.indexOf('\n') + 1)],
    ['extra overload', 'export function compareComparableValues(a: boolean, b: boolean): Comparison;\n' + pin.before],
    ['parse error', pin.before + '\nfunction {'],
]) {
    assert.throws(() => adapter.plan(text.replace(pin.before, owner), ts), undefined, name);
    refusals.push(name);
}
for(const nl of ['\n', '\r\n']) {
    const input = (text + '\n// foreign edit preserved\n').replaceAll('\n', nl);
    const result = adapter.plan(input, ts);
    assert.equal(result.text, input.replace(pin.before.replaceAll('\n', nl), pin.after.replaceAll('\n', nl)));
    assert.equal(adapter.plan(result.text, ts).edits, 0);
}
const tree = '/workspace/scratch/core-compare-amend/contract-tree',
    file = tree + '/src/compiler/core.ts';
fs.mkdirSync(tree + '/src/compiler', { recursive: true });
fs.writeFileSync(file, text);
const env = { ...process.env, NODE_PATH: '/workspace/adamic/stage3/api/node_modules' };
const childExits = [];
const run = () => {
    const child = cp.spawnSync(process.execPath, [dir + '/adapt.cjs', tree], { env, encoding: 'utf8' });
    childExits.push({ label: 'adapter', childExitCode: child.status, signal: child.signal });
    fs.writeFileSync(
        '/workspace/scratch/core-compare-amend/contract-child-exits.json',
        JSON.stringify(childExits, null, 2) + '\n',
    );
    if(child.status !== 0) {
        console.error('adapter childExitCode=' + child.status + ' ' + child.stderr);
        process.exit(child.status === null ? 1 : child.status);
    }
    return JSON.parse(child.stdout);
};
assert.equal(run().edits, 1);
const bytes = fs.readFileSync(file),
    mtime = fs.statSync(file, { bigint: true }).mtimeNs;
assert.equal(run().edits, 0);
assert.deepEqual(fs.readFileSync(file), bytes);
assert.equal(fs.statSync(file, { bigint: true }).mtimeNs, mtime);
fs.writeFileSync(file, text.replace(pin.before, pin.before.replace('return a === b', 'return a == b')));
const driftBytes = fs.readFileSync(file),
    driftMtime = fs.statSync(file, { bigint: true }).mtimeNs;
const fail = cp.spawnSync(process.execPath, [dir + '/adapt.cjs', tree], { env, encoding: 'utf8' });
childExits.push({ label: 'drift refusal', childExitCode: fail.status, signal: fail.signal });
fs.writeFileSync(
    '/workspace/scratch/core-compare-amend/contract-child-exits.json',
    JSON.stringify(childExits, null, 2) + '\n',
);
if(fail.status !== 1 && fail.status !== 0) {
    console.error('drift childExitCode=' + fail.status);
    process.exit(fail.status === null ? 1 : fail.status);
}
assert.equal(fail.status, 1);
assert(fail.stderr.includes('changed or half-adapted compareComparableValues owner'));
assert.deepEqual(fs.readFileSync(file), driftBytes);
assert.equal(fs.statSync(file, { bigint: true }).mtimeNs, driftMtime);
console.log(
    JSON.stringify(
        {
            refusals,
            LFandCRLFPreserved: true,
            foreignEditPreserved: true,
            exactOwnerOnly: true,
            replayBytesAndMtimePreserved: true,
            noWriteRefusal: true,
            childExits,
        },
        null,
        2,
    ),
);
