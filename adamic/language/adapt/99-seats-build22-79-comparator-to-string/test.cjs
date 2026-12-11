'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');
const pins = require('./pins.json');

assert.equal(process.argv.length, 3, 'usage: node test.cjs <tree adamic/language/apply.sh wrote>');
assert.equal(ts.version, '6.0.3');

const relative = 'src/compiler/semver.ts';
const ref = 'refs/stage3/' + path.basename(__dirname);
const tree = path.resolve(process.argv[2]);
const git = (args) => execFileSync('git', ['-C', tree, ...args]);
const before = git(['show', `${ref}-before:${relative}`]);
const after = git(['show', `${ref}-after:${relative}`]);
const adapter = path.join(__dirname, 'adapt.cjs');

function checkProducers(file) {
    const program = ts.createProgram([file], { noResolve: true, strict: true });
    const source = program.getSourceFile(file);
    const checker = program.getTypeChecker();
    const factory = source.statements.find(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createComparator',
    );
    const version = source.statements.find((node) => ts.isClassDeclaration(node) && node.name?.text === 'Version');
    assert(factory && version);
    const factorySymbol = checker.getSymbolAtLocation(factory.name);
    const versionSymbol = checker.getSymbolAtLocation(version.name);
    assert(factorySymbol && versionSymbol);

    const calls = [];
    function visit(node) {
        if(ts.isCallExpression(node) && checker.getSymbolAtLocation(node.expression) === factorySymbol) {
            const operand = node.arguments[1];
            assert(operand, 'factory call must have an operand');
            assert(checker.getTypeAtLocation(operand).symbol === versionSymbol, operand.getText(source));
            const { line, character } = source.getLineAndCharacterOfPosition(node.getStart(source));
            const owner = ts.findAncestor(node, ts.isFunctionDeclaration);
            assert(owner?.name, 'factory call must have a named owner');
            calls.push(owner.name.text);
            console.log(
                `${relative}:${line + 1}:${character + 1} ${owner.name.text} ${operand.getText(source).replace(/\s+/g, ' ')} -> Version`,
            );
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(calls.length, 17, 'symbol-resolved createComparator calls');
    assert.equal(calls.filter((owner) => owner === 'parseHyphen').length, 4);
    assert.equal(calls.filter((owner) => owner === 'parseComparator').length, 13);
    console.log('PASS: 17 factory calls (4 parseHyphen, 13 parseComparator)');
}

function versionRange(snapshot) {
    const emitted = ts.transpileModule(snapshot.toString('utf8'), {
        fileName: relative,
        compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020 },
    }).outputText;
    const exports = {};
    // Both snapshots use the same lockfile-pinned namespace helpers.
    vm.runInNewContext(
        emitted,
        {
            exports,
            require(name) {
                assert.equal(name, './_namespaces/ts.js');
                return ts;
            },
        },
        { filename: 'semver.js' },
    );
    return exports.VersionRange;
}

const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'comparator-to-string-'));
try {
    const file = path.join(scratch, relative);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, before);
    checkProducers(file);

    assert.equal(
        git(['diff', '--name-only', `${ref}-before`, `${ref}-after`])
            .toString()
            .trim(),
        relative,
    );
    const apply = () => execFileSync(process.execPath, [adapter, scratch], { encoding: 'utf8' }).trim();
    assert.equal(apply(), 'adapted src/compiler/semver.ts:formatComparator');
    assert(fs.readFileSync(file).equals(after), 'first application must write -after byte for byte');
    console.log('PASS: first application writes only semver.ts and matches -after byte for byte');

    const BeforeRange = versionRange(before);
    const AfterRange = versionRange(after);
    const routes = [
        ['constructor', (Range, input) => new Range(input)],
        ['tryParse', (Range, input) => Range.tryParse(input)],
    ];
    for(const input of [
        '>=1.2.3',
        '>=1.2.3-alpha.2+meta.X',
        '1.2 - 2',
        '1.2 - 2.3',
        '1.2 - 2.3.4',
        '<*',
        '~1.2',
        '^0.0.4',
        '1.2',
        '1.2.3 || >=2.7.0',
        '*',
    ]) {
        for(const [route, makeRange] of routes) {
            const original = makeRange(BeforeRange, input);
            const adapted = makeRange(AfterRange, input);
            assert(original && adapted, `${route} did not parse ${input}`);
            const originalText = original.toString();
            const adaptedText = adapted.toString();
            assert.equal(adaptedText, originalText, `${route} formatting for ${input}`);
            if(input === '>=1.2.3' || input === '>=1.2.3-alpha.2+meta.X') {
                assert.equal(originalText, input, `${route} exact original spelling`);
                assert.equal(adaptedText, input, `${route} exact adapted spelling`);
            }
            console.log(`PASS: ${route} ${input} => ${adaptedText}`);
        }
    }

    // Check replay after behavior so an output mutation fails on the output row.
    fs.writeFileSync(file, after);
    fs.utimesSync(file, 0, 0);
    const modified = fs.statSync(file).mtimeMs;
    assert.equal(apply(), 'formatComparator already adapted');
    assert(fs.readFileSync(file).equals(after), 'replay must preserve -after bytes');
    assert.equal(fs.statSync(file).mtimeMs, modified, 'replay must not write the file');
    console.log('PASS: replay of -after writes nothing');

    function refused(label, text, message) {
        fs.writeFileSync(file, text);
        fs.utimesSync(file, 0, 0);
        const modified = fs.statSync(file).mtimeMs;
        const result = spawnSync(process.execPath, [adapter, scratch], { encoding: 'utf8' });
        assert.ifError(result.error);
        assert.equal(result.status, 1, label);
        assert(
            result.stderr.split('\n').includes('AssertionError [ERR_ASSERTION]: ' + message),
            `${label}: expected refusal ${message}`,
        );
        assert(fs.readFileSync(file).equals(Buffer.from(text)), `${label}: refusal wrote the file`);
        assert.equal(fs.statSync(file).mtimeMs, modified, `${label}: refusal changed mtime`);
        console.log(`PASS: ${label} refused with ${message}`);
    }

    const beforeText = before.toString('utf8');
    const newline = beforeText.includes('\r\n') ? '\r\n' : '\n';
    const opening = 'export class Version {' + newline;
    for(const [side, snapshot] of [
        ['before', before],
        ['after', after],
    ]) {
        const text = snapshot.toString('utf8');
        assert.equal(text.split(opening).length, 2, `${side}: Version opening`);
        refused(
            `dispatch drift on -${side}`,
            text.replace(opening, opening + '    [Symbol.toPrimitive](): string { return "override"; }' + newline),
            'Version dispatch premise: Symbol.toPrimitive occurs in semver.ts',
        );
    }
    for(const pin of pins) {
        const original = pin.text.replaceAll('\n', newline);
        const changed = original.replace(' ', '\t');
        assert(changed !== original, pin.name);
        assert.equal(beforeText.split(original).length, 2, pin.name);
        refused(
            `${pin.name} text drift`,
            beforeText.replace(original, changed),
            `Version dispatch premise: ${pin.kind} ${pin.name} text changed`,
        );
    }
    for(const subclass of ['class Derived extends Version {}', 'const Derived = class extends Version {};']) {
        refused(
            subclass,
            beforeText + newline + subclass + newline,
            'Version dispatch premise: a class extends Version',
        );
    }
    const source = ts.createSourceFile(relative, beforeText, ts.ScriptTarget.Latest, true);
    const formatter = source.statements.find(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'formatComparator',
    );
    assert(formatter);
    refused(
        'duplicate formatComparator',
        beforeText + newline + formatter.getText(source) + newline,
        'expected one formatComparator declaration',
    );

    const rangeComment = '/**' + newline + ' * Describes a semantic version range';
    function insertBeforeRange(text, lines) {
        assert.equal(text.split(rangeComment).length, 2, 'VersionRange documentation');
        return text.replace(rangeComment, lines.join(newline) + newline + newline + rangeComment);
    }
    const mismatch = (index, found, pinned) =>
        `Version dispatch premise: module-scope statement ${index} differs: found ${found}, pinned ${pinned}`;
    const rangePin = 'ClassDeclaration VersionRange';
    const hook = 'Object.defineProperty(Version.prototype, Symbol["toPrimitive"], { value: () => "override" });';
    for(const [side, snapshot] of [
        ['before', before],
        ['after', after],
    ]) {
        refused(
            `module-scope hook on -${side}`,
            insertBeforeRange(snapshot.toString('utf8'), [hook]),
            mismatch(10, 'ExpressionStatement (none)', rangePin),
        );
    }
    refused(
        'module-scope hook through an alias',
        insertBeforeRange(beforeText, [
            'const Hooked = Version;',
            hook.replace('Version.prototype', 'Hooked.prototype'),
        ]),
        mismatch(10, 'VariableStatement Hooked', rangePin),
    );

    const regexp = source.statements[1].declarationList.declarations[0];
    assert.equal(regexp.name.getText(source), 'versionRegExp');
    assert(ts.isRegularExpressionLiteral(regexp.initializer));
    const literal = regexp.initializer.getText(source);
    const slash = literal.lastIndexOf('/');
    const constructed = `new RegExp(${JSON.stringify(literal.slice(1, slash))}, ${JSON.stringify(literal.slice(slash + 1))})`;
    refused(
        'code in versionRegExp initializer',
        beforeText.slice(0, regexp.initializer.getStart(source)) +
            constructed +
            beforeText.slice(regexp.initializer.end),
        mismatch(1, 'VariableStatement versionRegExp', 'VariableStatement versionRegExp'),
    );

    refused(
        'binding default at module scope',
        insertBeforeRange(beforeText, [
            'const [dispatchWitness = (Object.defineProperty(Version.prototype, Symbol["toPrimitive"], { value: () => "override" }), "")] = "";',
        ]),
        mismatch(10, 'VariableStatement dispatchWitness', rangePin),
    );
    refused(
        'shadowed parseInt',
        insertBeforeRange(beforeText, [
            'function parseInt(text: string, radix?: number): number { return Number.parseInt(text, radix); }',
        ]),
        mismatch(10, 'FunctionDeclaration parseInt', rangePin),
    );

    const first = source.statements[22];
    const second = source.statements[23];
    assert.equal(first.name?.text, 'testDisjunction');
    assert.equal(second.name?.text, 'testAlternative');
    const reordered =
        beforeText.slice(0, first.getStart(source)) +
        second.getText(source) +
        beforeText.slice(first.end, second.getStart(source)) +
        first.getText(source) +
        beforeText.slice(second.end);
    refused(
        'reordered function declarations',
        reordered,
        mismatch(22, 'FunctionDeclaration testAlternative', 'FunctionDeclaration testDisjunction'),
    );

    refused(
        'module-scope ts-ignore',
        insertBeforeRange(beforeText, ['// @ts-ignore']),
        String.raw`Version dispatch premise: module-scope comment before statement 10 matches /@ts-|^\/\/\/\s*</: found ClassDeclaration VersionRange`,
    );
}
finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}
