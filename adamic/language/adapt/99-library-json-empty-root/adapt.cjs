#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

if(ts.version !== '6.0.3') {
    throw new Error(`expected stock TypeScript 6.0.3, got ${ts.version}`);
}
if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');

const relative = 'src/compiler/commandLineParser.ts';
const ownerName = 'convertToJson';
const bindingName = 'emptyRoot';
const fileName = path.join(process.argv[2], relative);
const text = fs.readFileSync(fileName, 'utf8');
const source = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true);
const before = ['if (!rootExpression) {', '        return returnValue ? {} : undefined;', '    }'].join('\r\n');
const after = [
    'if (!rootExpression) {',
    '        if (returnValue) {',
    '            const emptyRoot: AdamicJsonRecoveryObject = {};',
    '            return emptyRoot;',
    '        }',
    '        return undefined;',
    '    }',
].join('\r\n');

const owners = source.statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === ownerName);
if(owners.length !== 1 || !owners[0].body) {
    throw new Error(`${relative}: expected one ${ownerName} function body, found ${owners.length}`);
}
const owner = owners[0];
const guards = owner.body.statements.filter(
    (node) =>
        ts.isIfStatement(node) &&
        ts.isPrefixUnaryExpression(node.expression) &&
        node.expression.operator === ts.SyntaxKind.ExclamationToken &&
        ts.isIdentifier(node.expression.operand) &&
        node.expression.operand.text === 'rootExpression',
);
if(guards.length !== 1) {
    throw new Error(`${relative}: expected one !rootExpression guard in ${ownerName}, found ${guards.length}`);
}
const guard = guards[0];
if(guard !== owner.body.statements[0]) {
    throw new Error(`${relative}: !rootExpression is no longer the first statement in ${ownerName}`);
}
const written = guard.getText(source);
if(written !== before && written !== after) {
    throw new Error(`${relative}: unexpected !rootExpression guard in ${ownerName}: ${JSON.stringify(written)}`);
}
function hasBindingName(node) {
    if(node === guard) return false;
    if(ts.isIdentifier(node) && node.text === bindingName) return true;
    return ts.forEachChild(node, hasBindingName);
}
if(hasBindingName(owner)) {
    throw new Error(`${relative}: ${bindingName} already occurs in ${ownerName}`);
}

const start = guard.getStart(source);
const edited = written === before;
if(edited) {
    if(fs.readFileSync(fileName, 'utf8') !== text) {
        throw new Error(`source changed during adaptation: ${relative}`);
    }
    fs.writeFileSync(fileName, text.slice(0, start) + after + text.slice(guard.end));
}
const at = source.getLineAndCharacterOfPosition(start);
console.log(
    JSON.stringify({
        typescript: ts.version,
        task: '#w743639',
        javascriptChanging: true,
        edits: [{ owner: ownerName, where: `${relative}:${at.line + 1}:${at.character + 1}`, edited }],
    }),
);
