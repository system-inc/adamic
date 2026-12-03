'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require('../../api/node_modules/typescript');
const { callers, cli, normalize, owner, parse, pin, twins, walk, wrapper } = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
const tree = process.argv[2];
const ref = 'refs/stage3/99-zz-cli-hook-watch-compilation-host';
const git = (...args) => execFileSync('git', ['-C', tree, ...args], { encoding: 'utf8' });
const read = (phase, file) => git('show', ref + '-' + phase + ':' + file);
const compiler = (phase, file) => parse(file, read(phase, 'src/compiler/' + file));
const before = { cli: compiler('before', cli), watch: compiler('before', 'watch.ts') };
const after = { cli: compiler('after', cli), watch: compiler('after', 'watch.ts') };
const setup = 'updateWatchCompilationHost';
const text = (node) => normalize(node.getText());
const twinHost = (node) => node.body.statements.at(-3).declarationList.declarations[0].initializer;
const hook = (node) => twinHost(node).properties.find((property) => property.name.getText() === 'afterProgramCreate');
const hostCall = (node) => node.body.statements[0].declarationList.declarations[0].initializer;
const wrapperArrows = callers.map((name) => hostCall(owner(after.cli, name)).arguments[1].body);
let failed = 0;

function row(name, check) {
    try {
        check();
        console.log('PASS ' + name);
    }
    catch(error) {
        failed++;
        console.error('FAIL ' + name + '\n' + error.message);
    }
}

row('stock window pinned and deferred factory setup unchanged', () => {
    pin(before.cli, cli);
    pin(before.watch, 'watch.ts');
    const oldSetup = owner(before.cli, setup);
    assert.equal(walk(after.cli, (node) => ts.isFunctionDeclaration(node) && node.name?.text === setup).length, 0);
    assert.equal(text(owner(after.cli, 'updateCreateProgram')), text(owner(before.cli, 'updateCreateProgram')));
    for(const name of callers) {
        const stock = owner(before.cli, name).body.statements;
        const adapted = owner(after.cli, name).body.statements;
        assert.equal(text(stock[1]), 'updateWatchCompilationHost(system, cb, watchCompilerHost);');
        assert.deepEqual(
            adapted.slice(1, 3).map(text),
            oldSetup.body.statements
                .slice(0, 2)
                .map(text)
                .map((value) => value.replace('updateCreateProgram(sys,', 'updateCreateProgram(system,')),
        );
        assert.deepEqual(adapted.slice(3).map(text), stock.slice(2).map(text));
        const oldCall = hostCall(owner(before.cli, name));
        const newCall = hostCall(owner(after.cli, name));
        assert.equal(text(newCall.expression), text(oldCall.expression));
        assert.equal(newCall.arguments.length, 2);
        assert.equal(text(newCall.arguments[0]), text(oldCall.arguments[0]));
        assert(ts.isArrowFunction(newCall.arguments[1]));
    }
});

row('own hook occupies its old slot and receives the original exactly once', () => {
    const oldWrite = 'watchCompilerHost.afterProgramCreate';
    assert.equal(walk(after.cli, (node) => ts.isBinaryExpression(node) && text(node.left) === oldWrite).length, 0);
    for(const name of twins) {
        const stock = owner(before.watch, name);
        const adapted = owner(after.watch, name);
        assert.deepEqual(adapted.parameters.slice(0, 1).map(text), stock.parameters.map(text));
        assert.equal(adapted.parameters.length, 2);
        assert(adapted.parameters[1].questionToken);
        assert.deepEqual(
            twinHost(adapted).properties.map((node) => text(node.name)),
            twinHost(stock).properties.map((node) => text(node.name)),
        );
        assert.deepEqual(
            twinHost(adapted)
                .properties.filter((node) => node !== hook(adapted))
                .map(text),
            twinHost(stock)
                .properties.filter((node) => node !== hook(stock))
                .map(text),
        );
        assert.equal(text(hook(adapted).initializer), 'afterProgramCreateCallback');
        assert.equal(
            text(adapted.body.statements.at(-4)),
            'const afterProgramCreateCallback = wrapAfterProgramCreate ? wrapAfterProgramCreate(afterProgramCreate) : afterProgramCreate;',
        );
        assert.deepEqual(adapted.body.statements.slice(0, -5).map(text), stock.body.statements.slice(0, -3).map(text));
        assert.deepEqual(adapted.body.statements.slice(-2).map(text), stock.body.statements.slice(-2).map(text));
        const original = adapted.body.statements.at(-5).declarationList.declarations[0].initializer;
        assert(ts.isArrowFunction(original));
        const indentation = (node) => text(node).replace(/^ +/gm, '');
        assert.equal(indentation(original.body), indentation(hook(stock).initializer.body));
    }
});

