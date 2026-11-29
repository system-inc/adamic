'use strict';

const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const {file, plan} = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs <applied tree>');
const tree = path.resolve(process.argv[2]);
const snapshot = 'refs/stage3/' + path.basename(__dirname);

function show(side) {
    return execFileSync('git', ['-C', tree, 'show', `${snapshot}-${side}:${file}`],
        {encoding: 'utf8', maxBuffer: 16 * 1024 * 1024});
}

const before = show('before');
const after = show('after');
const edits = [
    [
        "C-param",
        "node: TypeNode",
        "node: TypeNode | import(\"./types.js\").NullLiteral | ThisExpression | Identifier | QualifiedName | PropertyAccessExpression"
    ],
    [
        "C1",
        "case SyntaxKind.NullKeyword as TypeNodeSyntaxKind:",
        "case SyntaxKind.NullKeyword:"
    ],
    [
        "C2",
        "case SyntaxKind.ThisKeyword as TypeNodeSyntaxKind:",
        "case SyntaxKind.ThisKeyword:"
    ],
    [
        "C3",
        "case SyntaxKind.Identifier as TypeNodeSyntaxKind:",
        "case SyntaxKind.Identifier:"
    ],
    [
        "C4",
        "case SyntaxKind.QualifiedName as TypeNodeSyntaxKind:",
        "case SyntaxKind.QualifiedName:"
    ],
    [
        "C5",
        "case SyntaxKind.PropertyAccessExpression as TypeNodeSyntaxKind:",
        "case SyntaxKind.PropertyAccessExpression:"
    ]
];

let failures = 0;
function row(name, check) {
    try {
        check();
        console.log('PASS ' + name);
    }
    catch (error) {
        failures++;
        console.error('FAIL ' + name + ': ' + error.message);
    }
}

function workerText(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    let result;
    function visit(node) {
        if (ts.isFunctionDeclaration(node) && node.name?.text === 'getTypeFromTypeNodeWorker') {
            assert.equal(result, undefined, 'duplicate worker');
            result = node.getText(source);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert(result, 'missing worker');
    return result;
}

function replaceWorker(original, revised) {
    const worker = workerText(before);
    return before.replace(worker, () => worker.replace(original, () => revised));
}

for (const [id, original, revised] of edits) {
    row(id + ' statement', () => {
        assert.equal(workerText(before).split(original).length, 2, 'before occurrences');
        assert.equal(workerText(after).split(revised).length, 2, 'after occurrences');
    });
    row(id + ' drift', () => {
        const index = id === 'C-param' ? original.indexOf(' ') : original.indexOf(' as ');
        assert(index >= 0, 'drift needs an interior space');
        const changed = original.slice(0, index) + '\t' + original.slice(index + 1);
        assert.throws(() => plan(replaceWorker(original, changed)), new RegExp(id));
    });
}
row('kind switch drift', () => assert.throws(
    () => plan(replaceWorker('switch (node.kind)', 'switch (node .kind)')),
    /kind switch/));
row('only specified replacements', () => {
    let expected = workerText(before);
    for (const [, original, revised] of edits) expected = expected.replace(original, () => revised);
    assert(before.replace(workerText(before), () => expected) === after, 'unexpected snapshot bytes');
});
row('replay', () => {
    let expected = workerText(before);
    for (const [, original, revised] of edits) expected = expected.replace(original, () => revised);
    assert(plan(before) === before.replace(workerText(before), () => expected) && plan(before) === after);
});
row('idempotent', () => assert(plan(after) === after));
row('mixed input', () => {
    const [, original, revised] = edits[0];
    assert.throws(() => plan(replaceWorker(original, revised)), /partly adapted input/);
});
row('whole checker JavaScript identical', () => {
    const emit = source => ts.transpileModule(source, {
        fileName: file, compilerOptions: {target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS},
    }).outputText;
    assert(emit(before) === emit(after), 'checker JavaScript differs');
});
row('isolated declaration emit identical', () => {
    const beforeDeclaration = ts.transpileDeclaration(before, {fileName: file});
    const afterDeclaration = ts.transpileDeclaration(after, {fileName: file});
    assert.equal(beforeDeclaration.diagnostics.length, 0);
    assert.equal(afterDeclaration.diagnostics.length, 0);
    assert(beforeDeclaration.outputText === afterDeclaration.outputText);
    assert(!afterDeclaration.outputText.includes('getTypeFromTypeNodeWorker'));
});
process.exitCode = failures ? 1 : 0;
