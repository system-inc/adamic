'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require('typescript');

assert.equal(ts.version, '6.0.3');
const tree = process.argv[2];
assert(tree, 'usage: node trace-key-order.cjs APPLIED_TREE');
const ownRef = 'refs/stage3/99-zz-cli-hook-solution-builder-host';
function git(...args) {
    return execFileSync('git', ['-C', tree, ...args], { encoding: 'utf8' });
}
function snapshot(proposed) {
    return ownRef + (proposed ? '-after' : '-before');
}
function load(file, proposed) {
    return loadPath('src/compiler/' + file + '.ts', proposed);
}
function loadPath(name, proposed) {
    const content = git('show', snapshot(proposed) + ':' + name);
    const source = ts.createSourceFile(name, content, ts.ScriptTarget.Latest, true);
    assert.deepEqual(source.parseDiagnostics, []);
    return source;
}

function declaration(source, name) {
    const found = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === name && node.body,
    );
    assert.equal(found.length, 1, name);
    return found[0];
}

function read(node) {
    return node
        .getText()
        .replace(/^export /, '')
        .replaceAll('\r\n', '\n');
}

const twins = ['createDefaultSolutionBuilderWithWatchHost', 'createDefaultSolutionBuilderHost'];
function factory(api, name) {
    const text = read(declaration(api, name));
    // Instrument each return without changing the constructed literal's own keys.
    return text.replace(/return \{([\s\S]*?)^([ ]*)\};/gm, 'return captureHost({$1$2});');
}

function compile(proposed) {
    const cli = load('executeCommandLine', proposed);
    const api = load('tsbuildPublic', proposed);
    const declarations = [
        read(declaration(cli, 'performBuild')),
        read(declaration(cli, 'updateSolutionBuilderHost')),
        read(declaration(cli, 'updateCreateProgram')),
        ...twins.map((name) => factory(api, name)),
        read(declaration(load('watch', proposed), 'createWatchHost')),
        read(declaration(api, 'afterProgramDone')),
    ];
    const emitted = ts.transpileModule(declarations.join('\n'), {
        compilerOptions: { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.CommonJS },
        reportDiagnostics: true,
    });
    assert.deepEqual(emitted.diagnostics, []);
    return new vm.Script(
        '"use strict";\n' +
            emitted.outputText +
            '\n({performBuild, afterProgramDone, createDefaultSolutionBuilderWithWatchHost, createDefaultSolutionBuilderHost})',
    );
}

