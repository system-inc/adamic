'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const { createRequire } = require('node:module');
const os = require('node:os');
const path = require('node:path');
const vm = require('node:vm');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { plan } = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs <applied tree>');
const tree = path.resolve(process.argv[2]);
const file = 'src/compiler/checker.ts';
const ref = 'refs/stage3/99-seats-candidate-arrays-6xwsjdh';
const show = (side) =>
    execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${file}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
const before = show('before');
const after = show('after');
const cache = 'runWithoutResolvedSignatureCaching';
const completions = 'getCandidateSignaturesForStringLiteralCompletions';
const edits = [
    [
        'cachedResolvedSignatures',
        cache,
        'const cachedResolvedSignatures = [];',
        'const cachedResolvedSignatures: (readonly [NodeLinksShape, Signature | undefined])[] = [];',
    ],
    [
        'cachedTypes',
        cache,
        'const cachedTypes = [];',
        'const cachedTypes: (readonly [SymbolLinksShape, Type | undefined])[] = [];',
    ],
    ['candidate reset', completions, 'candidates.length = 0;', 'candidates.splice(0);'],
];

let failures = 0;
function row(name, check) {
    try {
        const details = check();
        console.log('PASS ' + name + (typeof details === 'string' ? ' ' + details : ''));
    }
    catch(error) {
        console.error('FAIL ' + name + ': ' + error.message);
        failures++;
    }
}

function parse(text, name = file, kind = ts.ScriptKind.TS) {
    const source = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true, kind);
    assert.equal(source.parseDiagnostics.length, 0, name + ' syntax');
    return source;
}

function one(nodes, label) {
    assert.equal(nodes.length, 1, label);
    return nodes[0];
}

function named(statements, name) {
    return one(
        statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name),
        name,
    );
}

function owner(text, name) {
    const source = parse(text);
    const factory = named(source.statements, 'createTypeChecker');
    return named(factory.body.statements, name).getText(source);
}

function replaceOnce(text, original, revised) {
    assert.equal(text.split(original).length, 2, 'expected one original');
    return text.replace(original, () => revised);
}

function expectedOutput(text, selected = edits) {
    for(const [, name, original, revised] of selected) {
        const outer = owner(text, name);
        text = replaceOnce(text, outer, replaceOnce(outer, original, revised));
    }
    return text;
}

const emit = (text) =>
    ts.transpileModule(text, {
        fileName: file,
        compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
    }).outputText;

for(const [label, name, original, revised] of edits) {
    row(label + ' statement', () => {
        assert.equal(owner(before, name).split(original).length, 2, 'before occurrences');
        assert.equal(owner(after, name).split(revised).length, 2, 'after occurrences');
    });
}

row('only specified replacements with CRLF', () => {
    assert(before.includes('\r\n') && !/(?<!\r)\n/.test(before));
    assert(after.includes('\r\n') && !/(?<!\r)\n/.test(after));
    assert(expectedOutput(before) === after, 'unexpected snapshot bytes');
});
row('replay before', () => {
    const planned = plan(before);
    assert(planned === expectedOutput(before) && planned === after, 'planner output differs');
});
row('idempotent after', () => assert(plan(after) === after, 'replay changed output'));
row('cache owner JavaScript identical', () =>
    assert(emit(owner(before, cache)) === emit(owner(after, cache)), 'cache JavaScript differs'),
);
row('only reset changes JavaScript', () => {
    const [, , original, revised] = edits[2];
    assert(replaceOnce(emit(before), original, revised) === emit(after), 'unexpected JavaScript bytes');
});

function normalMode(snapshot) {
    const source = parse(snapshot);
    const mode = one(
        source.statements.filter((node) => ts.isEnumDeclaration(node) && node.name.text === 'CheckMode'),
        'CheckMode',
    );
    const normal = one(
        mode.members.filter((node) => node.name.getText(source) === 'Normal'),
        'CheckMode.Normal',
    );
    assert(normal.initializer && ts.isNumericLiteral(normal.initializer));
    return Number(normal.initializer.text);
}

function recordPasses(snapshot) {
    const records = [];
    const options = [{ id: 'first' }, { id: 'second' }];
    const editingArgument = {};
    const call = {};
    const normal = normalMode(snapshot);
    function runWithInferenceBlockedFromSourceNode(argument, callback) {
        assert(argument === editingArgument);
        return callback();
    }
    function runWithoutResolvedSignatureCaching(argument, callback) {
        assert(argument === editingArgument);
        return callback();
    }
    function getResolvedSignatureWorker(node, array, argumentCount, mode) {
        assert(node === call);
        assert(argumentCount === undefined);
        assert(mode === normal);
        records.push({ array, length: array.length });
        array.push(options[0], options[1]);
    }
    const context = {
        runWithInferenceBlockedFromSourceNode,
        runWithoutResolvedSignatureCaching,
        getResolvedSignatureWorker,
        arrayFrom: ts.arrayFrom,
        CheckMode: { Normal: normal },
        call,
        editingArgument,
    };
    const returned = vm.runInNewContext(
        emit(owner(snapshot, completions)) + '\n' + completions + '(call, editingArgument);',
        context,
    );
    assert.equal(records.length, 2);
    return { records, options, returned };
}

