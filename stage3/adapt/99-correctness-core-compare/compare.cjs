'use strict';
const fs = require('node:fs'),
    path = require('node:path'),
    ts = require('/workspace/adamic/stage3/api/node_modules/typescript'),
    assert = require('node:assert/strict'),
    crypto = require('node:crypto'),
    cp = require('node:child_process');
const [before, after, raw] = process.argv.slice(2),
    pin = require('/workspace/adamic/stage3/adapt/99-correctness-core-compare/owners.json')[0],
    hash = (s) => crypto.createHash('sha256').update(s).digest('hex');
function inventory(root) {
    return fs
        .readdirSync(root, { recursive: true })
        .filter((p) => fs.statSync(path.join(root, p)).isFile())
        .sort();
}
const names = inventory(before + '/src');
assert.deepEqual(names, inventory(after + '/src'));
const changed = [];
for(const name of names) {
    const a = fs.readFileSync(before + '/src/' + name),
        b = fs.readFileSync(after + '/src/' + name);
    if(!a.equals(b)) changed.push(name);
}
assert.deepEqual(changed, ['compiler/core.ts']);
const old = fs.readFileSync(before + '/src/compiler/core.ts', 'utf8'),
    now = fs.readFileSync(after + '/src/compiler/core.ts', 'utf8'),
    norm = (s) => s.replaceAll('\r\n', '\n');
assert.equal(norm(old).replace(pin.before, pin.after), norm(now));
const newline = old.includes('\r\n') ? '\r\n' : '\n';
assert.equal(
    old.replace(pin.before.replaceAll('\n', newline), pin.after.replaceAll('\n', newline)),
    now,
    'source differs outside exact owner bytes',
);
function owner(text, file) {
    const sf = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS),
        found = [];
    function visit(n) {
        if(ts.isFunctionDeclaration(n) && n.name?.text === 'compareComparableValues') found.push(n);
        ts.forEachChild(n, visit);
    }
    visit(sf);
    if(!found.length) return null;
    assert.equal(found.length, 1, file);
    return { start: found[0].getStart(sf), end: found[0].end };
}
function onlyInitializer(a, b, file) {
    const x = owner(a, file),
        y = owner(b, file);
    assert(x && y, file);
    assert.equal(
        a.slice(0, x.start) + b.slice(y.start, y.end) + a.slice(x.end),
        b,
        file + ' differs outside compareComparableValues',
    );
    return { onlyCompareComparableValues: true };
}
const core = [false, true].map((removeComments) => {
    const emit = (s) =>
            ts.transpileModule(s, {
                compilerOptions: { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.ESNext, removeComments },
            }).outputText,
        a = emit(old),
        b = emit(now);
    const scoped = onlyInitializer(a, b, 'core.js');
    fs.writeFileSync(raw + '/core-' + removeComments + '-before.js', a);
    fs.writeFileSync(raw + '/core-' + removeComments + '-after.js', b);
    return { removeComments, ...scoped, before: hash(a), after: hash(b) };
});
const decls = ['typescript.d.ts', 'tsserverlibrary.d.ts'].map((name) => {
    const a = fs.readFileSync(before + '/built/local/' + name),
        b = fs.readFileSync(after + '/built/local/' + name);
    assert(a.equals(b), name);
    return { name, identical: true, sha256: hash(a), bytes: a.length };
});
const compilerNames = [
    '_tsc.js',
    '_tsserver.js',
    '_typingsInstaller.js',
    'tsc.js',
    'tsserver.js',
    'tsserverlibrary.js',
    'typescript.js',
    'typingsInstaller.js',
    'watchGuard.js',
];
const emitted = compilerNames.map((name) => {
    const a = fs.readFileSync(before + '/built/local/' + name, 'utf8'),
        b = fs.readFileSync(after + '/built/local/' + name, 'utf8'),
        identical = a === b;
    return { name, identical, ...(!identical ? onlyInitializer(a, b, name) : {}), before: hash(a), after: hash(b) };
});
const diffChildren = [];
for(const [tag, a, b] of [
    ['source', before + '/src/compiler/core.ts', after + '/src/compiler/core.ts'],
    ...compilerNames.map((n) => [n, before + '/built/local/' + n, after + '/built/local/' + n]),
]) {
    const diff = cp.spawnSync('diff', ['-u', a, b], { encoding: 'utf8' });
    diffChildren.push({ label: tag, childExitCode: diff.status, signal: diff.signal, spawnError: diff.error?.message });
    fs.writeFileSync(raw + '/diff-child-exits.json', JSON.stringify(diffChildren, null, 2) + '\n');
    if(![0, 1].includes(diff.status)) {
        console.error('diff childExitCode=' + diff.status + ' signal=' + diff.signal);
        process.exit(diff.status === null ? 1 : diff.status);
    }
    fs.writeFileSync(raw + '/' + tag.replaceAll('/', '_') + '.diff', diff.stdout);
}
console.log(
    JSON.stringify(
        {
            sourceFiles: names.length,
            changed,
            onlyPinnedOwnerChanged: true,
            coreJavascript: core,
            declarations: decls,
            emittedJavascriptFiles: emitted.length,
            emitted,
            diffChildren,
        },
        null,
        2,
    ),
);
