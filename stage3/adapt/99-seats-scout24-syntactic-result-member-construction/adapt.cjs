'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');

const file = path.join(process.argv[2], 'src/compiler/expressionToTypeNode.ts');
const text = fs.readFileSync(file, 'utf8');
const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
assert.equal(source.parseDiagnostics.length, 0, file);

const union = `type SyntacticResult =
    | { type: TypeNode; reportFallback: true; }
    | { type: undefined; reportFallback: true; }
    | { type: undefined; reportFallback: false; };`;
const overloads = `function syntacticResult(type: TypeNode | undefined): SyntacticResult;
function syntacticResult(type: undefined, reportFallback: boolean): SyntacticResult;`.split('\n');
const before = `function syntacticResult(type: TypeNode | undefined, reportFallback: boolean = true) {
    return { type, reportFallback } as SyntacticResult;
}`;
const after = `function syntacticResult(type: TypeNode | undefined, reportFallback: boolean = true): SyntacticResult {
    if (type !== undefined) {
        return { type, reportFallback: true };
    }
    if (reportFallback) {
        return { type: undefined, reportFallback: true };
    }
    return { type: undefined, reportFallback: false };
}`;
const presentText = (node) => node.getText(source).replaceAll('\r\n', '\n');

const aliases = source.statements.filter(
    (node) => ts.isTypeAliasDeclaration(node) && node.name.text === 'SyntacticResult',
);
assert.deepEqual(aliases.map(presentText), [union], 'reviewed SyntacticResult union');

const constructors = source.statements.filter(
    (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'syntacticResult',
);
assert.equal(constructors.length, 3, 'reviewed syntacticResult overload group');
assert.deepEqual(constructors.slice(0, 2).map(presentText), overloads, 'reviewed syntacticResult overloads');

const implementation = constructors[2];
const current = presentText(implementation);
assert(current === before || current === after, 'reviewed syntacticResult implementation');
if(current === after) {
    console.log('syntacticResult: already adapted');
}
else {
    const newline = implementation.getText(source).includes('\r\n') ? '\r\n' : '\n';
    const next =
        text.slice(0, implementation.getStart(source)) +
        after.replaceAll('\n', newline) +
        text.slice(implementation.end);
    assert.equal(fs.readFileSync(file, 'utf8'), text, 'concurrent source edit');
    fs.writeFileSync(file, next);
    console.log('syntacticResult: built three members');
}
