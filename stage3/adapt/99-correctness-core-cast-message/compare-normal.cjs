'use strict';
const fs = require('fs'),
    path = require('path'),
    assert = require('assert/strict'),
    crypto = require('crypto'),
    cp = require('child_process'),
    ts = require('/workspace/adamic/stage3/api/node_modules/typescript');
const s = '/workspace/scratch/core-finish',
    mode = process.argv[2],
    before = s + '/' + (mode === 'head1' ? 'baseline' : 'head1'),
    after = s + '/' + mode,
    hash = (b) => crypto.createHash('sha256').update(b).digest('hex');
function files(dir) {
    return fs
        .readdirSync(dir, { withFileTypes: true })
        .flatMap((e) => (e.isDirectory() ? files(path.join(dir, e.name)) : [path.join(dir, e.name)]));
}
const oldSources = files(before + '/src'),
    newSources = files(after + '/src');
assert.deepEqual(
    oldSources.map((f) => path.relative(before, f)),
    newSources.map((f) => path.relative(after, f)),
);
const sourceDifferences = oldSources
    .filter((f) => !fs.readFileSync(f).equals(fs.readFileSync(after + '/' + path.relative(before, f))))
    .map((f) => path.relative(before, f));
assert.deepEqual(
    sourceDifferences.sort(),
    (mode === 'head1'
        ? ['src/compiler/core.ts']
        : ['src/compiler/debug.ts', 'src/deprecatedCompat/deprecate.ts']
    ).sort(),
);
if(mode === 'head1') {
    const pins = require('/workspace/adamic/stage3/adapt/99-correctness-core-cast-message/owners.json');
    assert.equal(
        fs.readFileSync(after + '/src/compiler/core.ts', 'utf8'),
        fs.readFileSync(before + '/src/compiler/core.ts', 'utf8').replace(pins.removedPhrase, ''),
    );
    assert(
        fs.readFileSync(before + '/src/compiler/debug.ts').equals(fs.readFileSync(after + '/src/compiler/debug.ts')),
    );
}
const aFiles = files(before + '/built/local')
        .filter((f) => f.endsWith('.js'))
        .map((f) => path.relative(before + '/built/local', f))
        .sort(),
    bFiles = files(after + '/built/local')
        .filter((f) => f.endsWith('.js'))
        .map((f) => path.relative(after + '/built/local', f))
        .sort();
