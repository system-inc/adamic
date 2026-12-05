'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const [pin] = require('./owners.json');

function locate(text) {
    assert.equal(ts.version, '6.0.3');
    assert(!/\r(?!\n)/.test(text), `${pin.file}: bare CR`);
    assert(!(text.includes('\r\n') && /(?<!\r)\n/.test(text)), `${pin.file}: mixed line endings`);
    const source = ts.createSourceFile(pin.file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${pin.file}: parse diagnostics`);

    const found = [];
    function visit(node) {
        if(ts.SyntaxKind[node.kind] === pin.kind && node.name?.text === pin.owner && !node.body) {
            const second = node.parameters[1]?.type;
            if(second && ts.isLiteralTypeNode(second) && second.literal.kind === ts.SyntaxKind.TrueKeyword) {
                found.push(node);
            }
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(found.length, 1, `${pin.file}: missing or duplicate literal-true overload`);

    const [overload] = found;
    const index = source.statements.indexOf(overload);
    const previous = source.statements[index - 1];
    const booleanOverload = source.statements[index + 1];
    const implementation = source.statements[index + 2];
    const isBooleanDeclaration = (node) =>
        node &&
        ts.isFunctionDeclaration(node) &&
        node.name?.text === pin.owner &&
        node.parameters[1]?.type?.kind === ts.SyntaxKind.BooleanKeyword;
    assert(
        index > 0 &&
            previous &&
            ts.isFunctionDeclaration(previous) &&
            previous.name?.text === pin.preceding &&
            isBooleanDeclaration(booleanOverload) &&
            !booleanOverload.body &&
            isBooleanDeclaration(implementation) &&
            implementation.body,
        `${pin.file}: moved literal-true overload`,
    );
    for(const node of [overload, booleanOverload, implementation]) {
        assert(
            ts.getJSDocTags(node).some((tag) => tag.tagName.text === 'internal'),
            `${pin.file}: expected @internal on ${pin.owner}`,
        );
    }
    return { start: overload.getStart(source), end: overload.end };
}

function adapt(tree) {
    const file = path.join(tree, pin.file);
    const text = fs.readFileSync(file, 'utf8');
    const { start, end } = locate(text);
    const current = text.slice(start, end);
    assert(current === pin.before || current === pin.after, `${pin.file}: drift or half-applied overload`);
    const writes = Number(current === pin.before);
    if(writes) {
        assert.equal(fs.readFileSync(file, 'utf8'), text, `${pin.file}: source changed while planning`);
        fs.writeFileSync(file, text.slice(0, start) + pin.after + text.slice(end));
    }
    return { files: writes, writes, owners: writes, javascriptChanging: false };
}

module.exports = { adapt };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
