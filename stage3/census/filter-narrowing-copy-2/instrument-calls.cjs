'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const [tree, census] = process.argv.slice(2);
const selected = JSON.parse(fs.readFileSync(census, 'utf8')).rows.filter(row =>
    row.signature.includes('U extends T') && !row.signature.includes('array: readonly'));
for (const [file, sites] of Map.groupBy(selected, site => site.file)) {
    const location = path.join(tree, file);
    const before = fs.readFileSync(location, 'utf8');
    const source = ts.createSourceFile(file, before, ts.ScriptTarget.Latest, true);
    const edits = [];
    const byStart = new Map(sites.map(site => [
        source.getPositionOfLineAndCharacter(site.line - 1, site.column - 1), site,
    ]));
    function visit(node) {
        if (ts.isCallExpression(node) && byStart.has(node.getStart(source))) {
            const site = byStart.get(node.getStart(source));
            assert.equal(node.getText(source), site.call);
            const where = JSON.stringify(`${file}:${site.line}:${site.column}`);
            const argument = node.arguments[0];
            const local = '__adamicIdentityArgument';
            const call = before.slice(node.getStart(source), argument.getStart(source)) +
                local + before.slice(argument.end, node.end);
            const observer = '(globalThis as any).__adamicIdentityResult as <R>(site: string, argument: unknown, result: R) => R';
            const text = `(() => { const ${local} = ${argument.getText(source)}; ` +
                `(globalThis as any).__adamicIdentityBegin(${where}); ` +
                `return (${observer})(${where}, ${local}, ${call}); })()`;
            edits.push({ start: node.getStart(source), end: node.end, text });
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(edits.length, sites.length, file);
    let text = before;
    for (const edit of edits.sort((a, b) => b.start - a.start)) {
        text = text.slice(0, edit.start) + edit.text + text.slice(edit.end);
    }
    fs.writeFileSync(location, text);
}
