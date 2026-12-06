'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { plan, requireRelativeSpecifiers } = require('./adapt.cjs');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
assert.equal(ts.version, '6.0.3');

const tree = process.argv[2];
const ref = 'refs/stage3/99-seats-fam2-index-declarations';
const file = 'src/compiler/checker.ts';
const barrel = 'src/compiler/_namespaces/ts.ts';
const compilerConfig = 'src/compiler/tsconfig.json';
const baseConfig = 'src/tsconfig-base.json';
const files = [
    file,
    'src/compiler/core.ts',
    'src/compiler/types.ts',
    barrel,
    compilerConfig,
    baseConfig,
    'package.json',
];
function read(side) {
    return Object.fromEntries(
        files.map((name) => [
            name,
            execFileSync('git', ['-C', tree, 'show', ref + '-' + side + ':' + name], {
                encoding: 'utf8',
                maxBuffer: 16 * 1024 * 1024,
            }),
        ]),
    );
}
const parent = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'index-declarations-snapshot-')));
const snapshot = path.join(parent, 'tree');
fs.mkdirSync(snapshot);
process.on('exit', () => fs.rmSync(parent, { recursive: true, force: true }));
const archive = execFileSync('git', ['-C', tree, 'archive', ref + '-before', 'src', 'package.json'], {
    maxBuffer: 64 * 1024 * 1024,
});
execFileSync('tar', ['-xf', '-'], { cwd: snapshot, input: archive });
const before = read('before');
const after = read('after');
const oldStatement = 'copy.declarations = mapDefined(infos, i => i.declaration);';
const newStatement = 'copy.declarations = mapDefined<IndexInfo, Declaration>(infos, i => i.declaration);';

function site(input) {
    const source = ts.createSourceFile(file, input, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    const outer = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createTypeChecker',
    );
    assert.equal(outer.length, 1);
    const inner = outer[0].body.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'getApplicableIndexSymbol',
    );
    assert.equal(inner.length, 1);
    const writes = [];
    function visit(node) {
        if(
            ts.isExpressionStatement(node) &&
            ts.isBinaryExpression(node.expression) &&
            node.expression.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
            node.expression.left.getText(source) === 'copy.declarations'
        )
            writes.push(node);
        ts.forEachChild(node, visit);
    }
    visit(inner[0]);
    assert.equal(writes.length, 1);
    assert(ts.isCallExpression(writes[0].expression.right));
    return writes[0];
}

let failed = 0;
function row(name, check) {
    try {
        check();
        console.log('PASS ' + name);
    }
    catch(error) {
        failed++;
        console.log('FAIL ' + name + ' ' + error.message.split('\n')[0]);
    }
}
function replace(text, old, next) {
    assert.equal(text.split(old).length, 2);
    return text.replace(old, next);
}
function withChecker(text) {
    return { ...before, [file]: text };
}

row('50174:41 fresh declaration element type', () => {
    assert.equal(site(before[file]).getText(), oldStatement);
    const statement = site(after[file]);
    assert.equal(statement.getText(), newStatement);
    assert.deepEqual(
        statement.expression.right.typeArguments.map((node) => node.getText()),
        ['IndexInfo', 'Declaration'],
    );
    assert.equal(after[file], replace(before[file], oldStatement, newStatement));
    for(const name of files.slice(1)) assert.equal(after[name], before[name], name);
});
row('plan matches the after snapshot', () => assert.equal(plan(before), after[file]));
row('already adapted refuses', () =>
    assert.throws(() => plan(after), { message: 'copy.declarations already adapted' }),
);
row('writer text drift refuses', () =>
    assert.throws(
        () =>
            plan(
                withChecker(
                    replace(before[file], oldStatement, oldStatement.replace('i.declaration', 'i.declaration!')),
                ),
            ),
        { message: 'copy.declarations writer text drift' },
    ),
);
row('new assignment path refuses', () =>
    assert.throws(
        () =>
            plan(
                withChecker(
                    replace(
                        before[file],
                        oldStatement,
                        oldStatement + '\r\n                    copy.declarations = [];',
                    ),
                ),
            ),
        { message: 'copy.declarations writer count drift' },
    ),
);
row('mixed line endings refuse', () =>
    assert.throws(() => plan(withChecker(before[file].replace('\r\n', '\n'))), {
        message: file + ' mixed line endings or bare CR',
    }),
);
row('bare CR refuses', () =>
    assert.throws(() => plan(withChecker(before[file].replace('\r\n', '\r'))), {
        message: file + ' mixed line endings or bare CR',
    }),
);
function withProjectCopy(name, check) {
    const directory = path.join(parent, name);
    const copy = path.join(directory, 'tree');
    fs.mkdirSync(copy, { recursive: true });
    execFileSync('tar', ['-xf', '-'], { cwd: copy, input: archive });
    const readCopy = () =>
        Object.fromEntries(files.map((file) => [file, fs.readFileSync(path.join(copy, file), 'utf8')]));
    check(directory, copy, readCopy);
}

