'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
const { plan } = require('./adapt.cjs');
assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3);

const tree = process.argv[2];
const ref = 'refs/stage3/99-seats-yt4k145-string-brand-guards';
const file = 'src/compiler/checker.ts';
const stockStatement = 'context.approximateLength += 12 + ((alias?.escapedText as string | undefined)?.length ?? 0);';
const guardedStatement =
    'context.approximateLength += 12 + ((value: __String | undefined) => typeof value === "string" ? value.length : 0)(alias?.escapedText);';
const readRef = (when, file) =>
    execFileSync('git', ['-C', tree, 'show', `${ref}-${when}:${file}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
const before = readRef('before', file);
const after = readRef('after', file);

let failures = 0;
function row(label, check) {
    try {
        const detail = check();
        console.log(`PASS ${label}${detail ? ' ' + detail : ''}`);
    }
    catch(error) {
        failures++;
        console.log(`FAIL ${label}: ${error.message}`);
    }
}

function findStatement(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    const candidates = [];
    function walk(node, owner) {
        if(ts.isFunctionLike(node)) {
            owner = ts.isFunctionDeclaration(node) ? node.name?.text : undefined;
        }
        if(
            owner === 'serializeSymbolWorker' &&
            ts.isExpressionStatement(node) &&
            ts.isBlock(node.parent) &&
            ts.isBinaryExpression(node.expression) &&
            node.expression.left.getText(source) === 'context.approximateLength'
        ) {
            const previous = node.parent.statements[node.parent.statements.indexOf(node) - 1];
            if(previous && ts.isVariableStatement(previous) && /^const alias = /.test(previous.getText(source))) {
                candidates.push(node.getText(source));
            }
        }
        ts.forEachChild(node, (child) => walk(child, owner));
    }
    walk(source);
    assert.equal(candidates.length, 1);
    return candidates[0];
}

row('R1 before statement once', () => {
    assert.equal(findStatement(before), stockStatement);
    assert.equal(before.split(stockStatement).length, 2);
});
row('R1 after statement once', () => {
    assert.equal(findStatement(after), guardedStatement);
    assert.equal(after.split(guardedStatement).length, 2);
});
row('R1 only the pinned operand changes', () => {
    assert.equal(after, before.replace(stockStatement, guardedStatement));
});
row('R1 replay', () => {
    assert.equal(plan(after), after);
});

const transpile = (text) =>
    ts.transpileModule(text, {
        compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext },
    }).outputText;

row('R1 emitted line only', () => {
    const stock = 'context.approximateLength += 12 + (alias?.escapedText?.length ?? 0);';
    const guarded =
        'context.approximateLength += 12 + ((value) => typeof value === "string" ? value.length : 0)(alias?.escapedText);';
    const stockJs = transpile(before);
    const guardedJs = transpile(after);
    assert.equal(stockJs.split(stock).length, 2);
    assert.equal(guardedJs, stockJs.replace(stock, guarded));
    return JSON.stringify({ stock, guarded });
});

function evaluator(text) {
    const script = transpile(`(function(context, alias) { ${findStatement(text)} });`);
    return vm.runInNewContext(script, { idText: ts.idText });
}
const stock = evaluator(before);
const guarded = evaluator(after);

function trace(run, alias, malformed = false) {
    let tally = 10;
    const events = [];
    const context = {
        get approximateLength() {
            events.push('context get');
            return tally;
        },
        set approximateLength(value) {
            events.push(`context set ${value}`);
            tally = value;
        },
    };
    const recorded =
        alias === undefined
            ? undefined
            : new Proxy(alias, {
                  get(target, key, receiver) {
                      if(key === 'escapedText') events.push('escapedText get');
                      return malformed && key === 'escapedText' ? { length: 7 } : Reflect.get(target, key, receiver);
                  },
              });
    run(context, recorded);
    return { tally, events };
}

for(const spelling of [undefined, 'a', '_a', '__a', '___a', '__a__b']) {
    row(`R1 contract ${String(spelling)}`, () => {
        const alias = spelling === undefined ? undefined : ts.factory.createIdentifier(spelling);
        const tally = 22 + (alias?.escapedText.length ?? 0);
        const events = ['context get'];
        if(alias) events.push('escapedText get');
        events.push(`context set ${tally}`);
        for(const run of [stock, guarded]) {
            assert.deepEqual(trace(run, alias), { tally, events });
        }
        return JSON.stringify({ tally, events });
    });
}

for(const [spelling, escapedLength, idTextLength] of [
    ['__a', 4, 3],
    ['___a', 5, 4],
]) {
    row(`R1 escaped spelling witness ${spelling}`, () => {
        const alias = ts.factory.createIdentifier(spelling);
        const lengths = [stock, guarded].map((run) => trace(run, alias).tally - 22);
        assert.deepEqual(lengths, [escapedLength, escapedLength]);
        assert.equal(ts.idText(alias).length, idTextLength);
        assert.notEqual(escapedLength, idTextLength);
        return JSON.stringify({ lengths, idTextLength });
    });
}

const outside = ts.factory.createIdentifier('a');
function outsideResult(run) {
    try {
        return trace(run, outside, true);
    }
    catch(error) {
        return { error: error.name };
    }
}
console.log(
    'OUTSIDE R1 malformed non-string escapedText ' +
        JSON.stringify({
            stock: outsideResult(stock),
            guarded: outsideResult(guarded),
        }),
);

row('R1 refuses changed alias declaration', () => {
    assert.throws(
        () => plan(before.replace('const alias = localName ===', 'const alias = localName !==')),
        /unexpected alias declaration/,
    );
});
row('R1 refuses changed length statement', () => {
    assert.throws(
        () => plan(before.replace(stockStatement, stockStatement.replace('12 +', '13 +'))),
        /unexpected alias length statement/,
    );
});
row('R1 refuses changed comment', () => {
    const changed = before.replace(
        stockStatement + ' // `export { alias };`',
        stockStatement + ' // `export { alias }!`',
    );
    assert.throws(() => plan(changed), /unexpected alias length comment/);
});

row('R1 refuses mixed line endings', () => {
    const other = before.includes('\r\n') ? '\n' : '\r\n';
    assert.throws(() => plan(before + other), /src\/compiler\/checker\.ts: mixed line endings/);
});

process.exitCode = failures > 0 ? 1 : 0;
