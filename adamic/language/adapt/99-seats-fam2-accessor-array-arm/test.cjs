'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');
assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');

const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/' + path.basename(__dirname);
const file = 'src/compiler/checker.ts';
const show = (side) =>
    execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${file}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
const before = show('before');
const after = show('after');
const expected = 'T | AccessorDeclaration | (T | AccessorDeclaration)[]';
const readonly = 'T | AccessorDeclaration | readonly (T | AccessorDeclaration)[]';
function nodes(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    const factories = [];
    const serializers = [];
    function visit(node) {
        if(ts.isFunctionDeclaration(node) && node.name?.text === 'makeSerializePropertySymbol') factories.push(node);
        if(ts.isFunctionExpression(node) && node.name?.text === 'serializePropertySymbol') serializers.push(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(factories.length, 3);
    assert.equal(serializers.length, 1);
    const [classOverload, interfaceOverload, implementation] = factories;
    const [serializer] = serializers;
    assert.deepEqual(
        factories.map((node) => node.parameters.at(-1).getText()),
        ['useAccessors: true', 'useAccessors: false', 'useAccessors: boolean'],
    );
    assert(factories.every((node) => ts.isFunctionTypeNode(node.type)));
    assert.equal(interfaceOverload.type.type.getText(), 'T | T[]');
    const arm = serializer.body.statements.find(
        (node) =>
            ts.isIfStatement(node) && node.expression.getText() === 'p.flags & SymbolFlags.Accessor && useAccessors',
    );
    assert.equal(arm.thenStatement.statements.at(-1).getText(), 'return result;');
    return {
        returns: [classOverload.type.type, implementation.type.type, serializer.type],
        producer: arm.getText(),
    };
}

let failed = false;
function row(label, check) {
    try {
        check();
        console.log('PASS ' + label);
    }
    catch(error) {
        failed = true;
        console.error(`FAIL ${label}: ${error.message.split('\n')[0]}`);
    }
}
row('site 10903:32 has all three readonly return arms', () => {
    const left = nodes(before);
    const right = nodes(after);
    assert.deepEqual(
        left.returns.map((node) => node.getText()),
        [expected, expected, expected],
    );
    assert.deepEqual(
        right.returns.map((node) => node.getText()),
        [readonly, readonly, readonly],
    );
    assert.equal(right.producer, left.producer);
});
row('only three readonly insertions', () => {
    let wanted = before;
    for(const type of nodes(before).returns.reverse()) {
        const arm = type.types.find(ts.isArrayTypeNode);
        const start = arm.getStart();
        wanted = wanted.slice(0, start) + 'readonly ' + wanted.slice(start);
    }
    assert(wanted === after, 'unrelated bytes changed');
    const changed = execFileSync('git', ['-C', tree, 'diff', '--name-only', ref + '-before', ref + '-after'], {
        encoding: 'utf8',
    }).trim();
    assert.equal(changed, file);
});
row('replay matches and second application refuses', () => {
    assert(plan(before).output === after, 'replay differs from the after ref');
    assert.throws(() => plan(after), /unexpected class overload return/);
});
row('drifted setter push refuses', () => {
    const source = nodes(before).producer;
    const drifted = source.replace(
        /result\.push\(setTextRange\((\r?\n\s*)context,/,
        'result.push(setTextRange($1otherContext,',
    );
    assert.notEqual(drifted, source);
    assert.throws(() => plan(before.replace(source, drifted)), /unexpected SetAccessor producer push/);
});
row('mixed line endings and bare CR refuse', () => {
    const mixed = before.includes('\r\n') ? before.replace('\r\n', '\n') : before.replace('\n', '\r\n');
    assert.throws(() => plan(mixed), /contains mixed line endings/);
    assert.throws(() => plan(before + '\r'), /contains a bare CR/);
});
function shadowGuard(text) {
    const eol = text.includes('\r\n') ? '\r\n' : '\n';
    const anchor =
        'const result = isClass ?' +
        eol +
        '                            serializePropertySymbolForClass(props[props.length - 1]!, isStatic!, baseType)';
    assert.equal(text.split(anchor).length, 2);
    const replacement = [
        'const isArray = (value: unknown): value is readonly unknown[] => {',
        '    if (!Array.isArray(value)) return false;',
        '    value.reverse();',
        '    return true;',
        '};',
        anchor,
    ].join(eol + '                        ');
    return text.replace(anchor, replacement);
}

row('shadowed guard in before refuses', () => {
    assert.throws(() => plan(shadowGuard(before)), /unexpected class reader isArray binding/);
});
row('shadowed guard in after refuses', () => {
    assert.throws(() => plan(shadowGuard(after)), /unexpected class reader isArray binding/);
});
row('factory reached under another name refuses', () => {
    const eol = before.includes('\r\n') ? '\r\n' : '\n';
    const anchor = 'const serializePropertySymbolForClass = makeSerializePropertySymbol';
    assert.equal(before.split(anchor).length, 2);
    const replacement = [
        'const alternateFactory = makeSerializePropertySymbol;',
        'const alternateSerializer = alternateFactory<ClassElement>(factoryView.createPropertyDeclaration, SyntaxKind.MethodDeclaration, true);',
        anchor,
    ].join(eol + '            ');
    assert.throws(
        () => plan(before.replace(anchor, replacement)),
        /unexpected makeSerializePropertySymbol reference or alias/,
    );
});
if(failed) process.exitCode = 1;