function refuses(readCopy, expected) {
    const inputs = readCopy();
    assert.throws(() => plan(inputs), { message: expected });
    assert.deepEqual(readCopy(), inputs);
}

function patchRefusal(rowName, name, patch, expected, inParent = false) {
    row(rowName, () =>
        withProjectCopy(name, (directory, copy, readCopy) => {
            execFileSync('git', ['apply', '-p1'], { cwd: inParent ? directory : copy, input: patch });
            refuses(readCopy, expected);
        }),
    );
}

patchRefusal(
    'alternate mapDefined export refuses',
    'alternate',
    [
        '--- a/src/compiler/core.ts\n',
        '+++ b/src/compiler/core.ts\n',
        '@@ -2624,3 +2624,8 @@\n',
        '         && !!process.nextTick\r\n',
        '         && !process.browser;\r\n',
        ' }\r\n',
        '+\r\n',
        '+const reusedMapDefinedResult: never[] = [];\r\n',
        '+export function reuseMapDefinedResult<T, U>(_array: readonly T[] | undefined, _mapFn: (x: T, i: number) => U | undefined): U[] {\r\n',
        '+    return reusedMapDefinedResult;\r\n',
        '+}\r\n',
        '--- a/src/compiler/_namespaces/ts.ts\n',
        '+++ b/src/compiler/_namespaces/ts.ts\n',
        '@@ -78,3 +78,5 @@\n',
        ' export { moduleSpecifiers };\r\n',
        ' import * as performance from "./ts.performance.js";\r\n',
        ' export { performance };\r\n',
        '+\r\n',
        '+export { reuseMapDefinedResult as mapDefined } from "../core.js";\r\n',
    ].join(''),
    barrel + ' text drift',
);

