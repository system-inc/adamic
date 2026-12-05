'use strict';
const fs = require('node:fs'),
    path = require('node:path'),
    os = require('node:os'),
    assert = require('node:assert/strict'),
    cp = require('node:child_process'),
    ts = require('/workspace/adamic/stage3/api/node_modules/typescript');
const { plan } = require('./adapt.cjs'),
    pin = require('./owners.json')[0],
    original = fs.readFileSync(process.argv[2] + '/src/compiler/core.ts', 'utf8'),
    rows = [];
function test(name, f) {
    f();
    rows.push(name);
}
const norm = (s) => s.replaceAll('\r\n', '\n');
function owner(text) {
    const source = ts.createSourceFile('core.ts', text, ts.ScriptTarget.Latest, true),
        node = source.statements.find(
            (n) =>
                (ts.isFunctionDeclaration(n) && n.name?.text === 'elementAt') ||
                (ts.isVariableStatement(n) &&
                    n.declarationList.declarations.some((d) => d.name.getText(source) === 'elementAt')),
        );
    assert(node);
    return { source, node };
}
function body(text) {
    const { source, node } = owner(text);
    if(ts.isFunctionDeclaration(node)) return node.body.getText(source);
    const init = node.declarationList.declarations[0].initializer;
    return (ts.isConditionalExpression(init) ? init.whenFalse : init).body.getText(source);
}
for(const newline of ['\n', '\r\n'])
    for(const state of ['before', 'previous', 'after'])
        test('owner ' + state + ' and replay ' + JSON.stringify(newline), () => {
            const text = norm(original).replace(pin.before, pin[state]).replaceAll('\n', newline),
                result = plan(text, ts);
            assert.equal(result.edits, state === 'after' ? 0 : 1);
            assert.equal(norm(result.text), norm(original).replace(pin.before, pin.after));
            assert.equal(result.text.replaceAll('\r\n', '\n').includes('\r'), false);
            const a = owner(text),
                b = owner(result.text);
            assert.deepEqual(
                (a.node.jsDoc || []).map((n) => n.getText(a.source)),
                (b.node.jsDoc || []).map((n) => n.getText(b.source)),
            );
            assert.deepEqual(plan(result.text, ts), { text: result.text, edits: 0 });
        });
const refusals = [
    ['missing', ''],
    ['duplicate', pin.before + '\n' + pin.after],
    ['nested const', 'function nested(){' + pin.previous.replace('export ', '') + '}'],
    ['nested declaration', 'function nested(){' + pin.after.replace('export ', '') + '}'],
    ['half feature', pin.before.replace('!!(Array.prototype as any).at', '!!Array.prototype.at')],
    ['half call', pin.before.replace('(array as any)?.at(offset)', 'array?.at(offset)')],
    ['changed original body', pin.before.replace('return undefined;', 'return null;')],
    ['changed previous body', pin.previous.replace('return undefined;', 'return null;')],
    ['changed declaration body', pin.after.replace('return undefined;', 'return null;')],
    ['let owner', pin.previous.replace('export const', 'export let')],
    ['unexported declaration', pin.after.replace('export ', '')],
    ['async declaration', pin.after.replace('export function', 'export async function')],
    ['changed generic', pin.after.replace('<T>', '<U>')],
    ['half declaration', pin.after.replace(': T | undefined', ': T')],
];
for(const [name, replacement] of refusals)
    test(name + ' refuses', () => assert.throws(() => plan(norm(original).replace(pin.before, replacement), ts)));
test('foreign owner survives', () => {
    const text = norm(original).replace('export function getOwnValues', '/* foreign */ export function getOwnValues');
    assert.equal(plan(text, ts).text, text.replace(pin.before, pin.after));
});
test('fallback body byte-identical', () => {
    assert.equal(body(pin.before), body(pin.previous));
    assert.equal(body(pin.previous), body(pin.after));
});
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'elementat-function-contract-')),
    file = path.join(dir, 'src/compiler/core.ts');
fs.mkdirSync(path.dirname(file), { recursive: true });
const env = { ...process.env, NODE_PATH: '/workspace/adamic/stage3/api/node_modules' };
try {
    for(const [name, replacement] of refusals)
        test(name + ' CLI refuses without write', () => {
            const text = norm(original).replace(pin.before, replacement);
            fs.writeFileSync(file, text);
            const bytes = fs.readFileSync(file),
                stamp = fs.statSync(file).mtimeMs,
                r = cp.spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), dir], { env, encoding: 'utf8' });
            assert.equal(r.status, 1, r.stderr);
            assert(bytes.equals(fs.readFileSync(file)));
            assert.equal(fs.statSync(file).mtimeMs, stamp);
        });
    for(const state of ['before', 'previous', 'after'])
        test(state + ' CLI apply and zero-write replay', () => {
            fs.writeFileSync(file, norm(original).replace(pin.before, pin[state]));
            let r = cp.spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), dir], { env, encoding: 'utf8' });
            assert.equal(r.status, 0, r.stderr);
            assert.deepEqual(JSON.parse(r.stdout), {
                files: state === 'after' ? 0 : 1,
                edits: state === 'after' ? 0 : 1,
                javascriptChanging: true,
            });
            const bytes = fs.readFileSync(file),
                stamp = fs.statSync(file).mtimeMs;
            r = cp.spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), dir], { env, encoding: 'utf8' });
            assert.equal(r.status, 0, r.stderr);
            assert.deepEqual(JSON.parse(r.stdout), { files: 0, edits: 0, javascriptChanging: true });
            assert(bytes.equals(fs.readFileSync(file)));
            assert.equal(fs.statSync(file).mtimeMs, stamp);
        });
}
finally {
    fs.rmSync(dir, { recursive: true, force: true });
}
console.log(JSON.stringify({ passed: rows.length, checks: rows }, null, 2));
