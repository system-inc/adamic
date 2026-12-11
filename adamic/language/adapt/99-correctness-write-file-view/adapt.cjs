'use strict';
const fs = require('node:fs'),
    path = require('node:path'),
    crypto = require('node:crypto'),
    assert = require('node:assert/strict'),
    ts = require('typescript');
const owners = require('./owners.json');
const digest = (s) => crypto.createHash('sha256').update(s).digest('hex');
const oldRead = '    const originalWriteFile = sys.writeFile;';
const newRead =
    '    const writeFileView: { readonly writeFile: System["writeFile"]; } = sys;\n    const originalWriteFile = writeFileView.writeFile;';
function parse(file, text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'parse error');
    return source;
}
function parts(text) {
    const source = parse('sys.ts', text),
        found = [];
    function visit(n) {
        if(ts.isFunctionDeclaration(n) && n.name?.text === 'patchWriteFileEnsuringDirectory') found.push(n);
        ts.forEachChild(n, visit);
    }
    visit(source);
    assert(found.length <= 1, 'duplicate owner');
    if(found.length) assert(found[0].parent === source, 'moved owner');
    const anchors = source.statements.filter((n) => ts.isTypeAliasDeclaration(n) && n.name.text === 'BufferEncoding');
    assert.equal(anchors.length, 1, 'BufferEncoding anchor');
    return { source, node: found[0], anchor: anchors[0] };
}
function validatePins() {
    const p = owners[0];
    assert.equal(owners.length, 1);
    assert.equal(p.file, 'sys.ts');
    assert.equal(p.owner, 'patchWriteFileEnsuringDirectory');
    assert.equal(digest(p.before), p.ownerBeforeSha256);
    assert.equal(digest(p.captured), p.ownerCapturedSha256);
    assert.equal(p.captured, p.before.replace(oldRead, newRead));
    assert.equal(p.after, '');
    assert.equal(p.ownerAfterSha256, digest(''));
    return p;
}
function locate(text) {
    const p = validatePins(),
        x = parts(text);
    assert.equal(x.anchor.getText(x.source), p.anchor, 'anchor drift');
    if(!x.node) {
        assert(!text.includes(p.doc), 'orphaned owner doc');
        return { ...x, adapted: true };
    }
    const spelling = x.node.getText(x.source);
    assert([p.before, p.captured].includes(spelling), 'changed or half-adapted owner');
    assert.equal(x.node.jsDoc?.length, 1, 'owner doc count');
    assert.equal(x.node.jsDoc[0].getText(x.source), p.doc, 'owner doc drift');
    assert.equal(text.slice(x.node.end, x.node.end + 2), '\n\n', 'owner boundary');
    return {
        ...x,
        adapted: false,
        captured: spelling === p.captured,
        start: x.node.jsDoc[0].getStart(x.source),
        end: x.node.end + 2,
    };
}
function removeText(text) {
    const x = locate(text);
    return x.adapted ? text : text.slice(0, x.start) + text.slice(x.end);
}
function restoreText(text) {
    const p = validatePins(),
        x = locate(text);
    if(!x.adapted) {
        assert(x.captured, 'mutant restores only the landed readonly capture');
        return text;
    }
    const at = x.anchor.getStart(x.source);
    return text.slice(0, at) + p.doc + '\n' + p.captured + '\n\n' + text.slice(at);
}
function rewrite(tree, restoring = false) {
    const name = path.join(tree, 'src/compiler/sys.ts'),
        raw = fs.readFileSync(name, 'utf8');
    assert(!/\r(?!\n)/.test(raw));
    const crlf = raw.includes('\r\n');
    assert(!crlf || !raw.replace(/\r\n/g, '').includes('\n'), 'mixed endings');
    const text = raw.replace(/\r\n/g, '\n'),
        wanted = (restoring ? restoreText : removeText)(text);
    parse('sys.ts', wanted);
    let after = crlf ? wanted.replace(/\n/g, '\r\n') : wanted;
    assert.equal(fs.readFileSync(name, 'utf8'), raw, 'concurrent edit');
    if(after !== raw) fs.writeFileSync(name, after);
    return {
        files: after === raw ? 0 : 1,
        edits: after === raw ? 0 : 1,
        javascriptChanging: after !== raw,
        restoresOnlyConstructAmendment: restoring,
    };
}
function regenerate(tree) {
    assert.equal(ts.version, '6.0.3');
    const text = fs.readFileSync(path.join(tree, 'src/compiler/sys.ts'), 'utf8').replace(/\r\n/g, '\n'),
        x = parts(text);
    assert(x.node && x.node.jsDoc?.length === 1);
    const before = x.node.getText(x.source);
    assert.equal(before.split(oldRead).length, 2, 'original capture');
    const captured = before.replace(oldRead, newRead);
    const p = {
        file: 'sys.ts',
        owner: 'patchWriteFileEnsuringDirectory',
        beforeDeclarations: 1,
        afterDeclarations: 0,
        before,
        captured,
        after: '',
        doc: x.node.jsDoc[0].getText(x.source),
        anchor: x.anchor.getText(x.source),
        ownerBeforeSha256: digest(before),
        ownerCapturedSha256: digest(captured),
        ownerAfterSha256: digest(''),
    };
    fs.writeFileSync(path.join(__dirname, 'owners.json'), JSON.stringify([p], null, 2) + '\n');
    return { pinsRegenerated: true, sourceWrites: 0 };
}
const adapt = (tree) => rewrite(tree);
const transpile = (text, removeComments = false) =>
    ts.transpileModule(text, {
        compilerOptions: { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.ESNext, removeComments },
    }).outputText;
module.exports = { adapt, rewrite, owners, parse, locate, removeText, restoreText, digest, transpile };
if(require.main === module) {
    if(process.argv[2] === '--pin') {
        assert.equal(process.argv.length, 4);
        console.log(JSON.stringify(regenerate(path.resolve(process.argv[3]))));
    }
    else {
        assert.equal(process.argv.length, 3);
        console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
    }
}
