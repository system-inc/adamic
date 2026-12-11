'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const { adapt, file } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/99-z-optimizer-antecedent-local-type';
function snapshot(side) {
    return execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${file}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
}

const before = snapshot('before');
const after = snapshot('after');
const original = 'const antecedent = canHaveFlowNode(expr) && expr.flowNode ||';
const annotated = 'const antecedent: FlowNode | undefined = canHaveFlowNode(expr) && expr.flowNode ||';
assert.notEqual(before, after, 'expected the annotation in the after snapshot');
assert.equal(after, before.replace(original, annotated), 'expected only the annotation');

const root = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-antecedent-local-type-'));
try {
    const target = path.join(root, file);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, before);
    assert.deepEqual(adapt(root), { files: 1, edits: 1 });
    assert.equal(fs.readFileSync(target, 'utf8'), after);
    console.log('PASS first apply matches the after snapshot');

    const mtime = fs.statSync(target).mtimeMs;
    assert.deepEqual(adapt(root), { files: 0, edits: 0 });
    assert.equal(fs.readFileSync(target, 'utf8'), after);
    assert.equal(fs.statSync(target).mtimeMs, mtime);
    console.log('PASS second apply writes nothing');

    const start = before.indexOf(original);
    assert(start >= 0);
    const end = before.indexOf('/*antecedent*/ undefined);', start) + '/*antecedent*/ undefined);'.length;
    const statement = before.slice(start, end);
    for(const [label, changed, reason] of [
        ['missing', before.replace(original, original.replace('antecedent', 'other')), /expected exactly one/],
        ['duplicate', before + '\n' + statement, /expected exactly one/],
        [
            'initializer drift',
            before.replace(original, original.replace('expr.flowNode', 'other.flowNode')),
            /expected exactly one/,
        ],
        [
            'annotation drift',
            before.replace(original, annotated.replace('FlowNode | undefined', 'FlowNode')),
            /declaration drift/,
        ],
    ]) {
        assert.notEqual(changed, before);
        fs.writeFileSync(target, changed);
        assert.throws(() => adapt(root), reason, label);
        assert.equal(fs.readFileSync(target, 'utf8'), changed, label);
        console.log(`PASS ${label} rejected before writing`);
    }
}
finally {
    fs.rmSync(root, { recursive: true, force: true });
}

const options = { fileName: file, compilerOptions: { target: ts.ScriptTarget.ESNext, stripInternal: true } };
assert.equal(ts.transpileModule(before, options).outputText, ts.transpileModule(after, options).outputText);
console.log('PASS checker.ts JavaScript is byte-identical');
assert.equal(ts.transpileDeclaration(before, options).outputText, ts.transpileDeclaration(after, options).outputText);
console.log('PASS checker.ts declaration emission is byte-identical');
