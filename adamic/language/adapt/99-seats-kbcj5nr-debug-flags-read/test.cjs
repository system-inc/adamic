'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/' + path.basename(__dirname);
const show = (side) =>
    execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:src/compiler/checker.ts`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
const before = show('before');
const after = show('after');
const stock = 'return Debug.fail(`Unhandled class member kind! ${(p as any).__debugFlags || p.flags}`);';
const edited = 'return Debug.fail(`Unhandled class member kind! ${p.flags}`);';
const lines = (text) => text.split(/\r?\n/);
const count = (text, fragment) => text.split(fragment).length - 1;

function transpile(text) {
    const result = ts.transpileModule(text, {
        fileName: 'checker.ts',
        reportDiagnostics: true,
        compilerOptions: { target: ts.ScriptTarget.ES2020, module: ts.ModuleKind.ESNext },
    });
    assert.deepEqual(result.diagnostics, []);
    return result.outputText;
}

function message(text) {
    const source = ts.createSourceFile('checker.ts', text, ts.ScriptTarget.Latest, true);
    const matches = [];
    function visit(node) {
        if(
            ts.isCallExpression(node) &&
            node.expression.getText(source) === 'Debug.fail' &&
            node.arguments.length === 1
        ) {
            const arg = node.arguments[0];
            if(ts.isTemplateExpression(arg) && arg.head.text === 'Unhandled class member kind! ') {
                matches.push(arg.getText(source));
            }
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(matches.length, 1, 'one message template');
    return vm.runInNewContext(transpile(`(p: { flags: number; __debugFlags?: string }) => ${matches[0]}`), {
        Debug: { formatSymbolFlags: ts.Debug.formatSymbolFlags },
    });
}

function observe(render, symbol) {
    const reads = [];
    const proxy = new Proxy(symbol, {
        get(target, key, receiver) {
            reads.push(key);
            return Reflect.get(target, key, receiver);
        },
    });
    try {
        return { value: render(proxy), reads };
    }
    catch(error) {
        return { error, reads };
    }
}

let failed = false;
function row(label, body) {
    try {
        body();
        console.log('PASS ' + label);
    }
    catch(error) {
        failed = true;
        console.error(`FAIL ${label}: ${error.message.split('\n')[0]}`);
    }
}

row('site 10 statement in both snapshots', () => {
    assert.equal(count(before, stock), 1, 'stock statement occurs once in -before');
    assert.equal(count(after, edited), 1, 'edited statement occurs once in -after');
});
row('one exact replacement with the original line count', () => {
    assert.equal(after, before.replace(stock, edited));
    assert.equal(lines(after).length, lines(before).length);
});
row('replay before and after', () => {
    assert.equal(plan(before), after);
    assert.equal(plan(after), after);
});
row('whole-file JavaScript differs at one line', () => {
    const left = lines(transpile(before)),
        right = lines(transpile(after));
    assert.equal(left.length, right.length);
    const changed = left.flatMap((line, index) => (line === right[index] ? [] : [index]));
    assert.equal(changed.length, 1);
    const [index] = changed;
    assert.equal(left[index].trim(), 'return Debug.fail(`Unhandled class member kind! ${p.__debugFlags || p.flags}`);');
    assert.equal(right[index].trim(), edited);
    console.log(`  JS line ${index + 1}\n  before: ${left[index].trim()}\n  after:  ${right[index].trim()}`);
});

function outputRows(side, adaptedText) {
    row(`${side}: ordinary flags and property reads`, () => {
        const stockMessage = message(before),
            adaptedMessage = message(adaptedText());
        for(const flags of [0, 1, 2, 16, 524288]) {
            const left = observe(stockMessage, { flags });
            const right = observe(adaptedMessage, { flags });
            assert.equal(left.value, 'Unhandled class member kind! ' + flags);
            assert.equal(right.value, left.value, `same message for flags=${flags}`);
            assert.deepEqual(left.reads, ['__debugFlags', 'flags']);
            assert.deepEqual(right.reads, ['flags']);
            console.log(`  ${flags}: ${right.value}; reads ${left.reads.join(', ')} -> ${right.reads.join(', ')}`);
        }
    });
    row(`${side}: flags getter throws the same error`, () => {
        const error = new RangeError('flags getter');
        const symbol = {
            get flags() {
                throw error;
            },
        };
        const left = observe(message(before), symbol);
        const right = observe(message(adaptedText()), symbol);
        assert.equal(left.error?.constructor, RangeError);
        assert.equal(right.error?.constructor, RangeError);
        assert.equal(left.error, error);
        assert.equal(right.error, error);
        assert.deepEqual(left.reads, ['__debugFlags', 'flags']);
        assert.deepEqual(right.reads, ['flags']);
        console.log(`  RangeError at flags; reads ${left.reads.join(', ')} -> ${right.reads.join(', ')}`);
    });
    row(`${side}: debugger fixture differs`, () => {
        const symbol = { flags: 2, __debugFlags: 'BlockScopedVariable' };
        const left = observe(message(before), symbol);
        const right = observe(message(adaptedText()), symbol);
        assert.equal(left.value, 'Unhandled class member kind! BlockScopedVariable');
        assert.equal(right.value, 'Unhandled class member kind! 2');
        assert.deepEqual(left.reads, ['__debugFlags']);
        assert.deepEqual(right.reads, ['flags']);
        console.log(`  ${left.value} -> ${right.value}; reads ${left.reads.join(', ')} -> ${right.reads.join(', ')}`);
    });
}
outputRows('-after snapshot', () => after);
const planned = () => plan(before);
outputRows('plan(before)', planned);

for(const [label, drift, error] of [
    ['(a) template head', stock.replace('class member', 'member'), /unexpected Debug.fail template head/],
    ['(b) fallback', stock.replace('p.flags', 'p.escapedName'), /expected p.flags fallback/],
    ['(c) duplicate', stock + ' ' + stock, /expected one serializePropertySymbol Debug.fail return, found 2/],
    ['(d) cast target', stock.replace('as any', 'as unknown'), /expected p as any debug operand/],
]) {
    row('refusal ' + label, () => assert.throws(() => plan(before.replace(stock, drift)), error));
}
row('refusal (e) mixed line endings', () => {
    const other = before.includes('\r\n') ? '\n' : '\r\n';
    assert.throws(() => plan(before + other), /src\/compiler\/checker\.ts: mixed line endings/);
});
if(failed) process.exitCode = 1;