function run(script, watch, extendedDiagnostics, omitHook = false) {
    const calls = [];
    const observations = [];
    let windowOpen = false;
    let jsDocWrites = 0;
    const marker = {};
    const parsedProgram = {};
    const sys = {
        getModifiedTime() {},
        setModifiedTime() {},
        exit(code) {
            return code;
        },
    };
    const note = (name, receiver, ...args) => calls.push([name, receiver, ...args]);
    const program = {
        getProgram() {
            assert.equal(this, program);
            note('getProgram', 'program');
            return parsedProgram;
        },
        releaseProgram() {
            assert.equal(this, program);
            note('releaseProgram', 'program');
        },
    };
    let constructorHost, handedHost, constructedKeys, handoffKeys, functions;
    function makeBuilder(host) {
        assert.equal(this, undefined);
        assert.equal(host, handedHost);
        assert.equal(jsDocWrites, 1);
        assert.equal(host.jsDocParsingMode, 1);
        handoffKeys = Object.keys(host);
        note('builder handoff', 'undefined');
        return {
            build() {
                functions.afterProgramDone({ host }, program);
                return 0;
            },
        };
    }
    const globals = {
        sys,
        captureHost(host) {
            assert.equal(this, undefined);
            assert.equal(constructorHost, undefined);
            constructorHost = host;
            constructedKeys = Object.keys(host);
            note('construct host', 'undefined');
            windowOpen = true;
            function observe(operation, key) {
                if(windowOpen && (key === 'jsDocParsingMode' || operation === 'ownKeys'))
                    observations.push([operation, key]);
            }
            handedHost = new Proxy(host, {
                get(target, key, receiver) {
                    observe('get', key);
                    return Reflect.get(target, key, receiver);
                },
                has(target, key) {
                    observe('has', key);
                    return Reflect.has(target, key);
                },
                getOwnPropertyDescriptor(target, key) {
                    observe('getOwnPropertyDescriptor', key);
                    return Reflect.getOwnPropertyDescriptor(target, key);
                },
                ownKeys(target) {
                    observe('ownKeys');
                    return Reflect.ownKeys(target);
                },
                set(target, key, value) {
                    if(key === 'jsDocParsingMode') {
                        jsDocWrites++;
                        windowOpen = false;
                    }
                    return Reflect.set(target, key, value, target);
                },
            });
            return handedHost;
        },
        createDiagnosticReporter: () => () => {},
        updateReportDiagnostic: (_, reporter) => reporter,
        reportWatchModeWithoutSysSupport: () => false,
        shouldBePretty: () => false,
        createBuilderStatusReporter: () => () => {},
        createWatchStatusReporter: () => () => {},
        createReportErrorSummary: () => undefined,
        defaultJSDocParsingMode: 1,
        JSDocParsingMode: { ParseForTypeErrors: 1 },
        memoize: (f) => f,
        noop() {},
        returnNoopFileWatcher() {},
        returnUndefined() {},
        enableSolutionPerformance(system, options) {
            assert.equal(this, undefined);
            assert.equal(system, sys);
            assert.equal(options.extendedDiagnostics, extendedDiagnostics);
            assert.equal(constructorHost.jsDocParsingMode, 1);
            note('enableSolutionPerformance', 'undefined', 'sys', extendedDiagnostics);
            return extendedDiagnostics ? marker : undefined;
        },
        reportStatistics(system, received, performance) {
            assert.equal(this, undefined);
            assert.equal(system, sys);
            assert.equal(received, parsedProgram);
            assert.equal(performance, extendedDiagnostics ? marker : undefined);
            note(
                'reportStatistics',
                'undefined',
                'sys',
                'parsed program',
                extendedDiagnostics ? 'accumulator' : 'undefined',
            );
        },
        createSolutionBuilder: makeBuilder,
        createSolutionBuilderWithWatch: makeBuilder,
        reportSolutionBuilderTimes() {},
        dumpTracingLegend() {},
    };
    functions = script.runInNewContext(globals);
    if(omitHook) {
        functions[twins[watch ? 0 : 1]](sys);
        return constructedKeys;
    }
    functions.performBuild(
        sys,
        function(received) {
            assert.equal(this, undefined);
            assert.equal(received, program);
            note('cb', 'undefined', 'builder program');
        },
        { watch, extendedDiagnostics },
        undefined,
        ['tsconfig.json'],
        [],
    );
    return { constructedKeys, handoffKeys, calls, observations };
}

const stock = compile(false);
const proposed = compile(true);
let failures = 0;
function row(name, check) {
    try {
        check();
        console.log('PASS ' + name);
    }
    catch(error) {
        failures++;
        console.error('FAIL ' + name + ' ' + error.message);
    }
}
function descendants(node, predicate) {
    const matches = [];
    function visit(child) {
        if(predicate(child)) matches.push(child);
        ts.forEachChild(child, visit);
    }
    visit(node);
    return matches;
}
const hookKey = 'afterProgramEmitAndDiagnostics';
const mode = 'buildHost.jsDocParsingMode = defaultJSDocParsingMode;';
const updateCall = 'updateSolutionBuilderHost(sys, cb, buildHost, solutionPerformance);';
const performance = 'enableSolutionPerformance(sys, buildOptions)';
const originalWrite = declaration(load('executeCommandLine', false), 'updateSolutionBuilderHost').body.statements.at(
    -1,
);
assert(ts.isExpressionStatement(originalWrite) && ts.isBinaryExpression(originalWrite.expression));
assert.equal(read(originalWrite.expression.left), 'buildHost.' + hookKey);
const originalArrow = originalWrite.expression.right;
assert(ts.isArrowFunction(originalArrow));

