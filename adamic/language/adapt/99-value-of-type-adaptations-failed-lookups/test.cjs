'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const pins = require('./helpers.json');

const [tree] = process.argv.slice(2);
assert(tree && process.argv.length === 3, 'Usage: node test.cjs ADAPTED_TREE');
assert.equal(ts.version, '6.0.3');

const source = 'src/compiler/resolutionCache.ts';
const namespaceSource = 'src/testRunner/unittests/canWatch.ts';
const ref = 'refs/stage3/99-value-of-type-adaptations-failed-lookups';
const adapter = path.join(__dirname, 'adapt.cjs');
const watch = 'getDirectoryOfFailedLookupWatch';
const fromDirectory = 'getDirectoryToWatchFromFailedLookupLocationDirectory';
const fromLocation = 'getDirectoryToWatchFailedLookupLocation';
const fromTypeRoot = 'getDirectoryToWatchFailedLookupLocationFromTypeRoot';

function snapshot(side, file = source) {
    return execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + file]);
}

function replaceOnce(text, original, replacement) {
    assert.equal(text.split(original).length, 2, 'Expected exactly one ' + original);
    return text.replace(original, () => replacement);
}

function append(input, line) {
    const text = input.toString('utf8');
    const newline = text.match(/\r?\n/)[0];
    return Buffer.from(text + (text.endsWith(newline) ? '' : newline) + line + newline);
}

function writeFixture(scratch, relative, bytes) {
    const file = path.join(scratch, relative);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, bytes);
    fs.utimesSync(file, 1000000000, 1000000000);
    return { file, bytes, mtime: fs.statSync(file, { bigint: true }).mtimeNs };
}

function check(label, input, output, diagnostic, extra) {
    const scratch = fs.mkdtempSync('/tmp/adamic-failed-lookups-');
    try {
        const main = writeFixture(scratch, source, input);
        const fixtures = [writeFixture(scratch, namespaceSource, namespaceCall)];
        for(const [file, bytes] of moduleFixtures) fixtures.push(writeFixture(scratch, file, bytes));
        if(extra) fixtures.push(writeFixture(scratch, extra.file, Buffer.from(extra.text)));
        const child = spawnSync(process.execPath, [adapter, scratch], { encoding: 'utf8' });
        if(child.error) throw child.error;
        if(diagnostic) {
            assert.equal(child.status, 1, label + ': expected refusal, got ' + child.status);
            const [prefix, suffix = ''] = diagnostic;
            assert(
                child.stderr.split('\n').some((line) => line.startsWith('Error: ' + prefix) && line.endsWith(suffix)),
                label + ': ' + child.stderr,
            );
        }
        else {
            assert.equal(child.status, 0, label + ': ' + child.stderr);
        }
        assert(fs.readFileSync(main.file).equals(output), label + ': unexpected output bytes');
        if(output === input) fixtures.push(main);
        for(const { file, bytes, mtime } of fixtures) {
            assert(fs.readFileSync(file).equals(bytes), label + ': fixture bytes changed');
            assert.equal(fs.statSync(file, { bigint: true }).mtimeNs, mtime, label + ': fixture mtime changed');
        }
        console.log('PASS ' + label);
    }
    finally {
        fs.rmSync(scratch, { recursive: true, force: true });
    }
}

const before = snapshot('before');
const after = snapshot('after');
const namespaceCall = snapshot('before', namespaceSource);
const moduleFixtures = [
    'src/compiler/_namespaces/ts.ts',
    'src/deprecatedCompat/_namespaces/ts.ts',
    'src/harness/_namespaces/ts.ts',
    'src/jsTyping/_namespaces/ts.ts',
    'src/server/_namespaces/ts.ts',
    'src/services/_namespaces/ts.ts',
    'src/testRunner/_namespaces/ts.ts',
    'src/tsc/_namespaces/ts.ts',
    'src/typescript/_namespaces/ts.ts',
    'src/typescript/typescript.ts',
    'src/typingsInstallerCore/_namespaces/ts.ts',
].map((file) => [file, snapshot('before', file)]);
check('a: clean input writes exact after snapshot', before, after);
check('a: replay preserves bytes and mtime', after, after);

