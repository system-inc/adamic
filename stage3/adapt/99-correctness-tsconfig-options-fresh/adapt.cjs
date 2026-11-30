'use strict';
const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const [pin] = require('./owners.json');

const digest = text => createHash('sha256').update(text).digest('hex');

function locate(text) {
    assert.equal(ts.version, '6.0.3');
    assert(!/\r(?!\n)/.test(text), `${pin.file}: bare CR`);
    assert(!(text.includes('\r\n') && /(?<!\r)\n/.test(text)), `${pin.file}: mixed line endings`);
    const source = ts.createSourceFile(pin.file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${pin.file}: parse diagnostics`);
    const found = [];
    function visit(node) {
        if (ts.SyntaxKind[node.kind] === pin.kind && node.name?.text === pin.owner) found.push(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(found.length, 1, `${pin.file}:${pin.owner}: missing or duplicate owner`);
    const owner = found[0];
    return {source, owner, start: owner.getStart(source), end: owner.end};
}

// The owner's text from a whole file, for the witness: the function declaration alone.
function owner(text) {
    const {start, end} = locate(text);
    return text.slice(start, end);
}

// Adamic's ruling on #db79g62, Nov 30: the bag convertToTSConfig's last assign writes into is built as a fresh local
// first, so that write's target is a fresh object literal. The literal moves one statement up, out of config's
// initializer, where it was already the first thing evaluated, and config holds it as its first key, so the evaluation
// order, config's own key order and the bag's identity are what stock has.
function hoist(text) {
    const source = ts.createSourceFile('owner.ts', text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'owner text does not parse');
    const [declaration] = source.statements;
    assert(ts.isFunctionDeclaration(declaration) && declaration.name?.text === pin.owner && declaration.body, 'not the owner');
    const statements = declaration.body.statements.filter(statement => ts.isVariableStatement(statement) &&
        statement.declarationList.declarations.some(item => item.name.getText(source) === 'config'));
    assert.equal(statements.length, 1, 'expected one config declaration');
    const [statement] = statements;
    const [config] = statement.declarationList.declarations;
    assert(config.initializer && ts.isObjectLiteralExpression(config.initializer), 'config is not an object literal');
    const [first] = config.initializer.properties;
    assert(first && ts.isPropertyAssignment(first) && first.name.getText(source) === 'compilerOptions' &&
        ts.isObjectLiteralExpression(first.initializer), 'config does not open with its compilerOptions literal');
    const calls = [];
    (function visit(node) {
        if (ts.isCallExpression(node) && node.expression.getText(source) === 'assign') calls.push(node);
        ts.forEachChild(node, visit);
    })(declaration.body);
    assert.equal(calls.length, 1, 'expected one assign call');
    const [target] = calls[0].arguments;
    assert.equal(target.getText(source), 'config.compilerOptions', 'assign does not write config.compilerOptions');
    const newline = text.includes('\r\n') ? '\r\n' : '\n';
    const start = statement.getStart(source);
    const indent = text.slice(text.lastIndexOf('\n', start - 1) + 1, start);
    assert(/^[ \t]+$/.test(indent), 'unexpected config indentation');
    const literal = first.initializer.getText(source).split(newline);
    assert(literal.slice(1).every(line => line.startsWith('    ')), 'unexpected literal indentation');
    const hoisted = [literal[0], ...literal.slice(1).map(line => line.slice(4))].join(newline);
    const edits = [
        {start: target.getStart(source), end: target.end, text: 'compilerOptions'},
        {start: first.getStart(source), end: first.end, text: 'compilerOptions'},
        {start, end: start, text: `const compilerOptions: CompilerOptions = ${hoisted};${newline}${indent}`},
    ];
    let result = text;
    for (const edit of edits.sort((a, b) => b.start - a.start)) result = result.slice(0, edit.start) + edit.text + result.slice(edit.end);
    return result;
}

function adapt(tree) {
    assert.equal(digest(pin.before), pin.ownerBeforeSha256, 'before pin corrupt');
    assert.equal(digest(pin.after), pin.ownerAfterSha256, 'after pin corrupt');
    assert(hoist(pin.before) === pin.after, 'after pin is not the hoisted before pin');
    const file = path.join(tree, pin.file);
    const raw = fs.readFileSync(file, 'utf8');
    const {start, end} = locate(raw);
    const current = raw.slice(start, end);
    assert(current === pin.before || current === pin.after, `${pin.file}:${pin.owner}: drift or half-adapted owner`);
    const result = current === pin.after ? raw : raw.slice(0, start) + pin.after + raw.slice(end);
    assert.equal(fs.readFileSync(file, 'utf8'), raw, 'source changed while planning');
    const writes = Number(result !== raw);
    if (writes) fs.writeFileSync(file, result);
    return {files: writes, writes, owners: writes, javascriptChanging: true};
}

module.exports = {adapt, owner, hoist};
if (require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
