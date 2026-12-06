'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs <applied tree>');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/99-seats-factory-readonly-discriminants';
const typesFile = 'src/compiler/types.ts';
const factoryFile = 'src/compiler/factory/nodeFactory.ts';
const optionsFile = 'src/compiler/commandLineParser.ts';
const statusFile = 'src/compiler/tsbuildPublic.ts';
const checkerFile = 'src/compiler/checker.ts';
const buildTypesFile = 'src/compiler/tsbuild.ts';
const workerName = 'createUnionOrIntersectionTypeNode';
const slotTypes = {
    CommandLineOptionBase:
        '"string" | "number" | "boolean" | "object" | "list" | "listOrElement" | ReadonlyMap<string, number | string>',
    CommandLineOptionOfStringType: '"string"',
    CommandLineOptionOfNumberType: '"number"',
    CommandLineOptionOfBooleanType: '"boolean"',
    CommandLineOptionOfCustomType: 'ReadonlyMap<string, number | string>',
    TsConfigOnlyOption: '"object"',
    CommandLineOptionOfListType: '"list" | "listOrElement"',
};

const sites = [
    [68, factoryFile, 'createUnionOrIntersectionTypeNode(node.kind, types, parenthesize) as T'],
    [
        68,
        factoryFile,
        'createUnionOrIntersectionTypeNode(SyntaxKind.UnionType, types, parenthesizerRules().parenthesizeConstituentTypesOfUnionType) as UnionTypeNode',
    ],
    [
        68,
        factoryFile,
        'createUnionOrIntersectionTypeNode(SyntaxKind.IntersectionType, types, parenthesizerRules().parenthesizeConstituentTypesOfIntersectionType) as IntersectionTypeNode',
    ],
    [105, optionsFile, 'option as CommandLineOptionOfListType'],
    [105, optionsFile, 'opt as CommandLineOptionOfCustomType', 'convertJsonOptionOfCustomType'],
    [106, statusFile, 'refStatus as Status.UpToDate', undefined, 0],
    [106, statusFile, 'refStatus as Status.UpToDate', undefined, 1],
    [108, checkerFile, 'target as IdentifierTypePredicate', undefined, 0],
    [108, checkerFile, 'target as IdentifierTypePredicate', undefined, 1],
    [223, optionsFile, 'option as TsConfigOnlyOption'],
    [224, optionsFile, 'opt.element as CommandLineOptionOfCustomType'],
    [225, optionsFile, 'opt as CommandLineOptionOfCustomType', 'parseCustomTypeOption'],
    [227, checkerFile, 'flowType as Type'],
];

