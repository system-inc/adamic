'use strict';
const fs = require('fs'),
    path = require('path'),
    assert = require('assert/strict'),
    crypto = require('crypto'),
    ts = require('/workspace/adamic/stage3/api/node_modules/typescript');
const s = '/workspace/scratch/core-finish',
    input = s + '/head2',
    output = s + '/measure-after';
assert(!fs.existsSync(output));
fs.mkdirSync(output);
for(const e of fs.readdirSync(input, { withFileTypes: true }))
    if(!['built', 'node_modules'].includes(e.name))
        fs.symlinkSync(path.join(input, e.name), path.join(output, e.name), e.isDirectory() ? 'dir' : 'file');
fs.mkdirSync(output + '/built/local', { recursive: true });
for(const e of fs.readdirSync(input + '/built', { withFileTypes: true }))
    if(e.name !== 'local')
        fs.symlinkSync(
            path.join(input, 'built', e.name),
            path.join(output, 'built', e.name),
            e.isDirectory() ? 'dir' : 'file',
        );
const pins = require('/workspace/adamic/stage3/adapt/99-correctness-core-getfunctionname-move/owners.json');
const js = ts.transpileModule(pins.local.after, {
    compilerOptions: { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.None },
}).outputText;
assert.equal(fs.readFileSync(s + '/candidate.js', 'utf8'), js, 'existing paired candidate must stay byte-identical');
const rows = [];
function patch(text, file) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
    let found = [],
        failures = [];
    function visit(n) {
        if(
            ts.isCallExpression(n) &&
            ts.isPropertyAccessExpression(n.expression) &&
            n.expression.name.text === 'fail' &&
            n.arguments[0]?.getText(source).includes('Invalid cast. The supplied value')
        )
            failures.push(n);
        if(
            ts.isFunctionDeclaration(n) &&
            n.name?.text === 'getFunctionName' &&
            n.body?.getText(source).includes('Function.prototype.toString.call(func)')
        )
            found.push(n);
        ts.forEachChild(n, visit);
    }
    visit(source);
    if(!found.length) return text;
    assert.equal(found.length, 1);
    assert.equal(failures.length, 1);
    const originalText = text;
    for(const call of failures.sort((a, b) => b.getStart(source) - a.getStart(source)))
        text =
            text.slice(0, call.getStart(source)) +
            '(globalThis.__castFailure(), ' +
            call.getText(source) +
            ')' +
            text.slice(call.end);
    const added = text.length - originalText.length;
    const node = found[0],
        offset = failures[0].getStart(source) < node.body.getStart(source) ? added : 0,
        interior = text.slice(node.body.getStart(source) + offset + 1, node.body.end + offset - 1);
    const replacement =
        '{ const __gfnResult = (() => {' +
        interior +
        '})(); globalThis.__gfnPair(func, __gfnResult, hasProperty, ' +
        JSON.stringify(path.relative(input, file)) +
        '); return __gfnResult; }';
    const after = text.slice(0, node.body.getStart(source) + offset) + replacement + text.slice(node.body.end + offset);
    rows.push({
        file: path.relative(input, file),
        beforeSha256: crypto.createHash('sha256').update(originalText).digest('hex'),
        afterSha256: crypto.createHash('sha256').update(after).digest('hex'),
    });
    return after;
}
function walk(from, to) {
    for(const e of fs.readdirSync(from, { withFileTypes: true })) {
        const a = path.join(from, e.name),
            b = path.join(to, e.name);
        if(e.isDirectory()) {
            fs.mkdirSync(b);
            walk(a, b);
        }
        else if(e.name.endsWith('.js')) {
            const text = fs.readFileSync(a, 'utf8');
            fs.writeFileSync(b, text.includes('getFunctionName') ? patch(text, a) : text);
        }
        else fs.symlinkSync(a, b);
    }
}
walk(input + '/built/local', output + '/built/local');
assert.equal(rows.length, 2);
fs.writeFileSync(
    s + '/raw/pair-after-instrumentation.json',
    JSON.stringify(
        {
            normalOutputUnchanged: true,
            privateJavaScriptEntrypointsCopied: true,
            twoObservedHelperDefinitions: true,
            rows,
            candidateBodySha256: pins.bodySha256,
        },
        null,
        2,
    ) + '\n',
);
console.log('two helper copies observed; all JS entrypoints copied privately');