patchRefusal(
    'configured alternate mapDefined refuses',
    'configured',
    [
        '--- a/src/compiler/tsconfig.json\n',
        '+++ b/src/compiler/tsconfig.json\n',
        '@@ -1,6 +1,7 @@\n',
        ' {\r\n',
        '     "extends": "../tsconfig-base",\r\n',
        '     "compilerOptions": {\r\n',
        '+        "moduleSuffixes": [".review", ""],\r\n',
        '         "types": ["node"]\r\n',
        '     },\r\n',
        ' \r\n',
        '--- a/src/compiler/core.ts\n',
        '+++ b/src/compiler/core.ts\n',
        '@@ -2624,3 +2624,8 @@\n',
        '         && !!process.nextTick\r\n',
        '         && !process.browser;\r\n',
        ' }\r\n',
        '+\r\n',
        '+const reusedMapDefinedResult: never[] = [];\r\n',
        '+export function reuseMapDefinedResult<T, U>(_array: readonly T[] | undefined, _mapFn: (x: T, i: number) => U | undefined): U[] {\r\n',
        '+    return reusedMapDefinedResult;\r\n',
        '+}\r\n',
        '--- /dev/null\n',
        '+++ b/src/compiler/_namespaces/ts.review.ts\n',
        '@@ -0,0 +1,82 @@\n',
        '+/* Generated file to emulate the ts namespace. */\r\n',
        '+\r\n',
        '+export * from "../corePublic.js";\r\n',
        '+export * from "../core.js";\r\n',
        '+export * from "../debug.js";\r\n',
        '+export * from "../semver.js";\r\n',
        '+export * from "../performanceCore.js";\r\n',
        '+export * from "../tracing.js";\r\n',
        '+export * from "../types.js";\r\n',
        '+export * from "../sys.js";\r\n',
        '+export * from "../hostErrors.js";\r\n',
        '+export * from "../path.js";\r\n',
        '+export * from "../diagnosticInformationMap.generated.js";\r\n',
        '+export * from "../scanner.js";\r\n',
        '+export * from "../utilitiesPublic.js";\r\n',
        '+export * from "../utilities.js";\r\n',
        '+export * from "../factory/baseNodeFactory.js";\r\n',
        '+export * from "../factory/parenthesizerRules.js";\r\n',
        '+export * from "../factory/nodeConverters.js";\r\n',
        '+export * from "../factory/nodeFactory.js";\r\n',
        '+export * from "../factory/emitNode.js";\r\n',
        '+export * from "../factory/emitHelpers.js";\r\n',
        '+export * from "../factory/nodeTests.js";\r\n',
        '+export * from "../factory/nodeChildren.js";\r\n',
        '+export * from "../factory/utilities.js";\r\n',
        '+export * from "../factory/utilitiesPublic.js";\r\n',
        '+export * from "../parser.js";\r\n',
        '+export * from "../commandLineParser.js";\r\n',
        '+export * from "../moduleNameResolver.js";\r\n',
        '+export * from "../binder.js";\r\n',
        '+export * from "../symbolWalker.js";\r\n',
        '+export * from "../checker.js";\r\n',
        '+export * from "../visitorPublic.js";\r\n',
        '+export * from "../sourcemap.js";\r\n',
        '+export * from "../transformers/utilities.js";\r\n',
        '+export * from "../transformers/destructuring.js";\r\n',
        '+export * from "../transformers/classThis.js";\r\n',
        '+export * from "../transformers/namedEvaluation.js";\r\n',
        '+export * from "../transformers/taggedTemplate.js";\r\n',
        '+export * from "../transformers/ts.js";\r\n',
        '+export * from "../transformers/classFields.js";\r\n',
        '+export * from "../transformers/typeSerializer.js";\r\n',
        '+export * from "../transformers/legacyDecorators.js";\r\n',
        '+export * from "../transformers/esDecorators.js";\r\n',
        '+export * from "../transformers/es2017.js";\r\n',
        '+export * from "../transformers/es2018.js";\r\n',
        '+export * from "../transformers/es2019.js";\r\n',
        '+export * from "../transformers/es2020.js";\r\n',
        '+export * from "../transformers/es2021.js";\r\n',
        '+export * from "../transformers/esnext.js";\r\n',
        '+export * from "../transformers/jsx.js";\r\n',
        '+export * from "../transformers/es2016.js";\r\n',
        '+export * from "../transformers/es2015.js";\r\n',
        '+export * from "../transformers/generators.js";\r\n',
        '+export * from "../transformers/module/module.js";\r\n',
        '+export * from "../transformers/module/system.js";\r\n',
        '+export * from "../transformers/module/esnextAnd2015.js";\r\n',
        '+export * from "../transformers/module/impliedNodeFormatDependent.js";\r\n',
        '+export * from "../transformers/declarations/diagnostics.js";\r\n',
        '+export * from "../transformers/declarations.js";\r\n',
        '+export * from "../transformer.js";\r\n',
        '+export * from "../emitter.js";\r\n',
        '+export * from "../watchUtilities.js";\r\n',
        '+export * from "../program.js";\r\n',
        '+export * from "../programDiagnostics.js";\r\n',
        '+export * from "../builderStatePublic.js";\r\n',
        '+export * from "../builderState.js";\r\n',
        '+export * from "../builder.js";\r\n',
        '+export * from "../builderPublic.js";\r\n',
        '+export * from "../resolutionCache.js";\r\n',
        '+export * from "../watch.js";\r\n',
        '+export * from "../watchPublic.js";\r\n',
        '+export * from "../tsbuild.js";\r\n',
        '+export * from "../tsbuildPublic.js";\r\n',
        '+export * from "../executeCommandLine.js";\r\n',
        '+export * from "../expressionToTypeNode.js";\r\n',
        '+import * as moduleSpecifiers from "./ts.moduleSpecifiers.js";\r\n',
        '+export { moduleSpecifiers };\r\n',
        '+import * as performance from "./ts.performance.js";\r\n',
        '+export { performance };\r\n',
        '+\r\n',
        '+export { reuseMapDefinedResult as mapDefined } from "../core.js";\r\n',
    ].join(''),
    compilerConfig + ' text drift',
);

