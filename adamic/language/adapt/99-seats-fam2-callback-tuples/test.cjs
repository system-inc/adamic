'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');

assert.equal(process.argv.length, 3, 'usage: node test.cjs <tree produced by adamic/language/apply.sh>');
assert.equal(ts.version, '6.0.3');
const tree = path.resolve(process.argv[2]);
const adapter = path.basename(__dirname);
const snapshot = 'refs/stage3/' + adapter;
const file = 'src/compiler/checker.ts';
const core = 'src/compiler/core.ts';
const files = [file, core, 'src/compiler/_namespaces/ts.ts'];
const show = (side, name) =>
    execFileSync('git', ['-C', tree, 'show', `${snapshot}-${side}:${name}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
const before = Object.fromEntries(files.map((name) => [name, show('before', name)]));
const after = Object.fromEntries(files.map((name) => [name, show('after', name)]));
const source = (text) => {
    const parsed = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(parsed.parseDiagnostics.length, 0);
    return parsed;
};

function find(root, select) {
    const matches = [];
    function visit(node) {
        if(select(node)) matches.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return matches;
}

function one(matches, label) {
    assert.equal(matches.length, 1, label);
    return matches[0];
}

function pair(parsed, name) {
    const owner = one(
        find(parsed, (node) => ts.isFunctionDeclaration(node) && node.name?.text === name),
        name,
    );
    const join = one(
        find(owner, (node) => ts.isCallExpression(node) && node.expression.getText() === 'concatenate'),
        name + ' concatenate',
    );
    const [first, second] = join.arguments;
    assert.equal(join.arguments.length, 2);
    for(const call of [first, second]) {
        assert(ts.isCallExpression(call));
        assert.equal(call.expression.getText(), 'map');
        assert.equal(call.arguments.length, 2);
    }
    assert.equal(second.arguments[1].getText(), 's => [() => undefinedType, s.escapedName] as const');
    return { first, second };
}

let failed = 0;
function check(label, test) {
    try {
        test();
        console.log(`PASS ${label}`);
    }
    catch(error) {
        failed++;
        console.log(`FAIL ${label}: ${error.message.split('\n')[0]}`);
    }
}

const insertions = [];
for(const [line, name] of [
    [32670, 'discriminateContextualTypeByObjectMembers'],
    [32694, 'discriminateContextualTypeByJSXAttributes'],
]) {
    check(`site ${line}: ${name} second map`, () => {
        const stock = pair(source(before[file]), name);
        const adapted = pair(source(after[file]), name);
        assert.equal(stock.second.typeArguments, undefined);
        assert.deepEqual(
            adapted.second.typeArguments?.map((type) => type.getText()),
            ['Symbol', 'readonly [() => Type, __String]'],
        );
        assert.equal(adapted.first.getText(), stock.first.getText());
        assert.equal(
            adapted.second.getText(),
            stock.second.getText().replace('map(', 'map<Symbol, readonly [() => Type, __String]>('),
        );
        insertions.push(stock.second.expression.end);
    });
}

check('only the two type arguments differ', () => {
    assert.equal(insertions.length, 2);
    let expected = before[file];
    for(const end of insertions.sort((a, b) => b - a)) {
        expected = expected.slice(0, end) + '<Symbol, readonly [() => Type, __String]>' + expected.slice(end);
    }
    assert.equal(after[file], expected);
    const changed = execFileSync(
        'git',
        ['-C', tree, 'diff', '--name-only', snapshot + '-before', snapshot + '-after'],
        { encoding: 'utf8' },
    ).trim();
    assert.equal(changed, file);
});

check('replay of before and refusal of after', () => {
    assert.equal(plan(before), after[file]);
    assert.throws(() => plan(after), /expected no existing type arguments/);
});
check('drifted object statement refuses', () => {
    const stock = pair(source(before[file]), 'discriminateContextualTypeByObjectMembers').second;
    const predicate = stock.arguments[0];
    const drift =
        before[file].slice(0, predicate.getStart()) +
        predicate.getText().replace('!!(s.flags', '!(s.flags') +
        before[file].slice(predicate.end);
    assert.notEqual(drift, before[file]);
    assert.throws(
        () => plan({ ...before, [file]: drift }),
        /unexpected statement in discriminateContextualTypeByObjectMembers/,
    );
});
check('drifted producer push refuses', () => {
    const old = 'result.push(f(array[i]!, i));';
    assert(before[core].includes(old));
    assert.throws(
        () => plan({ ...before, [core]: before[core].replace(old, 'result.unshift(f(array[i]!, i));') }),
        /unexpected core\.map overload or writer path/,
    );
});
check('mixed LF and CRLF and bare CR refuse', () => {
    const lf = before[file].replaceAll('\r\n', '\n');
    assert.throws(() => plan({ ...before, [file]: lf.replace('\n', '\r\n') }), /mixed line endings or bare CR/);
    assert.throws(() => plan({ ...before, [file]: lf.replace('\n', '\r') }), /mixed line endings or bare CR/);
    assert.equal(plan({ ...before, [file]: lf }), after[file].replaceAll('\r\n', '\n'));
});

if(failed) process.exitCode = 1;
else console.log(`PASS ${adapter}`);
