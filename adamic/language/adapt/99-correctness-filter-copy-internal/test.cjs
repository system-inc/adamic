'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const { execFileSync } = require('node:child_process');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const pins = require('./owners.json');
const { adapt } = require('./adapt.cjs');

const fixtures = [
    ['getStaticPropertiesAndClassStaticBlock', 'members', 'class C {}', true, []],
    ['getStaticPropertiesAndClassStaticBlock', 'members', 'class C { static a = 1; static {} }', true, [0, 1]],
    ['getStaticPropertiesAndClassStaticBlock', 'members', 'class C { a = 1; m() {} }', false, []],
    [
        'getStaticPropertiesAndClassStaticBlock',
        'members',
        'class C { a = 1; static b = 2; m() {} static {} }',
        false,
        [1, 3],
    ],
    ['getInitializedVariables', 'declarations', 'let a = 1, b = 2;', true, [0, 1]],
    ['getInitializedVariables', 'declarations', 'let a, b;', false, []],
    ['getInitializedVariables', 'declarations', 'let a, b = 2, c, d = 4;', false, [1, 3]],
];

const fields = ['pos', 'end', 'hasTrailingComma', 'transformFlags'];

function observation(run, property, text) {
    const file = ts.createSourceFile('fixture.ts', text, ts.ScriptTarget.Latest, true);
    const statement = file.statements[0];
    const node = property === 'members' ? statement : statement.declarationList;
    const input = node[property];
    const originalElements = [...input];
    const result = run(node);
    assert.deepEqual([...input], originalElements, 'input array changed');
    return {
        indices: result.map((element) => input.indexOf(element)),
        kindAndText: result.map((element) => [element.kind, element.getText(file)]),
        aliasesInput: result === input,
        fields: fields.filter((field) => Object.hasOwn(result, field)),
    };
}

function assertElements(before, after, indices) {
    assert.deepEqual(before.indices, indices, 'baseline element order');
    assert.deepEqual(after.indices, before.indices, 'copy element order');
    assert.deepEqual(after.kindAndText, before.kindAndText, 'copy element values');
}

const adapter = '99-correctness-filter-copy-internal';
assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
const tree = path.resolve(process.argv[2]);
const snapshot = (side, file) =>
    execFileSync('git', ['-C', tree, 'show', 'refs/stage3/' + adapter + '-' + side + ':' + file], { encoding: 'utf8' });

function implementation(text, name) {
    const source = ts.createSourceFile('snapshot.ts', text, ts.ScriptTarget.Latest, true);
    const implementations = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.body && node.name?.text === name,
    );
    assert.equal(implementations.length, 1, name);
    return implementations[0].getText(source).replace(/^export /, '');
}

const filter = implementation(snapshot('before', 'src/compiler/core.ts'), 'filter');
const leaves = {
    hasStaticModifier: ts.hasStaticModifier,
    isPropertyDeclaration: ts.isPropertyDeclaration,
    isClassStaticBlockDeclaration: ts.isClassStaticBlockDeclaration,
    isVariableDeclaration: ts.isVariableDeclaration,
};

function compile(pin, text, skipLast = false) {
    const predicates =
        pin.owner === 'getInitializedVariables'
            ? ['isInitializedVariable']
            : ['isStaticPropertyDeclarationOrClassStaticBlockDeclaration', 'isStaticPropertyDeclaration'];
    let owner = implementation(text, pin.owner);
    if(skipLast) {
        const original = 'for (const item of items)';
        assert.equal(owner.split(original).length, 2);
        owner = owner.replace(original, 'for (const item of items.slice(0, -1))');
    }
    const source = [filter, ...predicates.map((name) => implementation(text, name)), owner].join('\n');
    const code = ts.transpileModule(source, { compilerOptions: { target: ts.ScriptTarget.ES2024 } }).outputText;
    return new Function(...Object.keys(leaves), code + '\nreturn ' + pin.owner)(...Object.values(leaves));
}

const before = pins.map((pin) => snapshot('before', pin.file));
const after = pins.map((pin) => snapshot('after', pin.file));
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'filter-copy-test-'));
try {
    function seed(texts) {
        for(const [index, pin] of pins.entries()) {
            const file = path.join(scratch, pin.file);
            fs.mkdirSync(path.dirname(file), { recursive: true });
            fs.writeFileSync(file, texts[index]);
        }
    }
    function assertBytes(texts) {
        for(const [index, pin] of pins.entries()) {
            assert.equal(fs.readFileSync(path.join(scratch, pin.file), 'utf8'), texts[index], pin.file);
        }
    }
    seed(before);
    assert.equal(adapt(scratch).files, 2);
    assertBytes(after);
    assert.equal(adapt(scratch).files, 0);
    assertBytes(after);
    console.log('PASS exact after snapshots and idempotent replay');

    const [first, second] = pins;
    const refusals = [
        ['duplicate owner', [before[0] + '\r\n' + first.before + '\r\n', before[1]], /declaration count changed/],
        [
            'owner text drift',
            [before[0], before[1].replace(second.before, second.before.replace('return filter', 'return  filter'))],
            /drift or half-adapted/,
        ],
        ['half-applied tree', [before[0], after[1]], /mixed before and after owners/],
        [
            'mixed owner line endings',
            [before[0], before[1].replace(second.before, second.before.replace('\r\n', '\n'))],
            /mixed line endings in owner/,
        ],
    ];
    for(const [name, texts, error] of refusals) {
        assert.notDeepEqual(texts, before);
        seed(texts);
        assert.throws(() => adapt(scratch), error);
        assertBytes(texts);
        console.log('PASS refuses ' + name);
    }

    for(const [index, pin] of pins.entries()) {
        const original = compile(pin, before[index]);
        const copied = compile(pin, after[index]);
        const cases = fixtures.filter((fixture) => fixture[0] === pin.owner);
        for(const [owner, property, text, aliases, indices] of cases) {
            const oldResult = observation(original, property, text);
            const newResult = observation(copied, property, text);
            assertElements(oldResult, newResult, indices);
            assert.equal(oldResult.aliasesInput, aliases);
            assert.deepEqual(oldResult.fields, aliases ? fields : []);
            assert.equal(newResult.aliasesInput, false);
            assert.deepEqual(newResult.fields, []);
            console.log(JSON.stringify({ owner, text, original: oldResult, copied: newResult }));
        }

        const mutant = compile(pin, after[index], true);
        const [, property, text, , indices] = cases.find((fixture) => fixture[3] && fixture[4].length > 0);
        assert.throws(
            () => assertElements(observation(original, property, text), observation(mutant, property, text), indices),
            /copy element order/,
        );
        console.log('PASS planted skip-last failed the element check for ' + pin.owner);
    }
}
finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}