row('outside sibling re-export refuses', () => {
    withProjectCopy('sibling', (directory, copy, readCopy) => {
        const sibling = path.join(directory, 'index-declarations-outside.ts');
        const source = 'export const reviewerMarker = 1;\n';
        fs.writeFileSync(sibling, source, { flag: 'wx' });
        fs.appendFileSync(
            path.join(copy, barrel),
            '\r\nexport {} from "../../../../index-declarations-outside.js";\r\n',
        );
        refuses(readCopy, barrel + ' text drift');
        assert.equal(fs.readFileSync(sibling, 'utf8'), source);
    });
});

row('project configuration plans the after snapshot', () => {
    for(const name of [compilerConfig, baseConfig]) {
        const original = execFileSync('git', ['-C', tree, 'show', ref + '-before:' + name]);
        assert.deepEqual(fs.readFileSync(path.join(snapshot, name)), original);
    }
    assert.equal(plan(before), after[file]);
});

row('project configuration drift refuses', () => {
    withProjectCopy('base-config', (_directory, copy, readCopy) => {
        const config = path.join(copy, baseConfig);
        const drift = replace(
            fs.readFileSync(config, 'utf8'),
            '"compilerOptions": {',
            '"compilerOptions": { "moduleSuffixes": [".review", ""],',
        );
        fs.writeFileSync(config, drift);
        refuses(readCopy, baseConfig + ' text drift');
    });
});

