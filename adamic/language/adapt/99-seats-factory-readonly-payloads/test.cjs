'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs <tree produced by adamic/language/apply.sh>');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/' + path.basename(__dirname);
const adapter = path.join(__dirname, 'adapt.cjs');
const touched = ['builder', 'types'];
const compilerFile = (file) => `src/compiler/${file}.ts`;

function snapshot(side, file) {
    const text = execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${compilerFile(file)}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
    const source = ts.createSourceFile(compilerFile(file), text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file);
    return source;
}

const files = [...touched, 'checker', 'tsbuildPublic', 'parser', 'binder'];
const before = Object.fromEntries(files.map((file) => [file, snapshot('before', file)]));
const after = Object.fromEntries(files.map((file) => [file, snapshot('after', file)]));

function only(nodes, label) {
    assert.equal(nodes.length, 1, label);
    return nodes[0];
}

function find(root, predicate) {
    const found = [];
    function visit(node) {
        if(predicate(node)) found.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function named(root, kind, name) {
    return only(
        find(root, (node) => kind(node) && node.name?.text === name),
        name,
    );
}

function member(owner, name) {
    return only(
        owner.members.filter((node) => ts.isPropertySignature(node) && node.name.text === name),
        name,
    );
}

function buildInfoProperty(source, variant) {
    return member(named(source, ts.isInterfaceDeclaration, `Incremental${variant}EmitBuildInfo`), 'fileInfos');
}

function pragma(source) {
    return named(source, ts.isTypeAliasDeclaration, 'PragmaPseudoMap');
}

const pragmaBefore =
    'export type PragmaPseudoMap = { [K in keyof ConcretePragmaSpecs]: { arguments: PragmaArgumentType<K>; range: CommentRange; }; };';
const pragmaAfter =
    'export type PragmaPseudoMap = { [K in keyof ConcretePragmaSpecs]: { readonly arguments: PragmaArgumentType<K>; range: CommentRange; }; };';
const family49 = ['checker', 'getObjectTypeInstantiation', 'type'];
const family107 = ['tsbuildPublic', 'getUpToDateStatusWorker', 'incrementalBuildInfo'];
const family109 = ['parser', 'processPragmasIntoFields'];
const sites = [
    [49, ...family49, 'TypeReference', 'node'],
    [49, ...family49, 'InstantiationExpressionType', 'node'],
    [49, ...family49, 'DeferredTypeReference', 'target'],
    [49, ...family49, 'DeferredTypeReference', 'node'],
    [107, ...family107, 'IncrementalMultiFileEmitBuildInfo', 'affectedFilesPendingEmit'],
    [107, ...family107, 'IncrementalBundleEmitBuildInfo', 'pendingEmit'],
    [109, ...family109, 'entry', 'PragmaPseudoMap["amd-module"]', 'arguments'],
    [109, ...family109, 'entryOrList', 'PragmaPseudoMap["amd-module"]', 'arguments'],
    [
        228,
        'binder',
        'bindContainer',
        'node',
        'FunctionExpression | ArrowFunction | MethodDeclaration | GetAccessorDeclaration | SetAccessorDeclaration',
    ],
];

function castUse(source, owner, operand, target, property) {
    const fn = named(source, ts.isFunctionDeclaration, owner);
    const matches = find(
        fn,
        (node) =>
            ts.isAsExpression(node) &&
            node.expression.getText(source) === operand &&
            node.type.getText(source) === target,
    );
    const uses = matches.map((node) => (ts.isParenthesizedExpression(node.parent) ? node.parent.parent : node.parent));
    const use = only(
        uses.filter((node) =>
            property
                ? ts.isPropertyAccessExpression(node) && node.name.text === property
                : ts.isConditionalExpression(node),
        ),
        `${owner}: ${operand} as ${target} / ${property}`,
    );
    return use.getText(source);
}

function checkBuildInfo() {
    for(const variant of ['MultiFile', 'Bundle']) {
        const stock = `fileInfos: readonly Incremental${variant}EmitBuildInfoFileInfo[];`;
        assert.equal(buildInfoProperty(before.builder, variant).getText(before.builder), stock);
        assert.equal(buildInfoProperty(after.builder, variant).getText(after.builder), 'readonly ' + stock);
    }
}

function checkPragma() {
    assert.equal(pragma(before.types).getText(before.types), pragmaBefore);
    assert.equal(pragma(after.types).getText(after.types), pragmaAfter);
    const argumentsMember = member(pragma(after.types).type.type, 'arguments');
    assert.equal(argumentsMember.modifiers?.[0].kind, ts.SyntaxKind.ReadonlyKeyword);
}

function checkStoppedDeclarations(family) {
    if(family === 49) {
        for(const [owner, stock] of [
            ['TypeReference', 'target: GenericType;'],
            ['AnonymousType', 'target?: AnonymousType;'],
        ]) {
            for(const source of [before.types, after.types]) {
                assert.equal(member(named(source, ts.isInterfaceDeclaration, owner), 'target').getText(source), stock);
            }
        }
    }
    else {
        for(const source of [before.binder, after.binder]) {
            assert.equal(
                named(source, ts.isFunctionDeclaration, 'bindContainer').parameters[0].getText(source),
                'node: Mutable<HasContainerFlags>',
            );
        }
    }
}

function checkOnlyExpectedEdits() {
    let expected = before.builder.text;
    for(const variant of ['MultiFile', 'Bundle']) {
        const declaration = buildInfoProperty(before.builder, variant).getText(before.builder);
        assert.equal(expected.split(declaration).length, 2);
        expected = expected.replace(declaration, 'readonly ' + declaration);
    }
    assert.equal(after.builder.text, expected);
    assert.equal(before.types.text.split(pragmaBefore).length, 2);
    assert.equal(after.types.text, before.types.text.replace(pragmaBefore, pragmaAfter));
    const actual = execFileSync('git', ['-C', tree, 'diff', '--name-only', ref + '-before', ref + '-after'], {
        encoding: 'utf8',
    })
        .trim()
        .split('\n');
    assert.deepEqual(actual, touched.map(compilerFile));
}

function withScratch(drift, body) {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'factory-readonly-test-'));
    try {
        for(const file of touched) {
            const name = path.join(scratch, compilerFile(file));
            fs.mkdirSync(path.dirname(name), { recursive: true });
            fs.writeFileSync(
                name,
                drift && file === 'types'
                    ? before.types.text.replace(
                          'arguments: PragmaArgumentType<K>;',
                          'arguments: PragmaArgumentType<K | never>;',
                      )
                    : before[file].text,
            );
        }
        const run = () => spawnSync(process.execPath, [adapter, scratch], { encoding: 'utf8' });
        const read = (file) => fs.readFileSync(path.join(scratch, compilerFile(file)), 'utf8');
        body(run, read);
    }
    finally {
        fs.rmSync(scratch, { recursive: true, force: true });
    }
}