function git(...args) {
    return execFileSync('git', ['-C', tree, ...args], { encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 });
}
function collect(source, predicate) {
    const matches = [];
    function visit(node) {
        if(predicate(node)) matches.push(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
    return matches;
}
function one(nodes, label) {
    assert.equal(nodes.length, 1, label);
    return nodes[0];
}
function snapshot(side) {
    return new Map(
        [typesFile, factoryFile, optionsFile, statusFile, checkerFile, buildTypesFile].map((file) => {
            const source = ts.createSourceFile(
                file,
                git('show', ref + '-' + side + ':' + file),
                ts.ScriptTarget.Latest,
                true,
            );
            assert.equal(source.parseDiagnostics.length, 0, file);
            return [file, source];
        }),
    );
}
function slot(source, owner, name) {
    const declaration = one(
        collect(source, (node) => ts.isInterfaceDeclaration(node) && node.name.text === owner),
        owner,
    );
    return one(
        declaration.members.filter((node) => ts.isPropertySignature(node) && node.name.getText(source) === name),
        owner + '.' + name,
    );
}
function worker(source) {
    return one(
        collect(source, (node) => ts.isFunctionDeclaration(node) && node.name?.text === workerName),
        workerName,
    );
}
function cast(source, expression, callee, ordinal) {
    const casts = collect(
        source,
        (node) =>
            ts.isAsExpression(node) &&
            node.getText(source) === expression &&
            (!callee || (ts.isCallExpression(node.parent) && node.parent.expression.getText(source) === callee)),
    );
    if(ordinal === undefined) return one(casts, expression);
    assert.equal(casts.length, 2, expression);
    return casts[ordinal];
}

const before = snapshot('before');
const after = snapshot('after');
let failures = 0;
function row(label, check) {
    try {
        check();
        console.log('PASS ' + label);
    }
    catch(error) {
        failures++;
        console.error('FAIL ' + label + ' ' + error.message);
    }
}

for(const [index, [family, file, expression, callee, ordinal]] of sites.entries()) {
    row(`site-${index + 1} family-${family}`, () => {
        const oldCast = cast(before.get(file), expression, callee, ordinal);
        const newCast = cast(after.get(file), expression, callee, ordinal);
        assert.equal(newCast.parent.getText(), oldCast.parent.getText(), 'cast use changed');
        if(family === 68) {
            assert.equal(worker(before.get(factoryFile)).type, undefined);
            assert.equal(worker(after.get(factoryFile)).type?.getText(), 'UnionTypeNode | IntersectionTypeNode');
            for(const kind of ['UnionType', 'IntersectionType']) {
                assert.equal(
                    slot(after.get(typesFile), kind + 'Node', 'kind').getText(),
                    `readonly kind: SyntaxKind.${kind};`,
                );
            }
        }
        else if([105, 223, 224, 225].includes(family)) {
            for(const [owner, type] of Object.entries(slotTypes)) {
                assert.equal(slot(before.get(typesFile), owner, 'type').getText(), `type: ${type};`);
                const property = slot(after.get(typesFile), owner, 'type');
                assert.equal(property.getText(), `readonly type: ${type};`, owner);
                assert.ok(
                    ts.getJSDocTags(property.parent).some((tag) => tag.tagName.text === 'internal'),
                    owner,
                );
            }
        }
        else if(family === 106) {
            assert.equal(after.get(buildTypesFile).text, before.get(buildTypesFile).text);
            assert.equal(after.get(statusFile).text, before.get(statusFile).text);
        }
        else {
            const properties =
                family === 108
                    ? [
                          ['TypePredicateBase', 'kind'],
                          ['ThisTypePredicate', 'kind'],
                          ['IdentifierTypePredicate', 'kind'],
                          ['AssertsThisTypePredicate', 'kind'],
                          ['AssertsIdentifierTypePredicate', 'kind'],
                      ]
                    : [
                          ['Type', 'flags'],
                          ['IncompleteType', 'flags'],
                      ];
            for(const [owner, property] of properties) {
                assert.equal(
                    slot(after.get(typesFile), owner, property).getText(),
                    slot(before.get(typesFile), owner, property).getText(),
                );
            }
        }
    });
}

row('declaration-bytes', () => {
    assert.deepEqual(
        git('diff', '--name-only', ref + '-before', ref + '-after')
            .trim()
            .split('\n'),
        [factoryFile, typesFile],
    );
    const entries = Object.keys(slotTypes).map((owner) => slot(before.get(typesFile), owner, 'type'));
    let expected = before.get(typesFile).text;
    for(const property of entries.sort((a, b) => b.getStart() - a.getStart())) {
        const offset = property.getStart();
        expected = expected.slice(0, offset) + 'readonly ' + expected.slice(offset);
    }
    assert.equal(after.get(typesFile).text, expected);
    const oldWorker = worker(before.get(factoryFile));
    const newWorker = worker(after.get(factoryFile));
    assert.equal(newWorker.body.getText(), oldWorker.body.getText());
    const close = one(
        oldWorker.getChildren().filter((node) => node.kind === ts.SyntaxKind.CloseParenToken),
        'factory closing parenthesis',
    );
    const oldText = before.get(factoryFile).text;
    assert.equal(
        after.get(factoryFile).text,
        oldText.slice(0, close.end) + ': UnionTypeNode | IntersectionTypeNode' + oldText.slice(close.end),
    );
});

const fixture = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-readonly-discriminants-'));
const fixtureFiles = [typesFile, factoryFile];
function put(side) {
    for(const file of fixtureFiles) {
        const target = path.join(fixture, file);
        fs.mkdirSync(path.dirname(target), { recursive: true });
        fs.writeFileSync(target, side.get(file).text);
    }
}
function apply() {
    const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), fixture], { encoding: 'utf8' });
    if(result.error) throw result.error;
    return result;
}
function read(file) {
    return fs.readFileSync(path.join(fixture, file), 'utf8');
}
try {
    row('replay', () => {
        put(before);
        const first = apply();
        assert.equal(first.status, 0, first.stderr);
        for(const file of fixtureFiles) assert.equal(read(file), after.get(file).text);
    });
    row('repeat-refusal', () => {
        put(after);
        const second = apply();
        assert.equal(second.status, 1);
        assert.match(second.stderr, /CommandLineOptionBase\.type already adapted/);
        for(const file of fixtureFiles) assert.equal(read(file), after.get(file).text);
    });
    row('drift-refusal', () => {
        put(before);
        const source = before.get(typesFile);
        const property = slot(source, 'CommandLineOptionOfStringType', 'type');
        const drifted =
            source.text.slice(0, property.getStart()) + 'type: "drifted";' + source.text.slice(property.end);
        fs.writeFileSync(path.join(fixture, typesFile), drifted);
        const result = apply();
        assert.equal(result.status, 1);
        assert.match(result.stderr, /CommandLineOptionOfStringType\.type declaration drift/);
        assert.equal(read(typesFile), drifted);
        assert.equal(read(factoryFile), before.get(factoryFile).text);
    });
}
finally {
    fs.rmSync(fixture, { recursive: true, force: true });
}
process.exitCode = Number(failures > 0);