let passes;
function witness() {
    passes ??= [recordPasses(before), recordPasses(after)];
    return passes;
}
row('both passes keep candidate array identity', () => {
    for(const { records } of witness()) assert(records[0].array === records[1].array);
});
row('second pass enters with an empty candidate array', () => {
    for(const [index, { records }] of witness().entries()) {
        assert.equal(records[0].length, 0, 'first pass');
        assert.equal(records[1].length, 0, index === 0 ? 'stock second pass' : 'adapted second pass');
    }
});
row('pass witness returns candidates in order', () => {
    for(const { returned, options } of witness()) {
        assert.equal(returned.length, options.length);
        assert(returned.every((candidate, index) => candidate === options[index]));
    }
});

function resetIn(ownerNode) {
    return one(
        ownerNode.body.statements.filter((stmt) => {
            if(!ts.isExpressionStatement(stmt)) return false;
            const expr = stmt.expression;
            const target = ts.isBinaryExpression(expr) ? expr.left : ts.isCallExpression(expr) ? expr.expression : expr;
            return (
                ts.isPropertyAccessExpression(target) &&
                target.expression.getText() === 'candidates' &&
                (target.name.text === 'length' || target.name.text === 'splice')
            );
        }),
        'array reset statement',
    );
}

function bundleOwner(source) {
    const matches = [];
    function visit(node) {
        if(ts.isFunctionDeclaration(node) && node.name?.text === completions) matches.push(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
    return one(matches, 'stock bundle completion owner');
}

function loadStock(code, bundlePath) {
    const module = { exports: {} };
    vm.runInNewContext(
        code,
        {
            module,
            exports: module.exports,
            require: createRequire(bundlePath),
            __filename: bundlePath,
            __dirname: path.dirname(bundlePath),
            process,
            console,
            Buffer,
            setTimeout,
            clearTimeout,
        },
        { filename: bundlePath },
    );
    assert.equal(module.exports.version, '6.0.3');
    return module.exports;
}

const programText = [
    'declare function choose(x: "amber" | "blue"): 1;',
    'declare function choose(x: "coral" | "dune"): 2;',
    'const invalid = 17;',
    'choose("");',
    'invalid("");',
].join('\n');

function inspect(tsc) {
    const input = '/cases.ts';
    const host = {
        getCompilationSettings: () => ({ noLib: true }),
        getScriptFileNames: () => [input],
        getScriptVersion: () => '0',
        getScriptSnapshot: (name) => (name === input ? tsc.ScriptSnapshot.fromString(programText) : undefined),
        getCurrentDirectory: () => '/',
        getDefaultLibFileName: () => '/lib.d.ts',
        fileExists: (name) => name === input,
        readFile: (name) => (name === input ? programText : undefined),
    };
    function result(action) {
        try {
            return [0, action()];
        }
        catch(error) {
            return [1, error.constructor.name, error.message];
        }
    }
    const service = tsc.createLanguageService(host);
    const program = service.getProgram();
    const source = program.getSourceFile(input);
    const checker = program.getTypeChecker();
    return source.statements.filter(tsc.isExpressionStatement).map((stmt) => {
        const call = stmt.expression;
        assert(tsc.isCallExpression(call));
        const arg = call.arguments[0];
        const entries = result(() => {
            const completion = service.getCompletionsAtPosition(input, arg.getStart(source) + 1, {});
            return completion?.entries.map((entry) => [entry.name, entry.kind, entry.sortText]) ?? [];
        });
        const signatures = result(() =>
            checker
                .getCandidateSignaturesForStringLiteralCompletions(call, arg)
                .map((s) => checker.signatureToString(s)),
        );
        return [entries, signatures];
    });
}

let bundles;
function bundleWitness() {
    if(bundles) return bundles;
    const packageName = process.env.CENSUS_TYPESCRIPT || 'typescript';
    const bundlePath = require.resolve(packageName);
    const bundle = fs.readFileSync(bundlePath, 'utf8');
    const bundleSource = parse(bundle, bundlePath, ts.ScriptKind.JS);
    const reset = resetIn(bundleOwner(bundleSource));
    assert.equal(reset.getText(bundleSource), 'candidates.length = 0;');
    const snapshot = parse(after);
    const factory = named(snapshot.statements, 'createTypeChecker');
    const replacement = resetIn(named(factory.body.statements, completions)).getText(snapshot);
    const adapted = bundle.slice(0, reset.getStart(bundleSource)) + replacement + bundle.slice(reset.end);
    bundles = [inspect(loadStock(bundle, bundlePath)), inspect(loadStock(adapted, bundlePath))];
    return bundles;
}
for(const [index, label] of ['overloaded call', 'non-callable value'].entries()) {
    row('stock bundle ' + label, () => {
        const [stock, adapted] = bundleWitness().map((results) => results[index]);
        assert.equal(stock[0][0], 0, 'stock completions threw');
        assert.equal(stock[1][0], 0, 'stock signatures threw');
        assert.equal(stock[0][1].length, index === 0 ? 4 : 0);
        assert.equal(stock[1][1].length, index === 0 ? 2 : 0);
        assert.equal(JSON.stringify(adapted), JSON.stringify(stock), 'completion or signature result differs');
        return JSON.stringify(stock);
    });
}

row('duplicate cachedTypes declaration refuses', () => {
    const outer = owner(before, cache);
    const start = outer.indexOf('{');
    const changed = outer.slice(0, start + 1) + '\r\n        const cachedTypes = [];' + outer.slice(start + 1);
    assert.throws(() => plan(replaceOnce(before, outer, changed)), /cachedTypes declaration: expected one match/);
});
row('extra cachedResolvedSignatures reference refuses', () => {
    const original = 'const cachedResolvedSignatures = [];';
    assert.throws(
        () => plan(replaceOnce(before, original, original + '\r\n            void cachedResolvedSignatures;')),
        /cachedResolvedSignatures: expected two references/,
    );
});
row('second candidates length write refuses', () => {
    const original = 'candidates.length = 0;';
    assert.throws(
        () => plan(replaceOnce(before, original, original + '\r\n        ' + original)),
        /candidates: expected five references/,
    );
});
row('missing NodeLinksShape alias refuses', () =>
    assert.throws(
        () => plan(replaceOnce(before, 'type NodeLinks as NodeLinksShape', 'type NodeLinks')),
        /NodeLinksShape import: expected one match/,
    ),
);
row('one annotated cache refuses', () =>
    assert.throws(() => plan(expectedOutput(before, edits.slice(0, 1))), /partly adapted input/),
);
row('one adapted site refuses', () =>
    assert.throws(() => plan(expectedOutput(before, edits.slice(0, 2))), /partly adapted input/),
);
row('mixed line endings refuse', () =>
    assert.throws(() => plan(before.replace('\r\n', '\n')), /src\/compiler\/checker\.ts: mixed line endings/),
);

const mixedLineEndings = /src\/compiler\/checker\.ts: mixed line endings/;
row('bare CR before planning refuses', () => assert.throws(() => plan(before + '\r'), mixedLineEndings));
row('bare CR replay planning refuses', () => assert.throws(() => plan(after + '\r'), mixedLineEndings));

function checkCli(snapshot, refuses) {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'candidate-arrays-'));
    const src = path.join(scratch, 'src');
    const compiler = path.join(src, 'compiler');
    const input = path.join(scratch, file);
    try {
        fs.mkdirSync(src);
        fs.mkdirSync(compiler);
        const original = Buffer.from(snapshot);
        fs.writeFileSync(input, original);
        const mtime = fs.statSync(input, { bigint: true }).mtimeNs;
        const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), scratch], {
            encoding: 'utf8',
            timeout: 120000,
            killSignal: 'SIGKILL',
        });
        assert.ifError(result.error);
        assert.equal(result.signal, null);
        assert.equal(typeof result.status, 'number');
        if(refuses) {
            assert.notEqual(result.status, 0, 'expected CLI refusal');
            assert.match(result.stderr, mixedLineEndings);
        }
        else {
            assert.equal(result.status, 0, result.stderr);
        }
        assert(fs.readFileSync(input).equals(original), 'CLI changed bytes');
        assert.equal(fs.statSync(input, { bigint: true }).mtimeNs, mtime, 'CLI changed mtimeNs');
    }
    finally {
        if(fs.existsSync(input)) fs.unlinkSync(input);
        if(fs.existsSync(compiler)) fs.rmdirSync(compiler);
        if(fs.existsSync(src)) fs.rmdirSync(src);
        fs.rmdirSync(scratch);
    }
}

row('bare CR before CLI refuses without writing', () => checkCli(before + '\r', true));
row('bare CR replay CLI refuses without writing', () => checkCli(after + '\r', true));
row('ordinary CRLF CLI replay keeps bytes and mtime', () => checkCli(after, false));

process.exitCode = failures ? 1 : 0;