assert.deepEqual(aFiles, bFiles);
function scan(text) {
    const source = ts.createSourceFile('tokens.js', text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
    assert.equal(source.parseDiagnostics.length, 0, 'JavaScript token proof parse error');
    const tokens = [];
    function visit(node) {
        const children = node.getChildren(source);
        if(children.length) {
            for(const child of children) visit(child);
        }
        else if(
            node.kind >= ts.SyntaxKind.FirstToken &&
            node.kind <= ts.SyntaxKind.LastToken &&
            node.kind !== ts.SyntaxKind.EndOfFileToken
        )
            tokens.push([node.kind, node.getText(source)]);
    }
    visit(source);
    return tokens;
}
function strip(text, which) {
    const source = ts.createSourceFile('bundle.js', text, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
    let funcs = [],
        assignments = [],
        calls = [];
    function visit(n) {
        if(ts.isFunctionDeclaration(n) && n.name?.text === 'getFunctionName') funcs.push(n);
        if(
            ts.isExpressionStatement(n) &&
            ts.isBinaryExpression(n.expression) &&
            ts.isPropertyAccessExpression(n.expression.left) &&
            n.expression.left.name.text === 'getFunctionName'
        )
            assignments.push(n);
        if(
            ts.isCallExpression(n) &&
            ts.isPropertyAccessExpression(n.expression) &&
            n.expression.name.text === 'getFunctionName'
        )
            calls.push(n);
        ts.forEachChild(n, visit);
    }
    visit(source);
    assert(funcs.length <= 1);
    if(which === 'before') assert.equal(funcs.length, 1);
    if(which === 'after') assert.equal(assignments.length, 0);
    const edits = [...funcs, ...assignments].map((n) => ({ start: n.getStart(source), end: n.end, text: '' }));
    for(const call of calls) {
        assert.equal(which, 'before');
        assert.equal(call.arguments[0]?.getText(source), 'func');
        edits.push({ start: call.getStart(source), end: call.end, text: 'getFunctionName(func)' });
    }
    let remaining = text;
    for(const e of edits.sort((a, b) => b.start - a.start))
        remaining = remaining.slice(0, e.start) + e.text + remaining.slice(e.end);
    return {
        remaining,
        functions: funcs.map((n) => scan(n.body.getText(source))),
        functionCount: funcs.length,
        exportAssignments: assignments.length,
        compatCalls: calls.length,
    };
}
const rows = [];
const patch = s + '/raw/' + mode + '-all-emitted-javascript-hunks.patch';
fs.writeFileSync(patch, '');
for(const name of aFiles) {
    const a = fs.readFileSync(before + '/built/local/' + name),
        b = fs.readFileSync(after + '/built/local/' + name);
    const row = { file: name, beforeSha256: hash(a), afterSha256: hash(b), changed: !a.equals(b) };
    if(row.changed) {
        if(mode === 'head1') {
            const phrase = " '${Debug.getFunctionName(test)}'";
            assert.equal(a.toString().split(phrase).length - 1, 1, name);
            assert.equal(a.toString().replace(phrase, ''), b.toString(), name);
            row.onlyCastMessagePhrase = true;
        }
        else {
            assert(['_tsc.js', 'typescript.js', 'run.js'].includes(name));
            const old = strip(a.toString(), 'before'),
                next = strip(b.toString(), 'after');
            assert.deepEqual(scan(old.remaining), scan(next.remaining), name + ': unreviewed emitted tokens');
            assert.equal(old.exportAssignments, 1);
            if(name === '_tsc.js') {
                assert.equal(next.functionCount, 0);
                assert.equal(old.compatCalls, 0);
            }
            else {
                assert.equal(next.functionCount, 1);
                assert.deepEqual(old.functions, next.functions, name + ': moved function body tokens differ');
                assert.equal(old.compatCalls, 1);
            }
            Object.assign(row, {
                oldFunctionCopies: old.functionCount,
                newFunctionCopies: next.functionCount,
                namespaceAssignmentsRemoved: old.exportAssignments,
                compatCallsRewired: old.compatCalls,
                onlyMoveWiringOrWhitespace: true,
            });
        }
        const diff = cp.spawnSync(
            'diff',
            [
                '-u',
                '--label',
                'before/' + name,
                '--label',
                'after/' + name,
                before + '/built/local/' + name,
                after + '/built/local/' + name,
            ],
            { encoding: 'utf8' },
        );
        assert.equal(diff.status, 1);
        fs.appendFileSync(patch, diff.stdout);
    }
    rows.push(row);
}
assert.deepEqual(
    rows
        .filter((r) => r.changed)
        .map((r) => r.file)
        .sort(),
    ['_tsc.js', 'run.js', 'typescript.js'],
);
const declarations = [];
for(const name of ['typescript.d.ts', 'tsserverlibrary.d.ts']) {
    const a = fs.readFileSync(before + '/built/local/' + name),
        b = fs.readFileSync(after + '/built/local/' + name);
    assert(a.equals(b), name + ' differs');
    declarations.push({ file: name, sha256: hash(a), bytes: a.length, byteIdentical: true });
}
fs.writeFileSync(
    s + '/raw/' + mode + '-normal-comparison.json',
    JSON.stringify(
        { passed: true, sourceDifferences, allJavaScript: rows, publicDeclarations: declarations },
        null,
        2,
    ) + '\n',
);
console.log(mode, 'only approved source/JavaScript edits; both public declarations identical');