const parameters = {
    [fromLocation]: ['rootPathComponents', 'failedLookupPathComponents'],
    [fromDirectory]: ['dirPathComponents', 'rootPathComponents'],
    [watch]: ['dirPathComponents'],
    [fromTypeRoot]: ['rootPathComponents'],
};
assert.deepEqual(Object.keys(pins), Object.keys(parameters));
const parsed = Object.fromEntries(
    [
        ['before', before],
        ['after', after],
    ].map(([side, input]) => [side, ts.createSourceFile(source, input.toString('utf8'), ts.ScriptTarget.Latest, true)]),
);
let expected = before.toString('utf8');
for(const [name, members] of Object.entries(parameters)) {
    assert.deepEqual(Object.keys(pins[name]), ['before', 'after']);
    for(const [side, file] of Object.entries(parsed)) {
        const declarations = file.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === name && node.body,
        );
        assert.equal(declarations.length, 1, name + ' declaration count');
        assert.equal(declarations[0].getText(file), pins[name][side], name + ' ' + side + ' text');
    }
    let owner = pins[name].before;
    for(const member of members) {
        owner = replaceOnce(owner, member + ': Readonly<PathPathComponents>', member + ': readonly Path[]');
    }
    if(name === watch) {
        owner = replaceOnce(owner, 'let packageDirLength;', 'let packageDirLength: number | undefined;');
    }
    assert.equal(owner, pins[name].after, name + ' exact edit set');
    expected = replaceOnce(expected, pins[name].before, owner);
}
assert.equal(expected, after.toString('utf8'), 'exact seven edits across the file');
console.log('PASS b: helper pins and exact seven edits in both refs');

const overload =
    'function getDirectoryOfFailedLookupWatch(dirComponents: readonly string[], dirPathComponents: readonly Path[], length: number, lastNodeModulesIndex: number, nonRecursive?: boolean): DirectoryOfFailedLookupWatch;';
for(const [side, snapshot] of [
    ['before', before],
    ['after', after],
]) {
    const text = snapshot.toString('utf8');
    const pinned = pins[watch][side];
    const newline = text.match(/\r?\n/)[0];
    function reject(row, description, input, diagnostic, extra) {
        check(row + ': ' + side + ' ' + description, input, input, diagnostic, extra);
    }

    const missingFirst = Buffer.from(
        replaceOnce(
            text,
            'function isInDirectoryPath(dirComponents: readonly Path[]',
            'function isInDirectoryPath(dirComponents: Readonly<PathPathComponents>',
        ),
    );
    reject('c', 'first head missing', missingFirst, [
        "isInDirectoryPath.dirComponents: expected the first head's readonly Path[]",
    ]);

    const changedBody = Buffer.from(
        replaceOnce(text, pinned, replaceOnce(pinned, 'nonRecursive,', 'nonRecursive: !!nonRecursive,')),
    );
    reject('d', 'helper body drift', changedBody, [watch + ': helper text differs from its pinned ' + side + ' text']);

    const overloaded = Buffer.from(replaceOnce(text, pinned, overload + newline + pinned));
    reject('e', 'overload', overloaded, [watch + ': expected one declaration statement, found 2']);

    for(const [owner, statement] of [
        [watch, 'export const heldWatch = getDirectoryOfFailedLookupWatch;'],
        [fromDirectory, 'export type WatchFrom = typeof getDirectoryToWatchFromFailedLookupLocationDirectory;'],
        [watch, 'export const held = Array.of(getDirectoryOfFailedLookupWatch);'],
    ]) {
        reject('f', statement, append(snapshot, statement), [
            owner + ': reference outside a call at ',
            ' in ' + statement,
        ]);
    }

    const driftFile = 'src/compiler/zzDrift.ts';
    for(const [owner, imported, statement] of [
        [
            fromLocation,
            'import { getDirectoryToWatchFailedLookupLocation } from "./_namespaces/ts.js";',
            'export const held = getDirectoryToWatchFailedLookupLocation;',
        ],
        [
            fromTypeRoot,
            'import * as ts from "./_namespaces/ts.js";',
            'export const held = ts.getDirectoryToWatchFailedLookupLocationFromTypeRoot;',
        ],
    ]) {
        reject('g', statement, snapshot, [owner + ': reference outside a call at ' + driftFile, ' in ' + statement], {
            file: driftFile,
            text: imported + newline + statement + newline,
        });
    }

    reject('h', 'private named export', append(snapshot, 'export { getDirectoryOfFailedLookupWatch };'), [
        watch + ': unexpected export binding export { getDirectoryOfFailedLookupWatch }',
    ]);

    if(side === 'after') {
        const mixed = Buffer.from(
            replaceOnce(text, 'let packageDirLength: number | undefined;', 'let packageDirLength;'),
        );
        reject('i', 'mixed edit state', mixed, ['expected a wholly original or wholly adapted failed-lookup snapshot']);
    }

    for(const ext of ['mts', 'cts', 'tsx']) {
        const file = 'src/compiler/zzDrift.' + ext;
        reject('j', file, snapshot, [fromLocation + ': unscanned source file ' + file], {
            file,
            text: 'export {};' + newline,
        });
    }
}

