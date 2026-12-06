'use strict';

const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const applied = path.resolve(process.argv[2]);
const ref = 'refs/stage3/99-seats-b5w3ycg-readonly-codeblock-kind';
const file = 'src/compiler/transformers/generators.ts';

function run(command, args) {
    const result = spawnSync(command, args, { encoding: 'utf8', timeout: 60000 });
    if(result.error) throw result.error;
    assert.notEqual(result.status, null, `${command} stopped by ${result.signal}`);
    return result;
}

function snapshot(side) {
    const result = run('git', ['-C', applied, 'show', `${ref}-${side}:${file}`]);
    assert.equal(result.status, 0, result.stderr);
    return result.stdout;
}

function parse(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    return source;
}

const declarations = [
    ['ExceptionBlock', 'kind: CodeBlockKind.Exception;'],
    ['LabeledBlock', 'kind: CodeBlockKind.Labeled;'],
    ['SwitchBlock', 'kind: CodeBlockKind.Switch;'],
    ['LoopBlock', 'kind: CodeBlockKind.Loop;'],
    ['WithBlock', 'kind: CodeBlockKind.With;'],
];

function kindProperty(source, name) {
    const owners = source.statements.filter((node) => ts.isInterfaceDeclaration(node) && node.name.text === name);
    assert.equal(owners.length, 1, name);
    const properties = owners[0].members.filter(
        (node) => ts.isPropertySignature(node) && node.name.getText(source) === 'kind',
    );
    assert.equal(properties.length, 1, `${name}.kind`);
    return properties[0];
}

const sites = [
    ['endWithBlock', 'endBlock()', 'WithBlock'],
    ['endExceptionBlock', 'endBlock()', 'ExceptionBlock'],
    ['endLoopBlock', 'endBlock()', 'LoopBlock'],
    ['endSwitchBlock', 'endBlock()', 'SwitchBlock'],
    ['endLabeledBlock', 'endBlock()', 'LabeledBlock'],
    ['beginCatchBlock', 'peekBlock()', 'ExceptionBlock'],
    ['beginFinallyBlock', 'peekBlock()', 'ExceptionBlock'],
];