row('saved hook call stays first, bare, and the wrapper reads no this', () => {
    const old = wrapper(owner(before.cli, setup));
    for(const arrow of wrapperArrows) {
        assert(ts.isArrowFunction(arrow));
        assert.deepEqual(
            arrow.body.statements.map(text),
            old.body.statements
                .map(text)
                .map((value) => value.replace('reportStatistics(sys,', 'reportStatistics(system,')),
        );
    }
    for(const arrow of [old, ...wrapperArrows]) {
        assert.equal(walk(arrow, (node) => node.kind === ts.SyntaxKind.ThisKeyword).length, 0);
    }
});

row('file bytes outside the authorized declarations and public declaration fixture are unchanged', () => {
    assert.equal(
        git('diff', '--name-only', ref + '-before', ref + '-after'),
        'src/compiler/executeCommandLine.ts\nsrc/compiler/watch.ts\n',
    );
    function masked(source, names) {
        const edits = names.map((name) => owner(source, name)).sort((a, b) => b.pos - a.pos);
        let body = source.text;
        for(const node of edits) body = body.slice(0, node.getStart()) + body.slice(node.end);
        return body;
    }
    const oldCli = masked(before.cli, [setup, ...callers]);
    const newCli = masked(after.cli, callers);
    const extra = before.cli.text.includes('\r\n') ? '\r\n\r\n' : '\n\n';
    const start = owner(before.cli, setup).getStart();
    assert.equal(newCli, oldCli.slice(0, start) + oldCli.slice(start + extra.length));
    assert.equal(masked(after.watch, twins), masked(before.watch, twins));
    for(const file of [
        'src/compiler/tsbuildPublic.ts',
        'src/compiler/watchPublic.ts',
        'tests/baselines/reference/api/typescript.d.ts',
    ]) {
        assert.equal(read('after', file), read('before', file), file);
    }
});

row('all four twins remain internal with exactly their CLI callers', () => {
    const builds = ['createDefaultSolutionBuilderHost', 'createDefaultSolutionBuilderWithWatchHost'];
    const names = [...twins, ...builds];
    for(const phase of ['before', 'after']) {
        const snapshot = ref + '-' + phase;
        const hits = git('grep', '-l', '-E', names.join('|'), snapshot, '--', 'src').trim().split('\n');
        const calls = [];
        for(const hit of hits) {
            const filename = hit.slice(snapshot.length + 1);
            const source = parse(filename, read(phase, filename));
            for(const node of walk(source, (node) => ts.isIdentifier(node) && names.includes(node.text))) {
                const parent = node.parent;
                if(ts.isImportSpecifier(parent) && filename.endsWith('/' + cli)) continue;
                if(ts.isFunctionDeclaration(parent) && parent.name === node) {
                    assert(
                        ts.getJSDocTags(parent).some((tag) => tag.tagName.text === 'internal'),
                        node.text,
                    );
                    continue;
                }
                assert(ts.isCallExpression(parent) && parent.expression === node, 'escaped twin ' + node.text);
                let enclosing = parent;
                while(!ts.isFunctionDeclaration(enclosing)) enclosing = enclosing.parent;
                calls.push([filename, node.text, enclosing.name.text]);
            }
        }
        assert.deepEqual(
            calls.sort(),
            names.map((name, index) => ['src/compiler/' + cli, name, callers[index] ?? 'performBuild']).sort(),
        );
    }
});

