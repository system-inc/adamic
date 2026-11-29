'use strict';

const fs = require('node:fs');
const ts = require('typescript');

for (const file of process.argv.slice(2)) {
    const text = fs.readFileSync(file, 'utf8');
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
    const changes = [];
    function visit(node) {
        const binary = ts.isBinaryExpression(node) &&
            [ts.SyntaxKind.EqualsEqualsEqualsToken, ts.SyntaxKind.ExclamationEqualsEqualsToken].includes(node.operatorToken.kind);
        if (!binary) {
            ts.forEachChild(node, visit);
            return;
        }
        const start = node.getStart(source);
        const line = source.getLineAndCharacterOfPosition(start).line + 1;
        changes.push({ start, end: start, text: 'globalThis.__adamicIdentityStrict(' });
        visit(node.left);
        changes.push({ start: node.left.end, end: node.right.getStart(source), text: ', ' });
        visit(node.right);
        const positive = node.operatorToken.kind === ts.SyntaxKind.EqualsEqualsEqualsToken;
        changes.push({ start: node.end, end: node.end, text: `, ${positive}, ${JSON.stringify(`${file}:${line}`)})` });
    }
    visit(source);
    let offset = 0;
    const pieces = [];
    for (const change of changes) {
        if (change.start < offset) throw Error(`${file}: overlapping comparison edits at ${offset}`);
        pieces.push(text.slice(offset, change.start), change.text);
        offset = change.end;
    }
    pieces.push(text.slice(offset));
    const updated = pieces.join('');
    const output = ts.createSourceFile(file, updated, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
    if (output.parseDiagnostics.length) throw Error(`${file}: ${output.parseDiagnostics[0].messageText}`);
    fs.writeFileSync(file, updated);
    console.log(`${file}: observed ${changes.length / 3} strict comparisons`);
}
