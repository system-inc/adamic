#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

if(ts.version !== '6.0.3') throw new Error(`expected stock TypeScript 6.0.3, got ${ts.version}`);
if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');

const relative = 'src/compiler/emitter.ts';
const file = path.resolve(process.argv[2], relative);
const text = fs.readFileSync(file, 'utf8');
const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
const fail = (message) => {
    throw new Error(`module-kind copy: ${message}`);
};
if(source.parseDiagnostics.length) fail(`syntax drift in ${relative}`);

const owners = source.statements.filter(
    (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createPrinter',
);
if(owners.length !== 1 || !owners[0].body) {
    fail(`expected one createPrinter owner with a body, found ${owners.length}`);
}
const body = owners[0].body;
const matches = [];
ts.forEachChild(body, function visit(node) {
    if(ts.isFunctionLike(node)) return;
    if(ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && node.name.text === 'moduleKind') {
        matches.push(node);
    }
    ts.forEachChild(node, visit);
});
if(matches.length !== 1) {
    fail(`expected one moduleKind declaration in createPrinter, found ${matches.length}`);
}
const declaration = matches[0];
const list = declaration.parent;
const statement = list.parent;
if(
    !ts.isVariableStatement(statement) ||
    statement.parent !== body ||
    list.declarations.length !== 1 ||
    list.flags & ts.NodeFlags.BlockScoped ||
    declaration.type ||
    !declaration.initializer
) {
    fail('expected createPrinter moduleKind in its own unannotated var statement');
}

const before = 'getEmitModuleKind(printerOptions)';
const after =
    'getEmitModuleKind(typeof printerOptions.module === "number" ? { module: printerOptions.module } : { target: printerOptions.target })';
const start = declaration.initializer.getStart(source);
const at = source.getLineAndCharacterOfPosition(start);
const initializer = declaration.initializer.getText(source);
const edited = initializer === before;
if(!edited && initializer !== after) {
    fail(`unexpected createPrinter moduleKind initializer ${JSON.stringify(initializer)}`);
}
if(edited) {
    if(fs.readFileSync(file, 'utf8') !== text) fail(`source changed during adaptation: ${relative}`);
    fs.writeFileSync(file, text.slice(0, start) + after + text.slice(declaration.initializer.end));
}
console.log(
    JSON.stringify({
        typescript: ts.version,
        task: '#w743639',
        javascriptChanging: true,
        edits: [
            {
                owner: 'createPrinter',
                name: 'moduleKind',
                where: `${relative}:${at.line + 1}:${at.character + 1}`,
                edited,
            },
        ],
    }),
);