patchRefusal(
    'ancestor imports producer refuses',
    'ancestor-imports',
    [
        '--- a/tree/src/compiler/_namespaces/ts.ts\n',
        '+++ b/tree/src/compiler/_namespaces/ts.ts\n',
        '@@ -78,3 +78,5 @@\n',
        ' export { moduleSpecifiers };\r\n',
        ' import * as performance from "./ts.performance.js";\r\n',
        ' export { performance };\r\n',
        '+\r\n',
        '+export { mapDefined } from "#review-producer";\r\n',
        '--- a/tree/package.json\n',
        '+++ b/tree/package.json\n',
        '@@ -1,117 +1,123 @@\n',
        ' {\n',
        '-    "name": "typescript",\n',
        '-    "author": "Microsoft Corp.",\n',
        '-    "homepage": "https://www.typescriptlang.org/",\n',
        '-    "version": "6.0.3",\n',
        '-    "license": "Apache-2.0",\n',
        '-    "description": "TypeScript is a language for application scale JavaScript development",\n',
        '-    "keywords": [\n',
        '-        "TypeScript",\n',
        '-        "Microsoft",\n',
        '-        "compiler",\n',
        '-        "language",\n',
        '-        "javascript"\n',
        '-    ],\n',
        '-    "bugs": {\n',
        '-        "url": "https://github.com/microsoft/TypeScript/issues"\n',
        '-    },\n',
        '-    "repository": {\n',
        '-        "type": "git",\n',
        '-        "url": "https://github.com/microsoft/TypeScript.git"\n',
        '-    },\n',
        '-    "main": "./lib/typescript.js",\n',
        '-    "typings": "./lib/typescript.d.ts",\n',
        '-    "bin": {\n',
        '-        "tsc": "./bin/tsc",\n',
        '-        "tsserver": "./bin/tsserver"\n',
        '-    },\n',
        '-    "engines": {\n',
        '-        "node": ">=14.17"\n',
        '-    },\n',
        '-    "files": [\n',
        '-        "bin",\n',
        '-        "lib",\n',
        '-        "!lib/enu",\n',
        '-        "LICENSE.txt",\n',
        '-        "README.md",\n',
        '-        "SECURITY.md",\n',
        '-        "ThirdPartyNoticeText.txt",\n',
        '-        "!**/.gitattributes"\n',
        '-    ],\n',
        '-    "devDependencies": {\n',
        '-        "@dprint/formatter": "^0.4.1",\n',
        '-        "@dprint/typescript": "0.93.4",\n',
        '-        "@esfx/canceltoken": "^1.0.0",\n',
        '-        "@eslint/js": "^10.0.1",\n',
        '-        "@octokit/rest": "^22.0.1",\n',
        '-        "@types/chai": "^4.3.20",\n',
        '-        "@types/minimist": "^1.2.5",\n',
        '-        "@types/mocha": "^10.0.10",\n',
        '-        "@types/ms": "^2.1.0",\n',
        '-        "@types/node": "latest",\n',
        '-        "@types/source-map-support": "^0.5.10",\n',
        '-        "@types/which": "^3.0.4",\n',
        '-        "@typescript-eslint/rule-tester": "^8.56.1",\n',
        '-        "@typescript-eslint/type-utils": "^8.56.1",\n',
        '-        "@typescript-eslint/utils": "^8.56.1",\n',
        '-        "azure-devops-node-api": "^15.1.3",\n',
        '-        "c8": "^10.1.3",\n',
        '-        "chai": "^4.5.0",\n',
        '-        "chokidar": "^4.0.3",\n',
        '-        "diff": "^8.0.3",\n',
        '-        "dprint": "^0.49.1",\n',
        '-        "esbuild": "^0.27.3",\n',
        '-        "eslint": "^10.0.2",\n',
        '-        "eslint-plugin-regexp": "^3.0.0",\n',
        '-        "fast-xml-parser": "^5.4.1",\n',
        '-        "glob": "^10.5.0",\n',
        '-        "globals": "^17.4.0",\n',
        '-        "hereby": "^1.12.0",\n',
        '-        "jsonc-parser": "^3.3.1",\n',
        '-        "knip": "^5.85.0",\n',
        '-        "minimist": "^1.2.8",\n',
        '-        "mocha": "^10.8.2",\n',
        '-        "mocha-fivemat-progress-reporter": "^0.1.0",\n',
        '-        "monocart-coverage-reports": "^2.12.9",\n',
        '-        "ms": "^2.1.3",\n',
        '-        "picocolors": "^1.1.1",\n',
        '-        "playwright": "^1.58.2",\n',
        '-        "source-map-support": "^0.5.21",\n',
        '-        "tslib": "^2.8.1",\n',
        '-        "typescript": "^5.9.3",\n',
        '-        "typescript-eslint": "^8.56.1",\n',
        '-        "which": "^3.0.1"\n',
        '-    },\n',
        '-    "overrides": {\n',
        '-        "typescript@*": "$typescript"\n',
        '-    },\n',
        '-    "scripts": {\n',
        '-        "test": "hereby runtests-parallel --light=false",\n',
        '-        "test:eslint-rules": "hereby run-eslint-rules-tests",\n',
        '-        "build": "npm run build:compiler && npm run build:tests",\n',
        '-        "build:compiler": "hereby local",\n',
        '-        "build:tests": "hereby tests",\n',
        '-        "build:tests:notypecheck": "hereby tests --no-typecheck",\n',
        '-        "clean": "hereby clean",\n',
        '-        "gulp": "hereby",\n',
        '-        "lint": "hereby lint",\n',
        '-        "knip": "hereby knip",\n',
        '-        "format": "dprint fmt",\n',
        '-        "setup-hooks": "node scripts/link-hooks.mjs"\n',
        '-    },\n',
        '-    "browser": {\n',
        '-        "fs": false,\n',
        '-        "os": false,\n',
        '-        "path": false,\n',
        '-        "crypto": false,\n',
        '-        "buffer": false,\n',
        '-        "source-map-support": false,\n',
        '-        "inspector": false,\n',
        '-        "perf_hooks": false\n',
        '-    },\n',
        '-    "packageManager": "npm@8.19.4",\n',
        '-    "volta": {\n',
        '-        "node": "22.22.0",\n',
        '-        "npm": "8.19.4"\n',
        '-    }\n',
        '+  "name": "typescript",\n',
        '+  "author": "Microsoft Corp.",\n',
        '+  "homepage": "https://www.typescriptlang.org/",\n',
        '+  "version": "6.0.3",\n',
        '+  "license": "Apache-2.0",\n',
        '+  "description": "TypeScript is a language for application scale JavaScript development",\n',
        '+  "keywords": [\n',
        '+    "TypeScript",\n',
        '+    "Microsoft",\n',
        '+    "compiler",\n',
        '+    "language",\n',
        '+    "javascript"\n',
        '+  ],\n',
        '+  "bugs": {\n',
        '+    "url": "https://github.com/microsoft/TypeScript/issues"\n',
        '+  },\n',
        '+  "repository": {\n',
        '+    "type": "git",\n',
        '+    "url": "https://github.com/microsoft/TypeScript.git"\n',
        '+  },\n',
        '+  "main": "./lib/typescript.js",\n',
        '+  "typings": "./lib/typescript.d.ts",\n',
        '+  "bin": {\n',
        '+    "tsc": "./bin/tsc",\n',
        '+    "tsserver": "./bin/tsserver"\n',
        '+  },\n',
        '+  "engines": {\n',
        '+    "node": ">=14.17"\n',
        '+  },\n',
        '+  "files": [\n',
        '+    "bin",\n',
        '+    "lib",\n',
        '+    "!lib/enu",\n',
        '+    "LICENSE.txt",\n',
        '+    "README.md",\n',
        '+    "SECURITY.md",\n',
        '+    "ThirdPartyNoticeText.txt",\n',
        '+    "!**/.gitattributes"\n',
        '+  ],\n',
        '+  "devDependencies": {\n',
        '+    "@dprint/formatter": "^0.4.1",\n',
        '+    "@dprint/typescript": "0.93.4",\n',
        '+    "@esfx/canceltoken": "^1.0.0",\n',
        '+    "@eslint/js": "^10.0.1",\n',
        '+    "@octokit/rest": "^22.0.1",\n',
        '+    "@types/chai": "^4.3.20",\n',
        '+    "@types/minimist": "^1.2.5",\n',
        '+    "@types/mocha": "^10.0.10",\n',
        '+    "@types/ms": "^2.1.0",\n',
        '+    "@types/node": "latest",\n',
        '+    "@types/source-map-support": "^0.5.10",\n',
        '+    "@types/which": "^3.0.4",\n',
        '+    "@typescript-eslint/rule-tester": "^8.56.1",\n',
        '+    "@typescript-eslint/type-utils": "^8.56.1",\n',
        '+    "@typescript-eslint/utils": "^8.56.1",\n',
        '+    "azure-devops-node-api": "^15.1.3",\n',
        '+    "c8": "^10.1.3",\n',
        '+    "chai": "^4.5.0",\n',
        '+    "chokidar": "^4.0.3",\n',
        '+    "diff": "^8.0.3",\n',
        '+    "dprint": "^0.49.1",\n',
        '+    "esbuild": "^0.27.3",\n',
        '+    "eslint": "^10.0.2",\n',
        '+    "eslint-plugin-regexp": "^3.0.0",\n',
        '+    "fast-xml-parser": "^5.4.1",\n',
        '+    "glob": "^10.5.0",\n',
        '+    "globals": "^17.4.0",\n',
        '+    "hereby": "^1.12.0",\n',
        '+    "jsonc-parser": "^3.3.1",\n',
        '+    "knip": "^5.85.0",\n',
        '+    "minimist": "^1.2.8",\n',
        '+    "mocha": "^10.8.2",\n',
        '+    "mocha-fivemat-progress-reporter": "^0.1.0",\n',
        '+    "monocart-coverage-reports": "^2.12.9",\n',
        '+    "ms": "^2.1.3",\n',
        '+    "picocolors": "^1.1.1",\n',
        '+    "playwright": "^1.58.2",\n',
        '+    "source-map-support": "^0.5.21",\n',
        '+    "tslib": "^2.8.1",\n',
        '+    "typescript": "^5.9.3",\n',
        '+    "typescript-eslint": "^8.56.1",\n',
        '+    "which": "^3.0.1"\n',
        '+  },\n',
        '+  "overrides": {\n',
        '+    "typescript@*": "$typescript"\n',
        '+  },\n',
        '+  "scripts": {\n',
        '+    "test": "hereby runtests-parallel --light=false",\n',
        '+    "test:eslint-rules": "hereby run-eslint-rules-tests",\n',
        '+    "build": "npm run build:compiler && npm run build:tests",\n',
        '+    "build:compiler": "hereby local",\n',
        '+    "build:tests": "hereby tests",\n',
        '+    "build:tests:notypecheck": "hereby tests --no-typecheck",\n',
        '+    "clean": "hereby clean",\n',
        '+    "gulp": "hereby",\n',
        '+    "lint": "hereby lint",\n',
        '+    "knip": "hereby knip",\n',
        '+    "format": "dprint fmt",\n',
        '+    "setup-hooks": "node scripts/link-hooks.mjs"\n',
        '+  },\n',
        '+  "browser": {\n',
        '+    "fs": false,\n',
        '+    "os": false,\n',
        '+    "path": false,\n',
        '+    "crypto": false,\n',
        '+    "buffer": false,\n',
        '+    "source-map-support": false,\n',
        '+    "inspector": false,\n',
        '+    "perf_hooks": false\n',
        '+  },\n',
        '+  "packageManager": "npm@8.19.4",\n',
        '+  "volta": {\n',
        '+    "node": "22.22.0",\n',
        '+    "npm": "8.19.4"\n',
        '+  },\n',
        '+  "imports": {\n',
        '+    "#review-producer": [\n',
        '+      "review-ancestor-producer",\n',
        '+      "./src/compiler/core.js"\n',
        '+    ]\n',
        '+  }\n',
        ' }\n',
        '--- /dev/null\n',
        '+++ b/node_modules/review-ancestor-producer/index.d.ts\n',
        '@@ -0,0 +1 @@\n',
        '+export declare function mapDefined<T, U>(array: readonly T[] | undefined, fn: (x: T, i: number) => U | undefined): U[];\n',
        '--- /dev/null\n',
        '+++ b/node_modules/review-ancestor-producer/index.js\n',
        '@@ -0,0 +1 @@\n',
        '+const result = []; exports.mapDefined = () => result;\n',
        '--- /dev/null\n',
        '+++ b/node_modules/review-ancestor-producer/package.json\n',
        '@@ -0,0 +1 @@\n',
        '+{"name":"review-ancestor-producer","main":"index.js","types":"index.d.ts"}\n',
        '\\ No newline at end of file\n',
    ].join(''),
    'package.json text drift',
    true,
);

