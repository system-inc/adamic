'use strict';
const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const pins = require('./owners.json');

const digest = (text) => createHash('sha256').update(text).digest('hex');
const fields = 'flags: 0, internalFlags: 0, autoGenerate: undefined';
const replacements = new Map([
    ['{ annotatedNodes: [node] } as EmitNode', '{ annotatedNodes: [node], ' + fields + ' }'],
    ['{} as EmitNode', '{ ' + fields + ' }'],
]);

function locate(text, pin) {
    assert.equal(ts.version, '6.0.3');
    assert(!/\r(?!\n)/.test(text), `${pin.file}: bare CR`);
    // The preceding generated-name adapter inserts this one LF in nodeFactory's CRLF import list.
    // Discount that exact occurrence when validating. Parse and write the original bytes.
    const checked = pin.file.endsWith('/nodeFactory.ts')
        ? text.replace(
              /(\r\n    getEmitFlags,\r\n    getIdentifierAutoGenerate,)\n(?=    getIdentifierTypeArguments,\r\n)/,
              '$1\r\n',
          )
        : text;
    assert(!(checked.includes('\r\n') && /(?<!\r)\n/.test(checked)), `${pin.file}: mixed line endings`);
    const source = ts.createSourceFile(pin.file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${pin.file}: parse diagnostics`);
    const owners = [];
    function visit(node) {
        if(ts.isFunctionDeclaration(node) && node.name?.text === pin.owner) owners.push(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(owners.length, 1, `${pin.file}:${pin.owner}: missing or duplicate owner`);
    const [owner] = owners;
    assert.equal(owner.parent, source, `${pin.file}:${pin.owner}: owner moved`);
    return { source, owner, start: owner.getStart(source), end: owner.end };
}

function plan(text, pin) {
    const { source, owner, start, end } = locate(text, pin);
    const current = text.slice(start, end);
    const applied = current === pin.after;
    const expected = pin.sites.map((site) => (applied ? replacements.get(site) : site));
    const sites = [];
    function visit(node) {
        const matchingKind = applied
            ? ts.isObjectLiteralExpression(node)
            : ts.isAsExpression(node) && ts.isObjectLiteralExpression(node.expression);
        if(matchingKind && expected.includes(node.getText(source))) sites.push(node);
        ts.forEachChild(node, visit);
    }
    visit(owner);
    assert.deepEqual(
        sites.map((node) => node.getText(source)),
        expected,
        `${pin.owner}: allocation sites moved or duplicated`,
    );
    assert(current === pin.before || current === pin.after, `${pin.file}:${pin.owner}: drift or half-adapted owner`);
    if(applied) return text;
    let result = text;
    for(const [i, node] of Array.from(sites.entries()).reverse()) {
        result = result.slice(0, node.getStart(source)) + replacements.get(pin.sites[i]) + result.slice(node.end);
    }
    const next = locate(result, pin);
    assert.equal(result.slice(next.start, next.end), pin.after, `${pin.owner}: unexpected owner output`);
    return result;
}

function adapt(tree) {
    const changes = pins.map((pin) => {
        assert.equal(digest(pin.before), pin.ownerBeforeSha256, 'before pin corrupt');
        assert.equal(digest(pin.after), pin.ownerAfterSha256, 'after pin corrupt');
        assert.equal(plan(pin.before, pin), pin.after, 'pin transition differs');
        assert.equal(plan(pin.after, pin), pin.after, 'after pin replay differs');
        const file = path.join(tree, pin.file);
        const raw = fs.readFileSync(file, 'utf8');
        return { file, raw, result: plan(raw, pin) };
    });
    const writes = changes.filter(({ raw, result }) => raw !== result);
    assert(writes.length === 0 || writes.length === changes.length, 'partially adapted files');
    for(const { file, raw } of changes)
        assert.equal(fs.readFileSync(file, 'utf8'), raw, 'source changed while planning');
    for(const { file, result } of writes) fs.writeFileSync(file, result);
    return { files: writes.length, writes: writes.length, owners: writes.length, javascriptChanging: true };
}

module.exports = { adapt };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
