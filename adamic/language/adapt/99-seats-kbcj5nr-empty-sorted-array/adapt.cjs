#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
if(ts.version !== '6.0.3') throw new Error(`expected TypeScript 6.0.3, got ${ts.version}`);

const relative = 'src/compiler/program.ts';
const name = 'emptySortedArray';
const brand = 'SortedReadonlyArray<Diagnostic>';
const constant = 'const emptySortedArray: SortedReadonlyArray<never> = [] as unknown as SortedReadonlyArray<never>;';
const trueArm = 'sortAndDeduplicateDiagnostics(getTypeChecker().getGlobalDiagnostics().slice())';

function one(nodes, label) {
    if(nodes.length !== 1) throw new Error(`expected one ${label}, got ${nodes.length}`);
    return nodes[0];
}

function plan(text) {
    const source = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error('program.ts does not parse');
    const implementation = one(
        source.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createProgram' && node.body,
        ),
        'createProgram implementation',
    );
    const getter = one(
        implementation.body.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'getGlobalDiagnostics',
        ),
        'getGlobalDiagnostics declaration',
    );
    if(
        getter.parameters.length ||
        getter.typeParameters ||
        getter.type?.getText(source) !== brand ||
        getter.modifiers?.length ||
        !getter.body ||
        getter.body.statements.length !== 1
    ) {
        throw new Error('getGlobalDiagnostics declaration drift');
    }
    const [ret] = getter.body.statements;
    if(!ts.isReturnStatement(ret) || !ret.expression || !ts.isConditionalExpression(ret.expression)) {
        throw new Error('getGlobalDiagnostics return drift');
    }
    const { condition, whenTrue, whenFalse } = ret.expression;
    if(!ts.isPropertyAccessExpression(condition) || condition.getText(source) !== 'rootNames.length') {
        throw new Error('getGlobalDiagnostics condition drift');
    }
    if(!ts.isCallExpression(whenTrue) || whenTrue.getText(source) !== trueArm) {
        throw new Error('getGlobalDiagnostics true arm drift');
    }
    if(ret.getText(source) !== `return rootNames.length ? ${trueArm} : ${whenFalse.getText(source)};`) {
        throw new Error('getGlobalDiagnostics return text drift');
    }

    const declarations = [];
    function find(node) {
        if(ts.isIdentifier(node) && node.text === name && ts.isDeclarationName(node)) declarations.push(node);
        ts.forEachChild(node, find);
    }
    find(source);

    if(ts.isIdentifier(whenFalse) && whenFalse.text === name) {
        const last = source.statements.at(-1);
        if(
            declarations.length === 1 &&
            last &&
            ts.isVariableStatement(last) &&
            last.getText(source) === constant &&
            last.declarationList.declarations[0]?.name === declarations[0]
        ) {
            return text;
        }
        throw new Error('emptySortedArray reference without its exact module-end declaration');
    }
    if(declarations.length) throw new Error('emptySortedArray already declared');

    if(
        !ts.isAsExpression(whenFalse) ||
        whenFalse.type.getText(source) !== brand ||
        !ts.isAsExpression(whenFalse.expression)
    ) {
        throw new Error('getGlobalDiagnostics outer cast drift');
    }
    const inner = whenFalse.expression;
    if(inner.type.kind !== ts.SyntaxKind.AnyKeyword) {
        throw new Error('getGlobalDiagnostics inner cast target must be any');
    }
    if(
        !ts.isIdentifier(inner.expression) ||
        inner.expression.text !== 'emptyArray' ||
        inner.getText(source) !== `emptyArray as ${inner.type.getText(source)}` ||
        whenFalse.getText(source) !== `${inner.getText(source)} as ${brand}`
    ) {
        throw new Error('getGlobalDiagnostics cast operand or text drift');
    }

    const newline = text.includes('\r\n') ? '\r\n' : '\n';
    const end = source.endOfFileToken.end;
    const declaration = (text.endsWith(newline) ? '' : newline) + constant + newline;
    return (
        text.slice(0, whenFalse.getStart(source)) +
        name +
        text.slice(whenFalse.end, end) +
        declaration +
        text.slice(end)
    );
}

if(require.main === module) {
    if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs ADAPTED_TREE');
    const tree = process.argv[2];
    const file = path.join(tree, relative);
    const text = fs.readFileSync(file, 'utf8');
    const adapted = plan(text);
    if(adapted !== text) fs.writeFileSync(file, adapted);
    console.log(JSON.stringify({ files: adapted === text ? 0 : 1 }));
}
module.exports = { plan, relative };
