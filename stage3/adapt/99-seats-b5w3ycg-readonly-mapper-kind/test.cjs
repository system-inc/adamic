'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const applied = path.resolve(process.argv[2]);
const adapter = path.join(__dirname, 'adapt.cjs');
const ref = 'refs/stage3/99-seats-b5w3ycg-readonly-mapper-kind';
const types = 'src/compiler/types.ts';
const checker = 'src/compiler/checker.ts';

function read(side, file) {
    return execFileSync('git', ['-C', applied, 'show', `${ref}-${side}:${file}`], {
        encoding: 'utf8',
        maxBuffer: 16 * 1024 * 1024,
    });
}

function parse(file, text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file);
    return source;
}

function memberKind(source, tag) {
    const aliases = source.statements.filter(
        (node) => ts.isTypeAliasDeclaration(node) && node.name.text === 'TypeMapper',
    );
    assert.equal(aliases.length, 1);
    assert(ts.isUnionTypeNode(aliases[0].type));
    const kinds = aliases[0].type.types.flatMap((member) => {
        assert(ts.isTypeLiteralNode(member));
        return member.members.filter(
            (node) =>
                ts.isPropertySignature(node) &&
                node.name.getText(source) === 'kind' &&
                node.type.getText(source) === tag,
        );
    });
    assert.equal(kinds.length, 1, tag);
    return kinds[0];
}

function castBranches(text) {
    const source = parse(checker, text);
    const branches = new Map();
    function visit(node, owner, branch) {
        if(ts.isFunctionDeclaration(node)) owner = node.name?.text;
        if(ts.isCaseClause(node)) branch = node.expression.getText(source);
        if(
            owner === 'compareTypeMappers' &&
            ts.isPropertyAccessExpression(node) &&
            ts.isParenthesizedExpression(node.expression) &&
            ts.isAsExpression(node.expression.expression) &&
            node.expression.expression.getText(source) === 'm2 as typeof m1'
        ) {
            const access = node.getText(source);
            assert(!branches.has(access), access);
            branches.set(access, branch);
        }
        ts.forEachChild(node, (child) => visit(child, owner, branch));
    }
    visit(source);
    assert.equal(branches.size, 6);
    return branches;
}

const before = read('before', types);
const after = read('after', types);
const beforeSource = parse(types, before);
const afterSource = parse(types, after);
const beforeCasts = castBranches(read('before', checker));
const afterCasts = castBranches(read('after', checker));
let failed = 0;

function row(name, check) {
    try {
        check();
        console.log(`${name} ok`);
    }
    catch(error) {
        failed++;
        console.log(`${name} failed: ${error.message.split('\n')[0]}`);
    }
}

const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-mapper-kind-'));
const target = path.join(scratch, types);
function run(text) {
    fs.writeFileSync(target, text);
    const result = spawnSync(process.execPath, [adapter, scratch], { encoding: 'utf8', timeout: 60000 });
    if(result.error) throw result.error;
    return { ...result, text: fs.readFileSync(target, 'utf8') };
}

function refusal(text, reason) {
    const result = run(text);
    assert.equal(result.status, 1, `expected refusal: ${result.stderr}`);
    assert(result.stderr.split('\n').includes(`Error: ${reason}`));
    assert(result.text === text, 'refusal changed the input');
}

try {
    fs.mkdirSync(path.dirname(target), { recursive: true });
    const appliedAgain = run(before);
    const rebuilt = parse(types, appliedAgain.text);
    function checkKind(tag) {
        const property = `kind: ${tag};`;
        assert.equal(memberKind(beforeSource, tag).getText(beforeSource), property);
        assert.equal(memberKind(afterSource, tag).getText(afterSource), `readonly ${property}`);
        assert.equal(memberKind(rebuilt, tag).getText(rebuilt), `readonly ${property}`);
    }
    for(const [i, [branch, field, tag]] of [
        ['Simple', 'source', 'Simple'],
        ['Simple', 'target', 'Simple'],
        ['Array', 'sources', 'Array'],
        ['Array', 'targets', 'Array'],
        ['Merged', 'mapper1', 'Composite | TypeMapKind.Merged'],
        ['Merged', 'mapper2', 'Composite | TypeMapKind.Merged'],
    ].entries()) {
        row(`site ${i + 1} ${branch}.${field}`, () => {
            const access = `(m2 as typeof m1).${field}`;
            assert.equal(beforeCasts.get(access), `TypeMapKind.${branch}`);
            assert.equal(afterCasts.get(access), `TypeMapKind.${branch}`);
            checkKind(`TypeMapKind.${tag}`);
        });
    }
    row('Deferred union member', () => checkKind('TypeMapKind.Deferred'));
    row('Function union member', () => checkKind('TypeMapKind.Function'));
    row('control first apply', () => {
        assert.equal(appliedAgain.status, 0, appliedAgain.stderr);
        assert.equal(JSON.parse(appliedAgain.stdout).declarationEdits, 5);
        assert(appliedAgain.text === after, 'ref bytes differ from adapter output');
        assert(read('before', checker) === read('after', checker), 'checker ref bytes differ');
    });
    row('refuse replay', () => refusal(after, 'TypeMapper.kind is already readonly'));
    row('refuse drifted declaration', () => {
        const kind = memberKind(beforeSource, 'TypeMapKind.Simple');
        const drifted = before.slice(0, kind.end - 1) + ' /* drift */' + before.slice(kind.end - 1);
        refusal(drifted, 'TypeMapper declaration drift');
    });
}
finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}
if(failed) process.exitCode = 1;
