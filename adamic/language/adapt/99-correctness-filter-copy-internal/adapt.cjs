'use strict';
const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const pins = require('./owners.json');

const digest = (text) => createHash('sha256').update(text).digest('hex');

function locate(text, pin) {
    assert.equal(ts.version, '6.0.3');
    assert(!/\r(?!\n)/.test(text), `${pin.file}: bare CR`);
    const source = ts.createSourceFile(pin.file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${pin.file}: parse diagnostics`);
    const declarations = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === pin.owner,
    );
    assert.equal(declarations.length, pin.declarations, `${pin.file}:${pin.owner}: declaration count changed`);
    const first = declarations[0];
    const last = declarations.at(-1);
    assert(
        last.body && declarations.slice(0, -1).every((node) => !node.body),
        `${pin.file}:${pin.owner}: implementation order changed`,
    );
    const start = first.getStart(source, true);
    const end = last.end;
    const ownerText = text.slice(start, end);
    assert(
        !(ownerText.includes('\r\n') && /(?<!\r)\n/.test(ownerText)),
        `${pin.file}:${pin.owner}: mixed line endings in owner`,
    );
    return { start, end, text: ownerText };
}

function adapt(tree) {
    const plan = pins.map((pin) => {
        assert.equal(digest(pin.before), pin.ownerBeforeSha256, 'before pin corrupt');
        assert.equal(digest(pin.after), pin.ownerAfterSha256, 'after pin corrupt');
        const file = path.join(tree, pin.file);
        const raw = fs.readFileSync(file, 'utf8');
        const owner = locate(raw, pin);
        assert(
            owner.text === pin.before || owner.text === pin.after,
            `${pin.file}:${pin.owner}: drift or half-adapted owner`,
        );
        return { file, raw, updated: raw.slice(0, owner.start) + pin.after + raw.slice(owner.end) };
    });

    const changed = plan.filter((entry) => entry.raw !== entry.updated);
    assert(changed.length === 0 || changed.length === pins.length, 'mixed before and after owners');
    for(const { file, raw } of plan) {
        assert.equal(fs.readFileSync(file, 'utf8'), raw, `${file}: source changed while planning`);
    }
    for(const { file, updated } of changed) fs.writeFileSync(file, updated);
    return { files: changed.length, edits: changed.length, javascriptChanging: true };
}

module.exports = { adapt };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