patchRefusal(
    'ancestor star export refuses',
    'ancestor-star',
    [
        '--- a/tree/src/compiler/_namespaces/ts.ts\n',
        '+++ b/tree/src/compiler/_namespaces/ts.ts\n',
        '@@ -78,3 +78,5 @@\n',
        ' export { moduleSpecifiers };\r\n',
        ' import * as performance from "./ts.performance.js";\r\n',
        ' export { performance };\r\n',
        '+\r\n',
        '+export * from "review-ancestor-producer";\r\n',
        '--- /dev/null\n',
        '+++ b/node_modules/review-ancestor-producer/index.d.ts\n',
        '@@ -0,0 +1 @@\n',
        '+export declare function mapDefined<T, U>(array: readonly T[] | undefined, fn: (x: T, i: number) => U | undefined): U[];\n',
        '--- /dev/null\n',
        '+++ b/node_modules/review-ancestor-producer/index.js\n',
        '@@ -0,0 +1 @@\n',
        '+const result = []; exports.mapDefined = () => result;\n',
        '--- /dev/null\n',
        '+++ b/node_modules/review-ancestor-producer/package.json\n',
        '@@ -0,0 +1 @@\n',
        '+{"name":"review-ancestor-producer","main":"index.js","types":"index.d.ts"}\n',
        '\\ No newline at end of file\n',
    ].join(''),
    barrel + ' text drift',
    true,
);

