'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const vm = require('node:vm');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs <applied tree>');
const tree = process.argv[2];
const ref = 'refs/stage3/99-seats-za80713-token-literal-pairs';
const file = 'src/compiler/scanner.ts';
const before = snapshot('before');
const after = snapshot('after');
const oldPrefix = 'const textToToken = new Map(Object.entries({';
const newPrefix = 'const textToToken = new Map<string, SyntaxKind>([';
const transpiled = [before, after].map(
    (text) =>
        ts.transpileModule(text, {
            fileName: file,
            compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020 },
        }).outputText,
);

function snapshot(side) {
    return execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${file}`], { encoding: 'utf8' });
}

function binding(text, name, kind = ts.ScriptKind.TS) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, kind);
    assert.equal(source.parseDiagnostics.length, 0);
    const matches = source.statements
        .filter(ts.isVariableStatement)
        .flatMap((s) => [...s.declarationList.declarations])
        .filter((d) => ts.isIdentifier(d.name) && d.name.text === name);
    assert.equal(matches.length, 1, name);
    return matches[0];
}

function withoutTokenStatement(text, kind) {
    const statement = binding(text, 'textToToken', kind).parent.parent;
    return text.slice(0, statement.getStart()) + text.slice(statement.end);
}

function insertProperty(text, object, property, index = 0) {
    const start = object.properties[index].getStart();
    const newline = text.includes('\r\n') ? '\r\n' : '\n';
    return text.slice(0, start) + property + ',' + newline + '    ' + text.slice(start);
}

function keywordObject(text) {
    return binding(text, 'textToKeywordObj').initializer;
}

function evaluate(js) {
    const exports = {};
    function requireStock(name) {
        assert.equal(name, './_namespaces/ts.js');
        return ts;
    }
    vm.runInNewContext(
        js + '\nexports.witnessMap = textToToken;\n',
        {
            exports,
            require: requireStock,
        },
        { filename: file },
    );
    return exports;
}

let sides;
function scanners() {
    return (sides ??= transpiled.map(evaluate));
}

let failures = 0;
function row(name, check) {
    try {
        check();
        console.log(`PASS ${name}`);
    }
    catch(error) {
        console.log(`FAIL ${name}: ${error.message.replace(/\s+/g, ' ')}`);
        failures++;
    }
}

row('before and after token statements each occur once', () => {
    const oldStatement = binding(before, 'textToToken').parent.parent.getText();
    const newStatement = binding(after, 'textToToken').parent.parent.getText();
    assert.ok(oldStatement.startsWith(oldPrefix) && oldStatement.endsWith('}));'));
    assert.ok(newStatement.startsWith(newPrefix) && newStatement.endsWith(']);'));
});

row('only the token statement changes in source', () => {
    const oldInitializer = binding(before, 'textToToken').initializer;
    const newInitializer = binding(after, 'textToToken').initializer;
    assert.equal(
        before.slice(0, oldInitializer.getStart()) + newInitializer.getText() + before.slice(oldInitializer.end),
        after,
    );
});

row('snapshot replay is byte-identical', () => {
    assert.equal(plan(before), after);
    assert.equal(plan(after), after);
});

row('only the token statement changes in emitted JavaScript', () => {
    assert.notEqual(transpiled[0], transpiled[1]);
    assert.equal(
        withoutTokenStatement(transpiled[0], ts.ScriptKind.JS),
        withoutTokenStatement(transpiled[1], ts.ScriptKind.JS),
    );
});

row('entries in order', () => {
    const [stock, adapted] = scanners();
    const entries = (scanner) => [...scanner.witnessMap.entries()].map(([key, value]) => [key, value]);
    assert.deepEqual(entries(adapted), entries(stock));
});

row('size', () => {
    const [stock, adapted] = scanners();
    assert.equal(stock.witnessMap.size, 145);
    assert.equal(adapted.witnessMap.size, stock.witnessMap.size);
});

row('stringToToken on all keys and non-keys', () => {
    const [stock, adapted] = scanners();
    for(const [key, value] of stock.witnessMap) {
        assert.equal(stock.stringToToken(key), value, key);
        assert.equal(adapted.stringToToken(key), value, key);
    }
    for(const key of ['', 'not-a-token', '++?']) {
        assert.equal(stock.stringToToken(key), undefined, key);
        assert.equal(adapted.stringToToken(key), undefined, key);
    }
});

for(const [key, expected] of [
    ['constructor', ts.SyntaxKind.ConstructorKeyword],
    ['__proto__', undefined],
    ['toString', undefined],
]) {
    row(`prototype-path lookup ${JSON.stringify(key)}`, () => {
        for(const scanner of scanners()) {
            assert.equal(scanner.witnessMap.get(key), expected);
            assert.equal(scanner.stringToToken(key), expected);
        }
    });
}

row('tokenToString for every SyntaxKind', () => {
    const [stock, adapted] = scanners();
    for(let kind = 0; kind < ts.SyntaxKind.Count; kind++) {
        assert.equal(adapted.tokenToString(kind), stock.tokenToString(kind), ts.SyntaxKind[kind]);
    }
});

row('scanner token kind, text and reverse spelling', () => {
    const [stock, adapted] = scanners();
    const text = Array.from(stock.witnessMap.keys(), (key) => (key === '`' ? '``' : key)).join('\n');
    function scan(scanner) {
        const tokens = [];
        const diagnostics = [];
        const instance = scanner.createScanner(
            ts.ScriptTarget.Latest,
            true,
            ts.LanguageVariant.Standard,
            text,
            (message, length) => {
                diagnostics.push([message.code, length]);
            },
        );
        for(let i = 0; i <= text.length; i++) {
            const kind = instance.scan();
            tokens.push([kind, instance.getTokenText(), scanner.tokenToString(kind)]);
            if(kind === ts.SyntaxKind.EndOfFileToken) return [tokens, diagnostics];
        }
        assert.fail('scanner did not reach EOF');
    }
    assert.deepEqual(scan(adapted), scan(stock));
});

