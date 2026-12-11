'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const { declarationsAt, plan } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const tree = process.argv[2];
const ref = 'refs/stage3/' + path.basename(__dirname);
const files = [
    'checker.ts',
    'core.ts',
    'src/compiler/_namespaces/ts.ts',
    'src/compiler/tsconfig.json',
    'src/tsconfig-base.json',
    'package.json',
];
const relativePath = (file) => (file.includes('/') || file === 'package.json' ? file : 'src/compiler/' + file);
const ownerRoute = ['createTypeChecker', 'getExpandedParameters', 'getUniqAssociatedNamesFromTupleType'];
const read = 'const name = names[i];';
const checked = 'const name = names[i]!;';
function snapshots(side) {
    return Object.fromEntries(
        files.map((file) => [
            file,
            execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${relativePath(file)}`], {
                encoding: 'utf8',
                maxBuffer: 8 * 1024 * 1024,
            }),
        ]),
    );
}
const before = snapshots('before');
const after = snapshots('after');

function source(file, text) {
    return ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
}

function bodyText(file, text, route) {
    return declarationsAt(source(file, text), route)
        .find((node) => node.body)
        .getText();
}

function once(text, old, replacement) {
    assert.equal(text.split(old).length, 2, 'one scratch mutation anchor');
    return text.replace(old, replacement);
}

function changed(file, route, edit) {
    const original = bodyText(file, before[file], route);
    const edited = edit(original);
    assert(edited !== original, 'expected scratch text to differ');
    return { ...before, [file]: once(before[file], original, edited) };
}

function assertions(text) {
    let count = 0;
    function visit(node) {
        if(ts.isNonNullExpression(node)) count++;
        ts.forEachChild(node, visit);
    }
    visit(source('checker.ts', text));
    return count;
}

function sameText(actual, expected, description) {
    let index = 0;
    while(index < Math.min(actual.length, expected.length) && actual[index] === expected[index]) index++;
    assert(
        actual === expected,
        `${description}: first difference at ${index}, lengths ${actual.length} and ${expected.length}`,
    );
}

let failures = 0;
function row(name, check) {
    try {
        check();
        console.log('PASS ' + name);
    }
    catch(error) {
        failures++;
        console.error('FAIL ' + name + ': ' + error.message.split('\n')[0]);
    }
}

const fixture = fs.mkdtempSync(path.join(os.tmpdir(), 'dense-name-test-'));
const fixturePath = (file) => path.join(fixture, relativePath(file));
for(const file of files) fs.mkdirSync(path.dirname(fixturePath(file)), { recursive: true });

function refuses(inputs, message) {
    for(const file of files) fs.writeFileSync(fixturePath(file), inputs[file]);
    const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), fixture], {
        encoding: 'utf8',
        timeout: 60000,
    });
    if(result.error) throw result.error;
    for(const file of files) {
        sameText(fs.readFileSync(fixturePath(file), 'utf8'), inputs[file], `refusal wrote ${file}`);
    }
    assert.equal(result.status, 1, 'refusal exit status');
    assert.equal(result.stderr.trim(), message, 'whole refusal message');
}

try {
    row('-before plans the -after snapshot', () => {
        sameText(plan(before), after['checker.ts'], 'planned checker.ts');
        for(const file of files.slice(1)) sameText(before[file], after[file], file);
    });
    row('14237:38 dense read asserted', () => {
        const planned = plan(before);
        const original = bodyText('checker.ts', before['checker.ts'], ownerRoute);
        const actual = bodyText('checker.ts', planned, ownerRoute);
        assert.equal(actual.split(checked).length - 1, 1, 'one checked dense read');
        assert.equal(original.split('names[i]').length - 1, 5, 'five original indexed occurrences');
        assert.equal(actual.split('names[i]').length - 1, 5, 'five planned indexed occurrences');
        assert.equal(assertions(actual), assertions(original) + 1, 'one additional non-null assertion');
        assert.equal(Buffer.byteLength(planned), Buffer.byteLength(before['checker.ts']) + 1);
        sameText(planned, once(before['checker.ts'], original, once(original, read, checked)), 'one ! byte only');
    });
    row('stock JavaScript identical', () => {
        const compilerOptions = { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.ESNext };
        const emit = (text) => ts.transpileModule(text, { fileName: 'checker.ts', compilerOptions }).outputText;
        sameText(emit(plan(before)), emit(before['checker.ts']), 'emitted JavaScript');
    });
    row('already adapted refuses', () => refuses(after, 'dense names: already adapted in checker.ts'));
    row('owner text drift refuses', () =>
        refuses(
            changed('checker.ts', ownerRoute, (text) => once(text, '?? 1;', '?? 2;')),
            'dense names: owner text drift in checker.ts getUniqAssociatedNamesFromTupleType',
        ),
    );
    row('map return drift refuses', () =>
        refuses(
            changed('core.ts', ['map'], (text) => once(text, 'return result;', 'return undefined;')),
            'dense names: pinned text drift in core.ts map',
        ),
    );
    row('callback arrow drift refuses', () =>
        refuses(
            changed('checker.ts', ownerRoute, (text) =>
                once(text, 'getTupleElementLabel(labeledElement, i,', 'getTupleElementLabel(labeledElement, i + 1,'),
            ),
            'dense names: pinned callback drift in checker.ts getUniqAssociatedNamesFromTupleType',
        ),
    );
    row('getTupleElementLabel return drift refuses', () =>
        refuses(
            changed('checker.ts', ['createTypeChecker', 'getTupleElementLabel'], (text) =>
                once(text, 'return d.name.escapedText;', 'return undefined;'),
            ),
            'dense names: pinned text drift in checker.ts createTypeChecker/getTupleElementLabel',
        ),
    );
    row('getTupleElementLabelFromBindingElement fallback drift refuses', () =>
        refuses(
            changed('checker.ts', ['createTypeChecker', 'getTupleElementLabelFromBindingElement'], (text) =>
                once(text, 'return `arg_${index}` as __String;', 'return undefined;'),
            ),
            'dense names: pinned text drift in checker.ts createTypeChecker/getTupleElementLabelFromBindingElement',
        ),
    );
    row('tryAddToSet drift refuses', () =>
        refuses(
            changed('core.ts', ['tryAddToSet'], (text) => once(text, 'set.add(value);', 'set.clear();')),
            'dense names: pinned text drift in core.ts tryAddToSet',
        ),
    );
    row('LF among CRLF refuses', () =>
        refuses(
            { ...before, 'checker.ts': before['checker.ts'].replace('\r\n', '\n') },
            'dense names: mixed or bare CR line endings in checker.ts',
        ),
    );
    row('bare CR refuses', () =>
        refuses(
            { ...before, 'core.ts': before['core.ts'].replace('\r\n', '\r') },
            'dense names: mixed or bare CR line endings in core.ts',
        ),
    );
    row('shadow map in getExpandedParameters refuses', () =>
        refuses(
            changed('checker.ts', ownerRoute.slice(0, 2), (text) => {
                const eol = text.includes('\r\n') ? '\r\n' : '\n';
                const at = text.indexOf(eol) + eol.length;
                const shadow = [
                    '        function map<T, U>(array: readonly T[], f: (x: T, i: number) => U): U[];',
                    '        function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined;',
                    '        function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined {',
                    '            return array === undefined ? undefined : new Array<U>(array.length);',
                    '        }',
                ];
                return text.slice(0, at) + shadow.join(eol) + eol + text.slice(at);
            }),
            'src/compiler/checker.ts: FunctionDeclaration declaration of map in getExpandedParameters',
        ),
    );
    row('barrel map redirection refuses', () => {
        const file = 'src/compiler/_namespaces/ts.ts';
        const eol = before[file].includes('\r\n') ? '\r\n' : '\n';
        const text =
            before[file] + (before[file].endsWith(eol) ? '' : eol) + 'export { map } from "../debug.js";' + eol;
        refuses({ ...before, [file]: text }, 'src/compiler/_namespaces/ts.ts text drift');
    });
}
finally {
    fs.rmSync(fixture, { recursive: true, force: true });
}
process.exitCode = Number(failures !== 0);
