'use strict';
const fs = require('node:fs'),
    path = require('node:path'),
    assert = require('node:assert/strict');
const adapter = require('./adapt.cjs');
const [tree, work, output] = process.argv.slice(2);
const before = fs.readFileSync(path.join(tree, 'src/compiler/debug.ts'), 'utf8');
const result = adapter.plan(before);
assert.equal(result.edits, 4);
const after = result.after;
assert.equal(adapter.plan(after).edits, 0);
assert.equal(adapter.plan(after).after, after);
const cases = [];
fs.mkdirSync(path.join(work, 'src/compiler'), { recursive: true });
const file = path.join(work, 'src/compiler/debug.ts');
const mutants = [
    ...adapter.pins.map((p) => ({ name: 'one restored message ' + p.owner, text: after.replace(p.after, p.before) })),
    {
        name: 'condition changed',
        text: before.replace('test === undefined || every(nodes, test)', 'test === undefined && every(nodes, test)'),
    },
    { name: 'throw class changed', text: before.replace('const e = new Error(', 'const e = new TypeError(') },
    { name: 'throw site changed', text: before.replace('throw e;', 'return e as never;') },
    { name: 'message not reviewed', text: before.replace('Node array did not pass test', 'Array failed predicate') },
];
for(const mutant of mutants) {
    assert.notEqual(mutant.text, before);
    fs.writeFileSync(file, mutant.text);
    let error;
    try {
        adapter.adapt(work);
    }
    catch(e) {
        error = e.message;
    }
    assert(error, mutant.name + ' accepted');
    assert.equal(fs.readFileSync(file, 'utf8'), mutant.text, 'rejection wrote the source');
    cases.push({ name: mutant.name, rejected: true, message: error });
}
fs.writeFileSync(file, before);
assert.equal(adapter.adapt(work).edits, 4);
assert.equal(fs.readFileSync(file, 'utf8'), after);
assert.equal(adapter.adapt(work).edits, 0);
fs.writeFileSync(
    output,
    JSON.stringify({ idempotent: true, edits: 4, allMutantsRejectedWithoutWriting: true, cases }, null, 2) + '\n',
);
console.log('4 exact message edits; idempotent; 8 owner and throw mutants rejected without writes');