row('refuses other computed keyword keys', () => {
    for(const name of ['["" + "x"]', '[`constructor`]', '["con" + "structor"]']) {
        assert.throws(
            () => plan(insertProperty(before, keywordObject(before), `${name}: SyntaxKind.ConstructorKeyword`)),
            /unsupported computed keyword key or value/,
        );
    }
    const expected = '["" + "constructor"]: SyntaxKind.ConstructorKeyword';
    for(const property of [
        '[/* before */ "" + "constructor"]: SyntaxKind.ConstructorKeyword',
        '["" + "constructor" /* after */]: SyntaxKind.ConstructorKeyword',
        '[ "" + "constructor" ]: SyntaxKind.ConstructorKeyword',
        '["" + "constructor"]: /* c */ SyntaxKind.ConstructorKeyword',
    ]) {
        const changed = before.replace(expected, property);
        assert.notEqual(changed, before);
        assert.throws(() => plan(changed), /unsupported computed keyword key or value/, property);
    }
    const changedValue = before.replace(
        '["" + "constructor"]: SyntaxKind.ConstructorKeyword',
        '["" + "constructor"]: SyntaxKind.AbstractKeyword',
    );
    assert.notEqual(changedValue, before);
    assert.throws(() => plan(changedValue), /unsupported computed keyword key or value/);
});

row('refuses a non-member punctuation value', () => {
    const object = binding(before, 'textToToken').initializer.arguments[0].arguments[0];
    assert.throws(
        () => plan(insertProperty(before, object, '"@!": 42', 1)),
        /punctuation property must have a SyntaxKind member value/,
    );
});

row('refuses adapted pairs with a changed keyword object', () => {
    assert.throws(
        () => plan(insertProperty(after, keywordObject(after), 'plantedKeyword: SyntaxKind.AbstractKeyword')),
        /adapted textToToken does not match textToKeywordObj/,
    );
});

row('refuses mixed line endings', () => {
    const other = before.includes('\r\n') ? '\n' : '\r\n';
    assert.throws(() => plan(before + other), /src\/compiler\/scanner\.ts: mixed line endings/);
});

process.exitCode = Number(failures > 0);