// Retain each actual read as the observer's argument, including an unused
// extra read. The saved function is instrumented on both sides.
function observe(context) {
    const f = context.factory;
    const invoke = (name, node) => f.createCallExpression(f.createIdentifier(name), undefined, [node]);
    function visit(node) {
        if(
            ts.isPropertyAccessExpression(node) &&
            node.expression.getText() === 'watchCompilerHostView' &&
            node.name.text === 'afterProgramCreate'
        )
            return invoke('readOriginal', node);
        if(
            ts.isPropertyAssignment(node) &&
            node.name.getText() === 'afterProgramCreate' &&
            ts.isArrowFunction(node.initializer)
        ) {
            return f.updatePropertyAssignment(node, node.name, invoke('captureOriginal', node.initializer));
        }
        if(
            ts.isVariableDeclaration(node) &&
            node.name.getText() === 'afterProgramCreate' &&
            ts.isArrowFunction(node.initializer)
        ) {
            return f.updateVariableDeclaration(
                node,
                node.name,
                node.exclamationToken,
                node.type,
                invoke('captureOriginal', node.initializer),
            );
        }
        if(ts.isVariableDeclaration(node) && node.name.getText() === 'afterProgramCreateCallback') {
            function readBinding(child) {
                if(ts.isIdentifier(child) && child.text === 'afterProgramCreate') return invoke('readOriginal', child);
                return ts.visitEachChild(child, readBinding, context);
            }
            return f.updateVariableDeclaration(
                node,
                node.name,
                node.exclamationToken,
                node.type,
                ts.visitNode(node.initializer, readBinding),
            );
        }
        return ts.visitEachChild(node, visit, context);
    }
    return (root) => ts.visitNode(root, visit);
}

function compile(snapshot, index, adapted) {
    const name = twins[index];
    const twin = text(owner(snapshot.watch, name)).replace('export function ' + name, 'function buildHost');
    const declarations = [callers[index], ...(!adapted ? [setup] : []), 'updateCreateProgram'];
    const source = [twin, ...declarations.map((name) => text(owner(snapshot.cli, name)))].join('\n');
    const emitted = ts.transpileModule(source, {
        compilerOptions: { target: ts.ScriptTarget.ES2024, module: ts.ModuleKind.CommonJS },
        reportDiagnostics: true,
        transformers: { before: [observe] },
    });
    assert.deepEqual(emitted.diagnostics, []);
    return new vm.Script('"use strict";\n' + emitted.outputText + '\n({ buildHost, cli: ' + callers[index] + ' })');
}

