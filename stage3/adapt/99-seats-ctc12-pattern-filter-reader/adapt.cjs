#!/usr/bin/env node
'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const relative = 'src/compiler/checker.ts';
const filterName = 'removeStringLiteralsMatchedByTemplateLiterals';
const readerName = 'isTypeMatchedByTemplateLiteralOrStringMapping';
const filterBefore =
    'const templates = filter(types, isPatternLiteralType) as (TemplateLiteralType | StringMappingType)[];';
const filterAfter = 'const templates = filter(types, isPatternLiteralType);';
const parameterBefore = 'TemplateLiteralType | StringMappingType';
const readerBefore = [
    `function ${readerName}(type: Type, template: ${parameterBefore}) {`,
    '        return template.flags & TypeFlags.TemplateLiteral ?',
    '            isTypeMatchedByTemplateLiteralType(type, template as TemplateLiteralType) :',
    '            isMemberOfStringMapping(type, template);',
    '    }',
].join('\n');
const readerAfter = readerBefore.replace(parameterBefore, 'Type');

function one(nodes, label) {
    assert.equal(nodes.length, 1, `expected one ${label}`);
    return nodes[0];
}
function named(statements, name) {
    return one(
        statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name && node.body),
        name,
    );
}

function adapt(tree) {
    const file = path.join(tree, relative);
    const input = fs.readFileSync(file, 'utf8');
    const source = ts.createSourceFile(file, input, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, relative);
    const owner = named(source.statements, 'createTypeChecker');
    const filter = named(owner.body.statements, filterName);
    const reader = named(owner.body.statements, readerName);
    const statement = one(
        filter.body.statements.filter(
            (node) =>
                ts.isVariableStatement(node) &&
                node.declarationList.declarations.some((decl) => decl.name.getText(source) === 'templates'),
        ),
        'templates statement',
    );
    const statementText = statement.getText(source);
    const readerText = reader.getText(source).replaceAll('\r\n', '\n');
    if(statementText === filterAfter && readerText === readerAfter) {
        throw new Error('family 200 already adapted');
    }
    if(statementText !== filterBefore) {
        throw new Error('family 200 templates statement drift');
    }
    if(readerText !== readerBefore) {
        throw new Error('family 200 reader declaration drift');
    }

    const { initializer } = one(statement.declarationList.declarations, 'templates binding');
    assert(ts.isAsExpression(initializer) && ts.isCallExpression(initializer.expression));
    const parameter = one(
        reader.parameters.filter((node) => node.name.getText(source) === 'template'),
        'template parameter',
    );
    assert(ts.isUnionTypeNode(parameter.type));

    const edits = [
        { start: initializer.expression.end, end: initializer.end, replacement: '' },
        { start: parameter.type.getStart(source), end: parameter.type.end, replacement: 'Type' },
    ];
    let output = input;
    for(const { start, end, replacement } of edits.sort((a, b) => b.start - a.start)) {
        output = output.slice(0, start) + replacement + output.slice(end);
    }
    assert.equal(ts.createSourceFile(file, output, ts.ScriptTarget.Latest, true).parseDiagnostics.length, 0);
    assert.equal(fs.readFileSync(file, 'utf8'), input, 'source changed during planning');
    fs.writeFileSync(file, output);
    return { files: 1, edits: edits.length };
}

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