function branchStatements(proposed, watch) {
    const body = declaration(load('executeCommandLine', proposed), 'performBuild').body.statements;
    if(!watch) return body;
    const branch = body.find((node) => ts.isIfStatement(node) && read(node.expression) === 'buildOptions.watch');
    assert(ts.isBlock(branch.thenStatement));
    return branch.thenStatement.statements;
}
function hostDeclaration(statements, name) {
    const matches = statements.filter(
        (node) =>
            ts.isVariableStatement(node) &&
            node.declarationList.declarations.some(
                (d) => d.initializer && ts.isCallExpression(d.initializer) && read(d.initializer.expression) === name,
            ),
    );
    assert.equal(matches.length, 1);
    return matches[0];
}
row('the updater no longer writes the hook', () => {
    const before = declaration(load('executeCommandLine', false), 'updateSolutionBuilderHost');
    const after = declaration(load('executeCommandLine', true), 'updateSolutionBuilderHost');
    assert.deepEqual(before.body.statements.slice(0, -1).map(read), after.body.statements.map(read));
    assert.deepEqual(after.body.statements.map(read), ['updateCreateProgram(sys, buildHost, /*isBuildMode*/ true);']);
});
for(const [index, name] of twins.entries()) {
    const watch = index === 0;
    const branch = watch ? 'watch' : 'non-watch';
    row('exact constructor and no-hook window ' + branch, () => {
        for(const proposed of [false, true]) {
            const statements = branchStatements(proposed, watch);
            const host = hostDeclaration(statements, name);
            const start = statements.indexOf(host);
            const setup =
                (watch || proposed ? 'solutionPerformance = ' : 'const solutionPerformance = ') + performance + ';';
            assert.deepEqual(statements.slice(start + 1, start + 4).map(read), [mode, setup, updateCall]);
            const tail = statements.slice(start + 4, start + (watch ? 7 : 5)).map(read);
            assert.deepEqual(
                tail,
                watch
                    ? [
                          'onWatchStatusChange = originalWatchStatus.onWatchStatusChange;',
                          'reportBuildStatistics = false;',
                          'builder = createSolutionBuilderWithWatch(buildHost, projects, buildOptions, watchOptions);',
                      ]
                    : ['const builder = createSolutionBuilder(buildHost, projects, buildOptions);'],
            );
            if(proposed) {
                const call = host.declarationList.declarations[0].initializer;
                assert.equal(call.arguments.length, 5);
                const arrow = call.arguments.at(-1);
                assert(ts.isArrowFunction(arrow));
                assert.deepEqual(arrow.body.statements.map(read), originalArrow.body.statements.map(read));
                assert.equal(descendants(arrow.body, (n) => n.kind === ts.SyntaxKind.ThisKeyword).length, 0);
                assert.equal(
                    statements.filter((n) => read(n) === 'let solutionPerformance: SolutionPerformance | undefined;')
                        .length,
                    1,
                );
                assert(
                    statements.findIndex(
                        (n) => read(n) === 'let solutionPerformance: SolutionPerformance | undefined;',
                    ) < start,
                );
                const scope = watch
                    ? statements
                    : statements.filter((n) => !ts.isIfStatement(n) || read(n.expression) !== 'buildOptions.watch');
                const assignments = scope.flatMap((n) =>
                    descendants(
                        n,
                        (child) =>
                            ts.isBinaryExpression(child) &&
                            child.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
                            read(child.left) === 'solutionPerformance',
                    ),
                );
                assert.deepEqual(assignments.map(read), ['solutionPerformance = ' + performance]);
            }
        }
    });
    row('conditional literal owns exactly the two tail keys ' + branch, () => {
        const before = declaration(load('tsbuildPublic', false), name);
        const after = declaration(load('tsbuildPublic', true), name);
        assert(ts.getJSDocTags(after).some((tag) => tag.tagName.text === 'internal'));
        assert.deepEqual(after.parameters.slice(0, -1).map(read), before.parameters.map(read));
        assert.equal(
            read(after.parameters.at(-1)),
            hookKey + '?: (program: EmitAndSemanticDiagnosticsBuilderProgram) => void',
        );
        const fallback = after.body.statements.at(-1);
        const branchNode = after.body.statements.at(-2);
        assert(ts.isIfStatement(branchNode) && ts.isBlock(branchNode.thenStatement));
        assert.equal(read(branchNode.expression), hookKey + ' !== undefined');
        assert.deepEqual(after.body.statements.slice(0, -2).map(read), before.body.statements.slice(0, -1).map(read));
        assert.equal(read(fallback), read(before.body.statements.at(-1)));
        const returns = branchNode.thenStatement.statements;
        assert.equal(returns.length, 1);
        assert(ts.isReturnStatement(returns[0]) && ts.isObjectLiteralExpression(returns[0].expression));
        assert.deepEqual(returns[0].expression.properties.map(read), [
            ...fallback.expression.properties.map(read),
            'jsDocParsingMode: JSDocParsingMode.ParseForTypeErrors',
            hookKey,
        ]);
    });
}
row('the four internal twins have only their pinned CLI calls', () => {
    const names = [
        ...twins,
        'createDefaultWatchCompilerHostOfConfigFile',
        'createDefaultWatchCompilerHostOfFilesAndCompilerOptions',
    ];
    for(const proposed of [false, true]) {
        const paths = git('grep', '-l', '-E', names.join('|'), snapshot(proposed), '--', 'src').trim().split('\n');
        const calls = [];
        for(const entry of paths) {
            const file = entry.slice(entry.indexOf(':') + 1);
            const source = loadPath(file, proposed);
            for(const identifier of descendants(source, (n) => ts.isIdentifier(n) && names.includes(n.text))) {
                const parent = identifier.parent;
                if(ts.isFunctionDeclaration(parent) && parent.name === identifier) {
                    assert(
                        ts.getJSDocTags(parent).some((tag) => tag.tagName.text === 'internal'),
                        identifier.text,
                    );
                }
                else if(ts.isImportSpecifier(parent) && parent.name === identifier && !parent.propertyName) {
                    assert.equal(file, 'src/compiler/executeCommandLine.ts');
                }
                else {
                    assert(
                        ts.isCallExpression(parent) && parent.expression === identifier,
                        identifier.text + ' escapes its direct call',
                    );
                }
            }
            for(const call of descendants(
                source,
                (n) => ts.isCallExpression(n) && names.includes(read(n.expression)),
            )) {
                let owner = call.parent;
                while(owner && !ts.isFunctionDeclaration(owner)) owner = owner.parent;
                calls.push([file, owner?.name?.text, read(call.expression)]);
            }
        }
        assert.deepEqual(
            calls.sort(),
            [
                ['src/compiler/executeCommandLine.ts', 'performBuild', twins[0]],
                ['src/compiler/executeCommandLine.ts', 'performBuild', twins[1]],
                ['src/compiler/executeCommandLine.ts', 'createWatchOfConfigFile', names[2]],
                ['src/compiler/executeCommandLine.ts', 'createWatchOfFilesAndCompilerOptions', names[3]],
            ].sort(),
        );
    }
});
row('public declarations, declaration baseline and other source bytes are unchanged', () => {
    const expected = ['src/compiler/executeCommandLine.ts', 'src/compiler/tsbuildPublic.ts'];
    assert.deepEqual(git('diff', '--name-only', snapshot(false), snapshot(true)).trim().split('\n'), expected);
    const declarationBaseline = 'tests/baselines/reference/api/typescript.d.ts';
    assert.equal(
        git('rev-parse', snapshot(false) + ':' + declarationBaseline),
        git('rev-parse', snapshot(true) + ':' + declarationBaseline),
    );
    for(const [file, allowed] of [
        ['executeCommandLine', ['performBuild', 'updateSolutionBuilderHost']],
        ['tsbuildPublic', twins],
    ]) {
        const unchanged = (proposed) =>
            load(file, proposed)
                .statements.filter((n) => !ts.isFunctionDeclaration(n) || !allowed.includes(n.name?.text))
                .map((n) => {
                    const text = n.getFullText();
                    return proposed && file === 'tsbuildPublic' && ts.isImportDeclaration(n)
                        ? text.replace(/^    JSDocParsingMode,\r?\n/m, '')
                        : text;
                });
        assert.deepEqual(unchanged(true), unchanged(false));
        if(file === 'executeCommandLine') {
            for(const name of allowed) {
                const owner = declaration(load(file, true), name);
                assert(!owner.modifiers?.some((n) => n.kind === ts.SyntaxKind.ExportKeyword));
            }
        }
    }
});
for(const watch of [true, false]) {
    const branch = watch ? 'watch' : 'non-watch';
    row('omitting the hook preserves construction keys ' + branch, () => {
        const before = run(stock, watch, false, true);
        const after = run(proposed, watch, false, true);
        assert.deepEqual(after, before);
        assert(!after.includes('jsDocParsingMode') && !after.includes('afterProgramEmitAndDiagnostics'));
    });
    for(const extendedDiagnostics of [false, true]) {
        const label = branch + ' extendedDiagnostics=' + extendedDiagnostics;
        const before = run(stock, watch, extendedDiagnostics);
        const after = run(proposed, watch, extendedDiagnostics);
        row('hook call trace ' + label, () => {
            assert.deepEqual(after.calls, before.calls);
            assert.equal(before.calls.filter((call) => call[0] === 'reportStatistics').length, 1);
            assert.equal(before.calls.filter((call) => call[0] === 'cb').length, 1);
            console.log('TRACE calls ' + label + ' ' + JSON.stringify(before.calls));
        });
        row('no early jsDocParsingMode observation ' + label, () => {
            assert.deepEqual(before.observations, []);
            assert.deepEqual(after.observations, []);
            console.log('TRACE observation ' + label + ' stock=[] adapted=[]');
        });
        row('handoff key order ' + label, () => {
            console.log('TRACE stock keys ' + label + ' ' + JSON.stringify(before.handoffKeys));
            console.log('TRACE adapted keys ' + label + ' ' + JSON.stringify(after.handoffKeys));
            assert.deepEqual(after.handoffKeys, before.handoffKeys);
            assert.deepEqual(after.handoffKeys.slice(-2), ['jsDocParsingMode', 'afterProgramEmitAndDiagnostics']);
        });
    }
}
process.exitCode = failures ? 1 : 0;