function execute(script, index, throws) {
    const system = { newLine: '\n' };
    const options = { pretty: false };
    const diagnostic = { code: 6194 };
    const program = {};
    const error = new Error('reporter sentinel');
    const config = { options: { configFilePath: 'tsconfig.json' } };
    const cache = new Map();
    const events = [];
    const lifecycle = [];
    const keys = [];
    const reads = [];
    let original;
    let host;
    let constructing = false;
    let delivered = false;
    const builder = { getCompilerOptions: () => options, getProgram: () => program };
    function reporter(...args) {
        assert.equal(delivered, true);
        assert.equal(this, host);
        assert.equal(args.length, 4);
        [diagnostic, '\n', options, 2].forEach((value, i) => assert.equal(args[i], value));
        events.push(['reporter', args, 'host']);
        if(throws) throw error;
    }
    const globals = {
        captureOriginal(value) {
            assert.equal(original, undefined);
            original = new Proxy(value, {
                apply(target, receiver, args) {
                    assert.equal(delivered, true);
                    assert.equal(receiver, undefined);
                    assert.equal(args.length, 1);
                    assert.equal(args[0], builder);
                    events.push(['original', ['builder'], 'undefined']);
                    return Reflect.apply(target, receiver, args);
                },
            });
            return original;
        },
        readOriginal(value) {
            assert.equal(value, original);
            reads.push(constructing ? 'construction' : 'after construction');
            return value;
        },
        createWatchStatusReporter: () => reporter,
        createDiagnosticReporter: () => () => {},
        memoize: (value) => value,
        createWatchHost(sys, statusReporter) {
            assert.equal(sys, system);
            assert.equal(statusReporter, reporter);
            return { onWatchStatusChange: statusReporter };
        },
        defaultJSDocParsingMode: 7,
        getNewLineCharacter: (value) => {
            assert.equal(value, options);
            return '\n';
        },
        emitFilesAndReportErrors(value, report, write, summary) {
            assert.equal(value, builder);
            summary(2);
        },
        getWatchErrorSummaryDiagnosticMessage: (count) => {
            assert.equal(count, 2);
            return 'summary';
        },
        createCompilerDiagnostic(message, count) {
            assert.deepEqual([message, count], ['summary', 2]);
            return diagnostic;
        },
        reportStatistics(...args) {
            assert.equal(args.length, 3);
            [system, program, undefined].forEach((value, i) => assert.equal(args[i], value));
            events.push(['statistics', ['system', 'program', 'undefined']]);
        },
        createWatchProgram(value) {
            assert.equal(value, host);
            assert.equal(value.onWatchStatusChange, reporter);
            assert.equal(value.jsDocParsingMode, 7);
            if(index === 0) {
                assert.equal(value.configFileParsingResult, config);
                assert.equal(value.extendedConfigCache, cache);
            }
            keys.push(Object.keys(value));
            lifecycle.push('watch program');
            assert.equal(events.length, 0);
            delivered = true;
            return value;
        },
    };
    const context = vm.createContext(globals);
    const run = script.runInContext(context);
    globals[twins[index]] = (...args) => {
        lifecycle.push('construct');
        constructing = true;
        host = run.buildHost(...args);
        constructing = false;
        keys.push(Object.keys(host));
        lifecycle.push('constructed');
        return host;
    };
    const cb = (value) => {
        assert.equal(value, builder);
        events.push(['callback', ['builder']]);
    };
    const result =
        index === 0
            ? run.cli(system, cb, undefined, config, {}, undefined, cache)
            : run.cli(system, cb, undefined, ['main.ts'], options, undefined);
    assert.equal(result, host);
    const call = () => host.afterProgramCreate(builder);
    if(throws) assert.throws(call, (value) => value === error);
    else call();
    return { reads, events, keys, lifecycle };
}

for(const [index, caller] of callers.entries()) {
    const stock = compile(before, index, false);
    const adapted = compile(after, index, true);
    row(caller + ' trace preserves key order at construction and handoff', () => {
        const a = execute(stock, index, false);
        const b = execute(adapted, index, false);
        console.log('TRACE stock keys ' + JSON.stringify(a.keys));
        console.log('TRACE adapted keys ' + JSON.stringify(b.keys));
        assert.deepEqual(b.keys, a.keys);
        assert.deepEqual(b.lifecycle, a.lifecycle);
    });
    for(const throws of [false, true]) {
        row(
            caller +
                (throws ? ' trace propagates reporter error' : ' trace records one original read and ordered calls'),
            () => {
                const a = execute(stock, index, throws);
                const b = execute(adapted, index, throws);
                assert.deepEqual(a.reads, ['after construction']);
                assert.deepEqual(b.reads, ['construction']);
                assert.deepEqual(b.events, a.events);
                assert.deepEqual(
                    a.events.map((event) => event[0]),
                    throws ? ['original', 'reporter'] : ['original', 'reporter', 'statistics', 'callback'],
                );
                console.log('TRACE ' + caller + (throws ? ' throws ' : ' returns ') + JSON.stringify(a.events));
            },
        );
    }
}
process.exitCode = Number(failed !== 0);
