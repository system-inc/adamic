'use strict';
const fs = require('fs'),
    path = require('path'),
    assert = require('assert/strict'),
    crypto = require('crypto'),
    cp = require('child_process'),
    ts = require('/workspace/adamic/stage3/api/node_modules/typescript');
const s = '/workspace/scratch/core-finish',
    repo = '/workspace/adamic',
    hash = (b) => crypto.createHash('sha256').update(b).digest('hex');
function fn(file) {
    const text = fs.readFileSync(file, 'utf8'),
        source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    let found = [];
    function visit(n) {
        if(ts.isFunctionDeclaration(n) && n.name?.text === 'getFunctionName') found.push(n);
        ts.forEachChild(n, visit);
    }
    visit(source);
    assert.equal(found.length, 1);
    return { node: found[0], text: found[0].getText(source), body: found[0].body.getText(source) };
}
const before = fn(s + '/head1/src/compiler/debug.ts'),
    after = fn(s + '/head2/src/deprecatedCompat/deprecate.ts');
assert.equal(before.body, after.body);
assert.equal(before.text.replace(/^export /, ''), after.text);
assert.equal(after.node.modifiers?.length || 0, 0);
const road = require(repo + '/stage3/adapt/99-correctness-core-debug-messages/pins.json').guards.find(
    (g) => g.owner === 'getFunctionName',
);
assert.equal(hash(Buffer.from(after.body)), road.bodySha256);
const builds = [];
for(const side of ['baseline', 'head1', 'head2']) {
    const meta = JSON.parse(fs.readFileSync(s + '/raw/' + side + '-normal-build-result.json', 'utf8')),
        log = fs.readFileSync(s + '/raw/' + side + '-normal-build.log', 'utf8');
    assert.equal(meta.exit, 0);
    assert(!/\berror TS\d+\b/.test(log));
    const manifest = JSON.parse(fs.readFileSync(s + '/raw/' + side + '-source-manifest.json', 'utf8'));
    for(const [name, digest] of Object.entries(manifest))
        assert.equal(hash(fs.readFileSync(s + '/' + side + '/' + name)), digest, side + '/' + name);
    builds.push({
        side,
        exit: 0,
        diagnostics: 0,
        seconds: meta.seconds,
        sourceManifestFilesRechecked: Object.keys(manifest).length,
    });
}
for(const side of ['head1', 'head2']) {
    const comparison = JSON.parse(fs.readFileSync(s + '/raw/' + side + '-normal-comparison.json', 'utf8'));
    const old = side === 'head1' ? 'baseline' : 'head1';
    for(const row of comparison.allJavaScript) {
        assert.equal(hash(fs.readFileSync(s + '/' + old + '/built/local/' + row.file)), row.beforeSha256);
        assert.equal(hash(fs.readFileSync(s + '/' + side + '/built/local/' + row.file)), row.afterSha256);
    }
    for(const row of comparison.publicDeclarations)
        assert.equal(hash(fs.readFileSync(s + '/' + side + '/built/local/' + row.file)), row.sha256);
}
const functional = [];
for(const dir of [
    '30-indexed-reads',
    '41-explicit-any-remaining',
    '45-regex-captures',
    '99-correctness-core-debug-messages',
    '99-correctness-core-getfunctionname-move',
]) {
    const names = [
        'adapt.cjs',
        ...(dir === '99-correctness-core-getfunctionname-move'
            ? ['owners.json']
            : ['getfunctionname-home.cjs', 'getfunctionname-home.json']),
        ...(dir === '99-correctness-core-debug-messages' ? ['pins.json'] : []),
    ];
    for(const name of names) {
        const rel = 'stage3/adapt/' + dir + '/' + name,
            bytes = fs.readFileSync(repo + '/' + rel),
            saved = cp.execFileSync('git', ['show', '85547eed666509c5152f8acc615b36d089962acc:' + rel], { cwd: repo });
        assert(bytes.equals(saved), 'implementation changed after full apply: ' + rel);
        functional.push({ file: rel, sha256: hash(bytes) });
    }
}
const normal = require(s + '/head2/built/local/typescript.js'),
    bootstrap = require(s + '/head2/lib/typescript.js');
assert.notEqual(normal.Debug, bootstrap.Debug);
assert.equal(normal.Debug.getFunctionName, undefined);
assert.equal(typeof bootstrap.Debug.getFunctionName, 'function');
const result = {
    passed: true,
    sourceBodyByteIdentical: true,
    sourceBodyRawSha256: hash(Buffer.from(before.body)),
    sourceSignatureOnlyLosesExport: true,
    localFunctionNotExported: true,
    roadBGuardRawBodyHashMatches: true,
    builds,
    normalJavaScriptAndDeclarationsRechecked: true,
    implementationsUnchangedSinceApplyCheckpoint: functional,
    bootstrapHasIndependentDebugObject: true,
    bootstrapNotAReaderOfAdaptedHelper: true,
};
fs.writeFileSync(s + '/raw/final-validation.json', JSON.stringify(result, null, 2) + '\n');
console.log(
    'source body bytes, build diagnostics, all normal artifacts, implementation freeze and independent bootstrap scope verified',
);
