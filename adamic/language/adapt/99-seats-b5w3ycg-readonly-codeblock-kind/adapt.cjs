'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
assert.equal(ts.version, '6.0.3');

const file = path.join(process.argv[2], 'src/compiler/transformers/generators.ts');
const before = fs.readFileSync(file, 'utf8');
const source = ts.createSourceFile(file, before, ts.ScriptTarget.Latest, true);
assert.equal(source.parseDiagnostics.length, 0, 'cannot parse generators.ts');

const members = {
    ExceptionBlock: 'kind: CodeBlockKind.Exception;',
    LabeledBlock: 'kind: CodeBlockKind.Labeled;',
    SwitchBlock: 'kind: CodeBlockKind.Switch;',
    LoopBlock: 'kind: CodeBlockKind.Loop;',
    WithBlock: 'kind: CodeBlockKind.With;',
};
const aliases = source.statements.filter((node) => ts.isTypeAliasDeclaration(node) && node.name.text === 'CodeBlock');
assert.equal(aliases.length, 1, 'expected one file-local CodeBlock alias');
assert(
    aliases[0].getText(source) === `type CodeBlock = ${Object.keys(members).join(' | ')};`,
    'unexpected CodeBlock alias',
);

const edits = Object.entries(members).map(([name, expected]) => {
    const owners = source.statements.filter((node) => ts.isInterfaceDeclaration(node) && node.name.text === name);
    assert(
        owners.length === 1 && !owners[0].modifiers?.length && !owners[0].typeParameters && !owners[0].heritageClauses,
        `expected one file-local ${name} interface`,
    );
    const properties = owners[0].members.filter((node) => node.name?.getText(source) === 'kind');
    assert(properties.length === 1 && ts.isPropertySignature(properties[0]), `expected one ${name}.kind property`);
    const property = properties[0];
    const actual = property.getText(source);
    assert(actual === expected, `unexpected ${name}.kind: ${actual}`);
    return { start: property.getStart(source), end: property.getStart(source), text: 'readonly ' };
});

const transformers = source.statements.filter(
    (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'transformGenerators',
);
assert(transformers.length === 1 && transformers[0].body, 'expected one transformGenerators body');
const loopOwners = transformers[0].body.statements.filter(
    (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'endLoopBlock',
);
assert(loopOwners.length === 1 && loopOwners[0].body, 'expected one endLoopBlock body');
const [guard, statement] = loopOwners[0].body.statements;
assert(
    guard &&
        ts.isExpressionStatement(guard) &&
        guard.getText(source) === 'Debug.assert(peekBlockKind() === CodeBlockKind.Loop);',
    'unexpected endLoopBlock kind guard',
);
assert(
    statement &&
        ts.isVariableStatement(statement) &&
        statement.getText(source) === 'const block = endBlock() as SwitchBlock;',
    'unexpected endLoopBlock cast statement',
);
const cast = statement.declarationList.declarations[0].initializer;
assert(
    cast && ts.isAsExpression(cast) && ts.isCallExpression(cast.expression) && ts.isTypeReferenceNode(cast.type),
    'unexpected endLoopBlock cast nodes',
);
edits.push({ start: cast.type.getStart(source), end: cast.type.end, text: 'LoopBlock' });

let after = before;
for(const { start, end, text } of edits.sort((a, b) => b.start - a.start)) {
    after = after.slice(0, start) + text + after.slice(end);
}
fs.writeFileSync(file, after);
console.log(
    JSON.stringify({ files: 1, declarationEdits: edits.length - 1, castRetargets: 1, javascriptChanging: false }),
);