function cast(source, owner, receiver) {
    const matches = [];
    function visit(node) {
        if(ts.isAsExpression(node) && node.expression.getText(source) === receiver) {
            let enclosing = node.parent;
            while(enclosing && !ts.isFunctionDeclaration(enclosing)) enclosing = enclosing.parent;
            if(enclosing?.name?.text === owner) matches.push([node, enclosing]);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(matches.length, 1, `${owner}: ${receiver}`);
    return matches[0];
}

function assertCastKinds(source) {
    for(const [owner, receiver] of sites) {
        const [node, enclosing] = cast(source, owner, receiver);
        const guard = enclosing.body.statements.findLast(
            (statement) =>
                statement.end <= node.getStart(source) &&
                ts.isExpressionStatement(statement) &&
                ts.isCallExpression(statement.expression) &&
                statement.expression.expression.getText(source) === 'Debug.assert' &&
                statement.expression.arguments[0]?.getText(source).startsWith('peekBlockKind()'),
        );
        assert(guard, `${owner}: missing preceding peekBlockKind() assertion`);
        const check = guard.expression.arguments[0];
        assert(
            ts.isBinaryExpression(check) &&
                check.operatorToken.kind === ts.SyntaxKind.EqualsEqualsEqualsToken &&
                check.left.getText(source) === 'peekBlockKind()' &&
                ts.isPropertyAccessExpression(check.right) &&
                check.right.expression.getText(source) === 'CodeBlockKind',
            `${owner}: unexpected block kind assertion`,
        );
        assert.equal(
            node.type.getText(source),
            check.right.name.text + 'Block',
            `${owner}: cast target must match the asserted CodeBlockKind`,
        );
    }
}

const before = snapshot('before');
const after = snapshot('after');
const beforeSource = parse(before);
const afterSource = parse(after);
let failures = 0;

function row(name, check) {
    try {
        check();
        console.log(`${name} ok`);
    }
    catch(error) {
        failures++;
        console.log(`${name} failed: ${error.message}`);
    }
}

function apply(input, check) {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-codeblock-kind-'));
    try {
        const target = path.join(scratch, file);
        fs.mkdirSync(path.dirname(target), { recursive: true });
        fs.writeFileSync(target, input);
        const result = run(process.execPath, [path.join(__dirname, 'adapt.cjs'), scratch]);
        check(result, fs.readFileSync(target, 'utf8'));
    }
    finally {
        fs.rmSync(scratch, { recursive: true, force: true });
    }
}

let actualSource;
let firstResult;
let firstOutput;
apply(before, (result, output) => {
    firstResult = result;
    firstOutput = output;
    if(result.status === 0) actualSource = parse(output);
});

row('cast targets match preceding assertions', () => {
    assertCastKinds(afterSource);
    assert(actualSource, 'first apply produced no source');
    assertCastKinds(actualSource);
});

row('control first apply', () => {
    let expected = before;
    const pins = declarations.map(([name, text]) => {
        const member = kindProperty(beforeSource, name);
        assert.equal(member.getText(beforeSource), text);
        return { start: member.getStart(beforeSource), end: member.getStart(beforeSource), text: 'readonly ' };
    });
    const [loopCast] = cast(beforeSource, 'endLoopBlock', 'endBlock()');
    assert.equal(loopCast.getText(beforeSource), 'endBlock() as SwitchBlock');
    pins.push({ start: loopCast.type.getStart(beforeSource), end: loopCast.type.end, text: 'LoopBlock' });
    for(const { start, end, text } of pins.sort((a, b) => b.start - a.start)) {
        expected = expected.slice(0, start) + text + expected.slice(end);
    }
    assert.equal(firstResult.status, 0, firstResult.stderr);
    assert(after === expected, 'after ref must contain exactly the five readonly insertions and one retarget');
    assert(firstOutput === after, 'apply output differs from after ref');
});

function refusal(input, message) {
    apply(input, (result, output) => {
        assert.notEqual(result.status, 0, 'expected refusal');
        assert(result.stderr.split('\n').includes(`AssertionError [ERR_ASSERTION]: ${message}`), result.stderr);
        assert(output === input, 'refusal modified the source');
    });
}

row('control replay refuses', () =>
    refusal(after, 'unexpected ExceptionBlock.kind: readonly kind: CodeBlockKind.Exception;'),
);

row('drifted kind refuses', () => {
    const member = kindProperty(beforeSource, 'WithBlock');
    const drift = 'kind : CodeBlockKind.With;';
    const input = before.slice(0, member.getStart(beforeSource)) + drift + before.slice(member.end);
    refusal(input, `unexpected WithBlock.kind: ${drift}`);
});

row('drifted loop cast refuses', () => {
    const [loopCast] = cast(beforeSource, 'endLoopBlock', 'endBlock()');
    const input = before.slice(0, loopCast.type.getStart(beforeSource)) + 'WithBlock' + before.slice(loopCast.type.end);
    refusal(input, 'unexpected endLoopBlock cast statement');
});

for(const [owner, receiver, target] of sites) {
    row(`site ${owner}`, () => {
        const [original] = cast(beforeSource, owner, receiver);
        const beforeTarget = owner === 'endLoopBlock' ? 'SwitchBlock' : target;
        assert.equal(original.getText(beforeSource), `${receiver} as ${beforeTarget}`);
        assert(actualSource, 'first apply produced no source');
        for(const source of [afterSource, actualSource]) {
            const [adapted] = cast(source, owner, receiver);
            assert.equal(adapted.getText(source), `${receiver} as ${target}`);
        }
        for(const [name, text] of declarations) {
            assert.equal(kindProperty(beforeSource, name).getText(beforeSource), text);
            for(const source of [afterSource, actualSource]) {
                const member = kindProperty(source, name);
                assert.equal(member.getText(source), 'readonly ' + text, `${owner}: ${name}.kind`);
                assert.equal(member.modifiers?.[0]?.kind, ts.SyntaxKind.ReadonlyKeyword, `${owner}: ${name}.kind`);
            }
        }
    });
}
if(failures) process.exitCode = 1;
