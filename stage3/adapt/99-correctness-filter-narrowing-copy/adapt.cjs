'use strict';

const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const pins = require('./pins.json');

const helpers = ['filterNarrowed', 'filterNarrowedOptional'];
const hash = text => crypto.createHash('sha256').update(text).digest('hex');
const parse = (file, text) => ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);

function ownerPath(node, source) {
    const names = [];
    for (let owner = node; owner; owner = owner.parent) {
        if (ts.isFunctionLike(owner) && owner.name) names.unshift(owner.name.getText(source));
    }
    return names;
}

function locate(source, pin) {
    if (pin.kind === 'filter') {
        const group = source.statements.filter(node => ts.isFunctionDeclaration(node) && node.name?.text === 'filter');
        const copies = source.statements.filter(node => ts.isFunctionDeclaration(node) && helpers.includes(node.name?.text));
        assert((group.length === 9 && copies.length === 0) || (group.length === 7 && copies.length === 2),
            'unexpected filter declarations');
        const first = group[0];
        return { start: first.jsDoc[0].getStart(source), end: (copies.at(-1) || group.at(-1)).end };
    }

    const matches = [];
    function visit(node) {
        if (pin.kind === 'import' && ts.isImportDeclaration(node) && node.moduleSpecifier.text === pin.module &&
            node.importClause?.namedBindings && ts.isNamedImports(node.importClause.namedBindings) &&
            node.importClause.namedBindings.elements.some(element => pin.bindings.includes(element.name.text))) {
            matches.push(node);
        }
        if (pin.kind === 'function' && ts.isFunctionLike(node) && node.body && node.name &&
            JSON.stringify(ownerPath(node, source)) === JSON.stringify(pin.path)) {
            matches.push(node);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(matches.length, 1, `${source.fileName}: missing or duplicate ${pin.path?.join('.') || pin.module}`);
    return { start: matches[0].getStart(source), end: matches[0].end };
}

function plan(file, text, filePins) {
    const source = parse(file, text);
    assert.equal(source.parseDiagnostics.length, 0, file);
    const edits = [];
    const states = [];
    for (const pin of filePins) {
        const { start, end } = locate(source, pin);
        const owner = text.slice(start, end);
        const digest = hash(owner);
        const adapted = digest === pin.after;
        assert(adapted || digest === pin.before, `${file}: drift in ${pin.path?.join('.') || pin.module || 'filter'}`);
        states.push(adapted);
        if (adapted) continue;
        let updated = owner;
        for (const { from, to, count } of pin.replacements) {
            assert.equal(updated.split(from).length - 1, count, `${file}: unexpected count for ${from}`);
            updated = updated.replaceAll(from, to);
        }
        assert.equal(hash(updated), pin.after, `${file}: changed owner output`);
        edits.push({ start, end, updated });
    }
    let output = text;
    let boundary = text.length;
    for (const { start, end, updated } of edits.sort((a, b) => b.start - a.start)) {
        assert(end <= boundary, `${file}: overlapping owners`);
        boundary = start;
        output = output.slice(0, start) + updated + output.slice(end);
    }
    assert.equal(parse(file, output).parseDiagnostics.length, 0, file);
    return { output, states, edits: edits.length };
}

function adapt(tree) {
    assert.equal(ts.version, '6.0.3');
    const files = [...new Set(pins.map(pin => pin.file))];
    const plans = files.map(file => {
        const location = path.join(tree, file);
        const raw = fs.readFileSync(location, 'utf8');
        const result = plan(file, raw.replace(/\r\n/g, '\n'), pins.filter(pin => pin.file === file));
        const output = raw.includes('\r\n') ? result.output.replaceAll('\n', '\r\n') : result.output;
        return { location, raw, ...result, output };
    });
    assert.equal(new Set(plans.flatMap(result => result.states)).size, 1, 'partly adapted filter narrowing');
    for (const result of plans) {
        assert.equal(fs.readFileSync(result.location, 'utf8'), result.raw, 'source changed during planning');
    }
    for (const result of plans) {
        if (result.edits) fs.writeFileSync(result.location, result.output);
    }
    return { files: plans.filter(result => result.edits).length, javascriptChanging: true };
}

module.exports = { adapt, locate, plan };
if (require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
