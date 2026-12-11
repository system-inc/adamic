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
const ref = 'refs/stage3/99-seats-factory-readonly-discriminants-2';
const typesFile = 'src/compiler/types.ts';
const parserFile = 'src/compiler/commandLineParser.ts';
const declarations = {
    CommandLineOptionBase: 'defaultValueDescription?: string | number | boolean | DiagnosticMessage | undefined;',
    CommandLineOptionOfStringType: 'defaultValueDescription?: string | undefined | DiagnosticMessage;',
    CommandLineOptionOfNumberType: 'defaultValueDescription: number | undefined | DiagnosticMessage;',
    CommandLineOptionOfBooleanType: 'defaultValueDescription: boolean | undefined | DiagnosticMessage;',
    CommandLineOptionOfCustomType: 'defaultValueDescription: number | string | undefined | DiagnosticMessage;',
};
const everyOwner = Object.keys(declarations);
const sites = [
    [105, 'option as CommandLineOptionOfListType', undefined, everyOwner],
    [105, 'opt as CommandLineOptionOfCustomType', 'convertJsonOptionOfCustomType', everyOwner],
    [223, 'option as TsConfigOnlyOption', undefined, everyOwner],
    [224, 'opt.element as CommandLineOptionOfCustomType', 'parseCustomTypeOption', everyOwner],
    [
        225,
        'opt as CommandLineOptionOfCustomType',
        'parseCustomTypeOption',
        ['CommandLineOptionBase', 'CommandLineOptionOfCustomType'],
    ],
];

function git(...args) {
    return execFileSync('git', ['-C', tree, ...args], { encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 });
}
function snapshot(side, file) {
    const source = ts.createSourceFile(file, git('show', ref + '-' + side + ':' + file), ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file);
    return source;
}
function one(nodes, label) {
    assert.equal(nodes.length, 1, label);
    return nodes[0];
}
function slot(source, name) {
    const owner = one(
        source.statements.filter((node) => ts.isInterfaceDeclaration(node) && node.name.text === name),
        name,
    );
    return one(
        owner.members.filter(
            (node) => ts.isPropertySignature(node) && node.name.getText(source) === 'defaultValueDescription',
        ),
        name + '.defaultValueDescription',
    );
}
function cast(source, expression, callee) {
    const found = [];
    function visit(node) {
        if(
            ts.isAsExpression(node) &&
            node.getText(source) === expression &&
            (!callee || (ts.isCallExpression(node.parent) && node.parent.expression.getText() === callee))
        ) {
            found.push(node);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    return one(found, expression);
}

const before = snapshot('before', typesFile);
const after = snapshot('after', typesFile);
const parserBefore = snapshot('before', parserFile);
const parserAfter = snapshot('after', parserFile);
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

for(const [name, original] of Object.entries(declarations)) {
    row('declaration-' + name, () => {
        assert.equal(slot(before, name).getText(before), original);
        const amended = slot(after, name);
        assert.equal(amended.getText(after), 'readonly ' + original);
        assert.ok(ts.getJSDocTags(amended.parent).some((tag) => tag.tagName.text === 'internal'));
    });
}
for(const [index, [family, expression, callee, owners]] of sites.entries()) {
    row(`site-${index + 1} family-${family}`, () => {
        const oldCast = cast(parserBefore, expression, callee);
        const newCast = cast(parserAfter, expression, callee);
        assert.equal(newCast.parent.getText(), oldCast.parent.getText());
        for(const owner of owners) {
            assert.equal(slot(after, owner).getText(after), 'readonly ' + declarations[owner], owner);
        }
    });
}
row('declaration-bytes', () => {
    assert.equal(git('diff', '--name-only', ref + '-before', ref + '-after').trim(), typesFile);
    assert.equal(parserAfter.text, parserBefore.text);
    const offsets = everyOwner.map((owner) => slot(before, owner).getStart(before)).sort((a, b) => b - a);
    let expected = before.text;
    for(const offset of offsets) expected = expected.slice(0, offset) + 'readonly ' + expected.slice(offset);
    assert.ok(after.text === expected, 'only the five readonly insertions are allowed');
});

const fixture = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-readonly-option-defaults-'));
const input = path.join(fixture, typesFile);
function put(text) {
    fs.mkdirSync(path.dirname(input), { recursive: true });
    fs.writeFileSync(input, text);
}
function apply() {
    const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), fixture], { encoding: 'utf8' });
    if(result.error) throw result.error;
    return result;
}
function refusal(text, message) {
    put(text);
    const stamp = fs.statSync(input, { bigint: true }).mtimeNs;
    const result = apply();
    assert.equal(result.status, 1, result.stderr);
    assert.match(result.stderr, message);
    assert.ok(fs.readFileSync(input, 'utf8') === text, 'refusal changed input bytes');
    assert.equal(fs.statSync(input, { bigint: true }).mtimeNs, stamp, 'refusal changed input mtime');
}
try {
    row('replay', () => {
        put(before.text);
        const result = apply();
        assert.equal(result.status, 0, result.stderr);
        assert.ok(fs.readFileSync(input, 'utf8') === after.text);
    });
    row('repeat-refusal', () => {
        refusal(after.text, /CommandLineOptionBase\.defaultValueDescription already adapted/);
    });
    row('drift-refusal', () => {
        const member = slot(before, 'CommandLineOptionOfStringType');
        const drift =
            before.text.slice(0, member.getStart(before)) +
            'defaultValueDescription?: number | undefined | DiagnosticMessage;' +
            before.text.slice(member.end);
        refusal(drift, /CommandLineOptionOfStringType\.defaultValueDescription declaration drift/);
    });
}
finally {
    fs.rmSync(fixture, { recursive: true, force: true });
}
process.exitCode = Number(failures > 0);
