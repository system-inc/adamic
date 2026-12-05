'use strict';
const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const [pin] = require('./owners.json');

const digest = (text) => createHash('sha256').update(text).digest('hex');

function locate(text) {
    assert.equal(ts.version, '6.0.3');
    assert(!/\r(?!\n)/.test(text), `${pin.file}: bare CR`);
    assert(!(text.includes('\r\n') && /(?<!\r)\n/.test(text)), `${pin.file}: mixed line endings`);
    const source = ts.createSourceFile(pin.file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${pin.file}: parse diagnostics`);
    const found = [];
    function visit(node) {
        if(ts.SyntaxKind[node.kind] === pin.kind && node.name?.text === pin.owner) found.push(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(found.length, 1, `${pin.file}:${pin.owner}: missing or duplicate owner`);
    const owner = found[0];
    return { source, owner, start: owner.getStart(source), end: owner.end };
}

// The owner's text from a whole file, for the witness: the function declaration alone.
function owner(text) {
    const { start, end } = locate(text);
    return text.slice(start, end);
}

// Adamic's ruling on #db79g62, Nov 30: convertToTSConfig's implied options are copied into a fresh local, a const bound
// to a plain `{}` annotated `CompilerOptions`, which config then holds. The first assign copies the literal's own keys
// in their order, the undefined-valued ones included, and the second the implied options, so config.compilerOptions
// ends with the keys, order and values stock writes into the literal. Neither call takes a type argument: the second
// infers `object` from `optionMapToObject`'s return, as stock's call does, where an explicit `<CompilerOptions>` fails
// stock's check (J-agwyf0b). Performance's J-20sd0xw found reach can't follow the literal's spread when the literal is
// itself the target, so the literal stays in config and is only a source.
const original =
    'assign(config.compilerOptions, optionMapToObject(serializeCompilerOptions(impliedCompilerOptions, pathOptions)));';
const adapted = [
    'const compilerOptions: CompilerOptions = {};',
    'assign(compilerOptions, config.compilerOptions);',
    'assign(compilerOptions, optionMapToObject(serializeCompilerOptions(impliedCompilerOptions, pathOptions)));',
    'config.compilerOptions = compilerOptions;',
].join('\r\n    ');

function adapt(tree) {
    assert.equal(digest(pin.before), pin.ownerBeforeSha256, 'before pin corrupt');
    assert.equal(digest(pin.after), pin.ownerAfterSha256, 'after pin corrupt');
    assert.equal(pin.before.split(original).length, 2, 'original statement count');
    assert.equal(pin.after.split(adapted).length, 2, 'adapted statement count');
    assert(!pin.before.includes(adapted) && !pin.after.includes(original), 'mixed statements in pin');
    assert(pin.before.replace(original, adapted) === pin.after, 'expected one statement change');
    const file = path.join(tree, pin.file);
    const raw = fs.readFileSync(file, 'utf8');
    const { start, end } = locate(raw);
    const current = raw.slice(start, end);
    assert(current === pin.before || current === pin.after, `${pin.file}:${pin.owner}: drift or half-adapted owner`);
    const result = current === pin.after ? raw : raw.slice(0, start) + pin.after + raw.slice(end);
    assert.equal(fs.readFileSync(file, 'utf8'), raw, 'source changed while planning');
    const writes = Number(result !== raw);
    if(writes) fs.writeFileSync(file, result);
    return { files: writes, writes, owners: writes, javascriptChanging: true };
}

module.exports = { adapt, owner, original, adapted };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
