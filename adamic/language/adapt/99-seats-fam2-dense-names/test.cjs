'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const { declarationsAt, plan } = require('./adapt.cjs');
const { readInputs } = require('./barrel-bindings.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const tree = process.argv[2];
const ref = 'refs/stage3/' + path.basename(__dirname);
const checkerFile = 'src/compiler/checker.ts';
const coreFile = 'src/compiler/core.ts';
const barrel = 'src/compiler/_namespaces/ts.ts';
const compilerConfig = 'src/compiler/tsconfig.json';
const ownerRoute = ['createTypeChecker', 'getExpandedParameters', 'getUniqAssociatedNamesFromTupleType'];
const read = 'const name = names[i];';
const checked = 'const name = names[i]!;';
const git = (...args) => execFileSync('git', ['-C', tree, ...args], { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
const fixture = fs.mkdtempSync(path.join(os.tmpdir(), 'dense-name-test-'));
process.on('exit', () => fs.rmSync(fixture, { recursive: true, force: true }));
execFileSync('tar', ['-xf', '-'], {
    cwd: fixture,
    input: execFileSync('git', ['-C', tree, 'archive', ref + '-before', 'src'], { maxBuffer: 256 * 1024 * 1024 }),
});
const before = readInputs(fixture);
const afterChecker = git('show', `${ref}-after:${checkerFile}`);
// Each file the fixtures edit is read by its name in src/compiler, or by its whole path.
const at = (file) => (file.includes('/') ? file : 'src/compiler/' + file);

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
    const original = bodyText(file, before[at(file)], route);
    const edited = edit(original);
    assert(edited !== original, 'expected scratch text to differ');
    return { [at(file)]: once(before[at(file)], original, edited) };
}

// The file's text with lines added after its last, in its own line endings.
function appended(file, ...lines) {
    const eol = before[file].includes('\r\n') ? '\r\n' : '\n';
    return { [file]: before[file] + (before[file].endsWith(eol) ? '' : eol) + lines.join(eol) + eol };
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
        const reason = error.message.split('\n')[0];
        console.error('FAIL ' + name + ': ' + reason);
        console.log('--- FAIL: TestDenseNames/' + name.replace(/[^A-Za-z0-9_.-]+/g, '_') + ' (' + reason + ')');
    }
}

// Runs the adapter over the snapshot with `edits` laid on it, then puts the snapshot back: an edited file gets its
// text again, and an added file goes.
function adapted(edits, check) {
    const written = { ...edits };
    try {
        for(const [file, text] of Object.entries(written)) fs.writeFileSync(path.join(fixture, file), text);
        const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), fixture], {
            encoding: 'utf8',
            timeout: 120000,
        });
        if(result.error) throw result.error;
        const now = (file) => fs.readFileSync(path.join(fixture, file), 'utf8');
        check(result, now);
    }
    finally {
        for(const file of new Set([...Object.keys(written), checkerFile])) {
            if(Object.hasOwn(before, file)) fs.writeFileSync(path.join(fixture, file), before[file]);
            else fs.rmSync(path.join(fixture, file), { force: true });
        }
    }
}

function refuses(edits, message) {
    adapted(edits, (result, now) => {
        for(const [file, text] of Object.entries({ [checkerFile]: before[checkerFile], ...edits })) {
            sameText(now(file), text, `refusal wrote ${file}`);
        }
        assert.equal(result.status, 1, 'refusal exit status');
        assert.equal(result.stderr.trim(), message, 'whole refusal message');
    });
}

function plans(edits) {
    adapted(edits, (result, now) => {
        assert.equal(result.status, 0, result.stderr.trim());
        sameText(now(checkerFile), afterChecker, 'planned checker.ts');
    });
}

row('-before plans the -after snapshot', () => {
    sameText(plan(before), afterChecker, 'planned checker.ts');
    assert.equal(git('diff', '--name-only', `${ref}-before`, `${ref}-after`).trim(), checkerFile);
});
row('14237:38 dense read asserted', () => {
    const planned = plan(before);
    const original = bodyText('checker.ts', before[checkerFile], ownerRoute);
    const actual = bodyText('checker.ts', planned, ownerRoute);
    assert.equal(actual.split(checked).length - 1, 1, 'one checked dense read');
    assert.equal(original.split('names[i]').length - 1, 5, 'five original indexed occurrences');
    assert.equal(actual.split('names[i]').length - 1, 5, 'five planned indexed occurrences');
    assert.equal(assertions(actual), assertions(original) + 1, 'one additional non-null assertion');
    assert.equal(Buffer.byteLength(planned), Buffer.byteLength(before[checkerFile]) + 1);
    sameText(planned, once(before[checkerFile], original, once(original, read, checked)), 'one ! byte only');
});
row('stock JavaScript identical', () => {
    const compilerOptions = { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.ESNext };
    const emit = (text) => ts.transpileModule(text, { fileName: 'checker.ts', compilerOptions }).outputText;
    sameText(emit(plan(before)), emit(before[checkerFile]), 'emitted JavaScript');
});
row('already adapted refuses', () =>
    refuses({ [checkerFile]: afterChecker }, 'dense names: already adapted in checker.ts'),
);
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
        { [checkerFile]: before[checkerFile].replace('\r\n', '\n') },
        'dense names: mixed or bare CR line endings in checker.ts',
    ),
);
row('bare CR refuses', () =>
    refuses(
        { [coreFile]: before[coreFile].replace('\r\n', '\r') },
        'dense names: mixed or bare CR line endings in core.ts',
    ),
);
row('shadow map in getExpandedParameters refuses', () =>
    refuses(
        changed('checker.ts', ownerRoute.slice(0, 2), (text) => {
            const eol = text.includes('\r\n') ? '\r\n' : '\n';
            const start = text.indexOf(eol) + eol.length;
            const shadow = [
                '        function map<T, U>(array: readonly T[], f: (x: T, i: number) => U): U[];',
                '        function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined;',
                '        function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined {',
                '            return array === undefined ? undefined : new Array<U>(array.length);',
                '        }',
            ];
            return text.slice(0, start) + shadow.join(eol) + eol + text.slice(start);
        }),
        'src/compiler/checker.ts: FunctionDeclaration declaration of map in getExpandedParameters',
    ),
);