let failed = 0;
function row(label, test) {
    try {
        test();
        console.log('PASS ' + label);
    }
    catch(error) {
        failed++;
        console.error(`FAIL ${label}: ${error.message.split('\n')[0]}`);
    }
}

for(const [index, [family, file, owner, operand, target, property]] of sites.entries()) {
    row(`site ${index + 1} family ${family}`, () => {
        assert.equal(
            castUse(after[file], owner, operand, target, property),
            castUse(before[file], owner, operand, target, property),
        );
        if(family === 107) checkBuildInfo();
        else if(family === 109) checkPragma();
        else checkStoppedDeclarations(family);
    });
}
row('only three readonly modifiers differ', checkOnlyExpectedEdits);
row('replay and refuse a second application', () =>
    withScratch(false, (run, read) => {
        const first = run();
        assert.equal(first.status, 0, first.stderr);
        for(const file of touched) assert.equal(read(file), after[file].text);
        const second = run();
        assert.equal(second.status, 1, second.stderr);
        assert.match(second.stderr, /unexpected IncrementalMultiFileEmitBuildInfo\.fileInfos: readonly/);
        for(const file of touched) assert.equal(read(file), after[file].text);
    }),
);
row('refuse drifted PragmaPseudoMap without writes', () =>
    withScratch(true, (run, read) => {
        const initial = touched.map(read);
        const result = run();
        assert.equal(result.status, 1, result.stderr);
        assert.match(result.stderr, /unexpected PragmaPseudoMap declaration:/);
        assert.deepEqual(touched.map(read), initial);
    }),
);
if(failed) process.exitCode = 1;