for(const [side, snapshot] of [
    ['before', before],
    ['after', after],
]) {
    const newline = snapshot.toString('utf8').match(/\r?\n/)[0];
    function reject(row, description, input, diagnostic, extra) {
        check(row + ': ' + side + ' ' + description, input, input, diagnostic, extra);
    }

    for(const [file, lines] of [
        [
            'src/compiler/zzReviewBracket.ts',
            [
                'import * as compiler from "./resolutionCache.js";',
                'export const held = compiler["getDirectoryToWatchFailedLookupLocation"];',
            ],
        ],
        [
            'src/compiler/zzReviewTypeQuery.d.ts',
            ['export type Held = typeof import("./resolutionCache.js").getDirectoryToWatchFailedLookupLocation;'],
        ],
    ]) {
        reject(
            'review',
            file,
            snapshot,
            [fromLocation + ': reference outside a call at ' + file, ' in ' + lines.at(-1)],
            { file, text: lines.join(newline) + newline },
        );
    }
}

const reviewRefusals = [
    [
        'k1',
        'src/compiler/zzReviewIndexedQuery.ts',
        [
            'import type * as compiler from "./resolutionCache.js";',
            'export type Exposed = Parameters<(typeof compiler)["getDirectoryToWatchFailedLookupLocation"]>[4];',
        ],
        'getDirectoryToWatchFailedLookupLocation',
    ],
    [
        'k2',
        'src/compiler/zzReviewTemplate.ts',
        [
            'import * as compiler from "./resolutionCache.js";',
            'export const held = compiler[`getDirectoryToWatchFailedLookupLocation`];',
        ],
        'getDirectoryToWatchFailedLookupLocation',
    ],
    [
        'k3',
        'src/compiler/zzReviewDynamic.ts',
        [
            'import * as compiler from "./resolutionCache.js";',
            'const key = `getDirectoryToWatch${"FailedLookupLocation"}` as const;',
            'export const held = compiler[key];',
        ],
        'getDirectoryToWatchFailedLookupLocation',
    ],
    [
        'k4',
        'src/compiler/zzReviewBarrel.ts',
        [
            'import * as ts from "./_namespaces/ts.js";',
            'export const held = ts["getDirectoryToWatchFailedLookupLocationFromTypeRoot"];',
        ],
        'getDirectoryToWatchFailedLookupLocationFromTypeRoot',
    ],
    [
        'k5',
        'src/compiler/zzReviewKeys.d.ts',
        ['export type Keys = keyof typeof import("./resolutionCache.js");'],
        'getDirectoryToWatchFailedLookupLocation',
    ],
    [
        'k6',
        'src/compiler/zzReviewComputed.ts',
        ['export const names = { ["getDirectoryToWatchFailedLookupLocation"]: 0 };'],
        'getDirectoryToWatchFailedLookupLocation',
    ],
];

const reviewAdmissions = [
    [
        'l1',
        'src/compiler/zzReviewLabel.ts',
        [
            'declare function it(name: string, body: () => void): void;',
            'it("getDirectoryToWatchFailedLookupLocation", () => {});',
        ],
        '',
    ],
    [
        'l2',
        'src/compiler/zzReviewCast.ts',
        ['import * as ts from "./_namespaces/ts.js";', 'export const loose = ts as any;'],
        '',
    ],
    [
        'l3',
        'src/compiler/zzReviewOtherExport.ts',
        ['import * as ts from "./_namespaces/ts.js";', 'export const held = ts["getPathComponents"];'],
        '',
    ],
    [
        'l4',
        'src/compiler/zzReviewWholeType.ts',
        ['import * as ts from "./_namespaces/ts.js";', 'export type Whole = typeof ts;'],
        '',
    ],
    [
        'l5',
        'src/compiler/zzReviewWholeValue.ts',
        ['import * as ts from "./_namespaces/ts.js";', 'export const plugin = { typescript: ts };'],
        '',
    ],
];

for(const [row, file, lines, owner] of [...reviewRefusals, ...reviewAdmissions]) {
    for(const [side, snapshot] of [
        ['before', before],
        ['after', after],
    ]) {
        const newline = snapshot.toString('utf8').match(/\r?\n/)[0];
        const text = lines.join(newline) + newline;
        const label = row + ': ' + side + ' ' + file;
        const expected = owner ? snapshot : after;

        const diagnostic = owner ? [owner + ': reference outside a call at ' + file, ' in ' + lines.at(-1)] : undefined;
        check(label, snapshot, expected, diagnostic, { file, text });
    }
}