const added = 'src/compiler/reviewSupplier.ts';
const services = 'src/services/types.ts';
row('augmented map refuses', () =>
    refuses(
        appended(services, 'declare module "../compiler/_namespaces/ts.js" {', '    function map(): void;', '}'),
        services + ': map declared inside a module or global augmentation',
    ),
);
row('global tryAddToSet refuses', () =>
    refuses(
        appended(services, 'declare global {', '    function tryAddToSet(): void;', '}'),
        services + ': tryAddToSet declared inside a module or global augmentation',
    ),
);
row('second exporting file refuses', () =>
    refuses({ [added]: 'export function map(): void {}\n' }, added + ': a second export of map'),
);
row('destructured export refuses', () =>
    refuses({ [added]: 'export const { map } = { map: 1 };\n' }, added + ': a second export of map'),
);
row('escaped export name refuses', () =>
    refuses({ [added]: 'export const m\\u0061p = 1;\n' }, added + ': a second export of map'),
);
row('unaliased export list refuses', () =>
    refuses({ [added]: 'const map = 1;\nexport { map };\n' }, added + ': map named by an export list'),
);
row('re-export without as refuses', () =>
    refuses({ [added]: 'export { map } from "./core.js";\n' }, added + ': map named by an export list'),
);
row('quoted export name refuses', () =>
    refuses({ [added]: 'const x = 1;\nexport { x as "map" };\n' }, added + ': map named by an export list'),
);
row('barrel map redirection refuses', () =>
    refuses(appended(barrel, 'export { map } from "../debug.js";'), barrel + ': map named by an export list'),
);
row('aliased import refuses', () => {
    const statement = source('checker.ts', before[checkerFile]).statements.find(
        (node) => ts.isImportDeclaration(node) && node.moduleSpecifier.text === './_namespaces/ts.js',
    );
    const element = statement.importClause.namedBindings.elements.find((each) => each.name.text === 'map');
    refuses(
        {
            [checkerFile]:
                before[checkerFile].slice(0, element.getStart()) +
                'mapDefined as map' +
                before[checkerFile].slice(element.end),
        },
        'src/compiler/checker.ts must import map from "./_namespaces/ts.js" under its own name, once',
    );
});
const suffixed = () => ({
    [compilerConfig]: once(
        before[compilerConfig],
        '"compilerOptions": {',
        '"compilerOptions": { "moduleSuffixes": [".review", ""],',
    ),
});
row('barrel hop resolving elsewhere refuses', () =>
    refuses(
        { ...suffixed(), 'src/compiler/_namespaces/ts.review.ts': 'export * from "../core.js";\n' },
        './_namespaces/ts.js from src/compiler/checker.ts no longer resolves to src/compiler/_namespaces/ts.ts',
    ),
);
row('core hop resolving elsewhere refuses', () =>
    refuses(
        { ...suffixed(), 'src/compiler/core.review.ts': 'export const reviewed = 1;\n' },
        '../core.js from src/compiler/_namespaces/ts.ts no longer resolves to src/compiler/core.ts',
    ),
);
row('second star of core refuses', () =>
    refuses(
        appended(barrel, 'export * from "./../core.js";'),
        'src/compiler/_namespaces/ts.ts needs exactly one export * from "../core.js"',
    ),
);
row('unexported local map elsewhere plans', () =>
    plans({
        [added]:
            'const map = 1;\nexport function reviewed(): number {\n    const tryAddToSet = map;\n    return tryAddToSet;\n}\n',
    }),
);
row('unrelated barrel line plans', () => plans(appended(barrel, 'export const unrelatedBarrelLine = 1;')));
row('unrelated compiler option plans', () =>
    plans({
        [compilerConfig]: once(before[compilerConfig], '"compilerOptions": {', '"compilerOptions": { "newLine": "lf",'),
    }),
);
process.exitCode = Number(failures !== 0);