row('non-relative specifier on the path refuses', () => {
    const drift = replace(before[barrel], 'export * from "../debug.js";', 'export * from "review-debug";');
    const sources = [
        [file, before[file]],
        [barrel, drift],
    ].map(([name, source]) => ts.createSourceFile(name, source, ts.ScriptTarget.Latest, true));
    assert.throws(() => requireRelativeSpecifiers(sources), {
        message: barrel + ': module specifier "review-debug" is not relative',
    });
});

row('top-level mapDefined declaration refuses', () => {
    withProjectCopy('top-level-mapDefined', (_directory, copy, readCopy) => {
        const source = before[file];
        const checker = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true);
        const owner = checker.statements.find(
            (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createTypeChecker',
        );
        assert(owner);
        const eol = source.includes('\r\n') ? '\r\n' : '\n';
        const declaration =
            'function mapDefined<T, U>(array: readonly T[] | undefined, ' +
            'mapFn: (x: T, i: number) => U | undefined): T[] { return []; }';
        const offset = owner.getStart(checker);
        fs.writeFileSync(path.join(copy, file), source.slice(0, offset) + declaration + eol + source.slice(offset));
        refuses(readCopy, file + ': top-level FunctionDeclaration declaration of mapDefined');
    });
});

process.exitCode = Number(failed > 0);
