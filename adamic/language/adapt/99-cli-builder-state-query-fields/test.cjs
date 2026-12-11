'use strict';
// #qztbxgg: pins the adaptation on its own refs/stage3 -before and -after snapshots in a tree adamic/language/apply.sh wrote,
// never on the final tree, since a later adapter may edit the same files. Usage: node test.cjs TREE.

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');
const { plan } = require('./adapt.cjs');
assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node test.cjs TREE');

const tree = path.resolve(process.argv[2]);
const stem = 'refs/stage3/99-cli-builder-state-query-fields';
const builderFile = 'src/compiler/builder.ts';
// The test's own statement of the change, independent of owners.json, so an adapter writing anything else goes red here.
const members = [
    {
        file: 'src/compiler/builderPublic.ts',
        interface: 'BuilderProgram',
        member: 'hasChangedEmitSignature',
        returns: 'boolean',
        before: 'hasChangedEmitSignature?(): boolean;',
        after: 'hasChangedEmitSignature?: () => boolean;',
    },
    {
        file: 'src/compiler/types.ts',
        interface: 'Program',
        member: 'getBuildInfo',
        returns: 'BuildInfo',
        before: 'getBuildInfo?(): BuildInfo;',
        after: 'getBuildInfo?: () => BuildInfo;',
    },
];
// createBuilderProgram's two writes, family 11's sites, which the adaptation leaves as they are.
const writes = ['getBuildInfo', 'hasChangedEmitSignature'];
const files = [...members.map((pin) => pin.file), builderFile];

function snapshot(suffix, file) {
    return execFileSync('git', ['-C', tree, 'show', stem + suffix + ':' + file], {
        encoding: 'utf8',
        maxBuffer: 64 * 1024 * 1024,
    });
}
const before = new Map(files.map((file) => [file, snapshot('-before', file)]));
const after = new Map(files.map((file) => [file, snapshot('-after', file)]));

let failures = 0;
function row(name, body) {
    try {
        body();
        console.log('PASS ' + name);
    }
    catch(error) {
        failures++;
        console.log('FAIL ' + name + ': ' + error.message.split('\n')[0]);
    }
}
function parse(file, text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${file}: parse diagnostics`);
    return source;
}
// The one member of that name in the one declaration of its interface holding it (types.ts declares Program twice).
function locate(text, pin) {
    const source = parse(pin.file, text);
    const found = [];
    ts.forEachChild(source, function visit(node) {
        if(ts.isInterfaceDeclaration(node) && node.name.text === pin.interface) {
            for(const member of node.members) {
                if(member.name && ts.isIdentifier(member.name) && member.name.text === pin.member) found.push(member);
            }
        }
        ts.forEachChild(node, visit);
    });
    assert.equal(found.length, 1, `${pin.interface}.${pin.member}: expected 1 member, found ${found.length}`);
    const node = found[0],
        start = node.getStart(source);
    return { source, node, start, end: node.end, text: text.slice(start, node.end) };
}
// Each statement `<receiver>.<name> = ...;` directly in createBuilderProgram's body, by the written name. Only the body's
// own statements: the nested emit callback's `state.hasChangedEmitSignature = true` is a boolean field's write, not a site.
function builderWrites(text) {
    const source = parse(builderFile, text);
    const owners = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.body && node.name?.text === 'createBuilderProgram',
    );
    assert.equal(owners.length, 1, 'missing or duplicate createBuilderProgram');
    const found = new Map(writes.map((name) => [name, []]));
    for(const statement of owners[0].body.statements) {
        if(!ts.isExpressionStatement(statement)) continue;
        const expression = statement.expression;
        if(
            ts.isBinaryExpression(expression) &&
            expression.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
            ts.isPropertyAccessExpression(expression.left) &&
            found.has(expression.left.name.text)
        ) {
            found.get(expression.left.name.text).push(text.slice(statement.getStart(source), statement.end));
        }
    }
    for(const [name, texts] of found)
        assert.equal(texts.length, 1, `createBuilderProgram: expected one write of ${name}, found ${texts.length}`);
    return found;
}
function emit(file, text) {
    return ts.transpileModule(text, {
        fileName: file,
        compilerOptions: {
            target: ts.ScriptTarget.ES2022,
            module: ts.ModuleKind.CommonJS,
            newLine: ts.NewLineKind.LineFeed,
        },
    }).outputText;
}
// The adapter reads a tree from disk: lay the given texts out in a scratch tree, plan over it, and remove it.
function planOver(texts) {
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'builder-state-query-fields-'));
    try {
        for(const [file, text] of texts) {
            fs.mkdirSync(path.dirname(path.join(scratch, file)), { recursive: true });
            fs.writeFileSync(path.join(scratch, file), text);
        }
        return plan(scratch);
    }
    finally {
        fs.rmSync(scratch, { recursive: true, force: true });
    }
}
const memberTexts = (snapshots) => new Map(members.map((pin) => [pin.file, snapshots.get(pin.file)]));

row('before members', () => {
    for(const pin of members) {
        const found = locate(before.get(pin.file), pin);
        assert(ts.isMethodSignature(found.node), `${pin.member}: not a method signature`);
        assert(found.node.questionToken, `${pin.member}: not optional`);
        assert(!found.node.modifiers?.length, `${pin.member}: unexpected modifier`);
        assert.equal(found.node.parameters.length, 0, `${pin.member}: parameters`);
        assert.equal(found.node.type?.getText(found.source), pin.returns, `${pin.member}: return type`);
        assert.equal(found.text, pin.before);
    }
});
row('after members', () => {
    for(const pin of members) {
        const found = locate(after.get(pin.file), pin);
        assert(ts.isPropertySignature(found.node), `${pin.member}: not a property signature`);
        assert(found.node.questionToken, `${pin.member}: not optional`);
        assert(!found.node.modifiers?.length, `${pin.member}: readonly or another modifier`);
        const type = found.node.type;
        assert(type && ts.isFunctionTypeNode(type), `${pin.member}: not a function type`);
        assert(!type.typeParameters && type.parameters.length === 0, `${pin.member}: function type parameters`);
        assert.equal(type.type.getText(found.source), pin.returns, `${pin.member}: return type`);
        assert.equal(found.text, pin.after);
    }
});
row('only these members replaced', () => {
    for(const pin of members) {
        const text = before.get(pin.file),
            found = locate(text, pin);
        assert(
            after.get(pin.file) === text.slice(0, found.start) + pin.after + text.slice(found.end),
            `${pin.file}: other bytes changed`,
        );
    }
});
row('builder.ts writes unchanged', () => {
    assert(after.get(builderFile) === before.get(builderFile), 'builder.ts changed');
    const beforeWrites = builderWrites(before.get(builderFile)),
        afterWrites = builderWrites(after.get(builderFile));
    for(const name of writes)
        assert.equal(afterWrites.get(name)[0], beforeWrites.get(name)[0], `${name}: write changed`);
});
row('whole-file JavaScript identical', () => {
    for(const file of files)
        assert(emit(file, before.get(file)) === emit(file, after.get(file)), `${file}: JavaScript differs`);
});
row('adapter reproduces -after', () => {
    const plans = planOver(memberTexts(before));
    assert.equal(plans.length, members.length, 'plans');
    for(const filePlan of plans) {
        const file = members.find((pin) => filePlan.name.endsWith(path.join(...pin.file.split('/')))).file;
        assert.equal(filePlan.edits, 1, `${file}: edits`);
        assert(filePlan.result === after.get(file), `${file}: result differs from -after`);
    }
});
row('replay', () => {
    for(const filePlan of planOver(memberTexts(after))) {
        assert.equal(filePlan.edits, 0);
        assert(filePlan.result === filePlan.raw, 'replay rewrites');
    }
});
row('member drift refused', () => {
    const texts = memberTexts(before),
        pin = members[1];
    const drifted = texts.get(pin.file).replace(pin.before, 'getBuildInfo?(): BuildInfo | undefined;');
    assert.notEqual(drifted, texts.get(pin.file));
    texts.set(pin.file, drifted);
    assert.throws(() => planOver(texts), /drift or half-adapted member/);
});
row('half-adapted tree refused', () => {
    const texts = memberTexts(before);
    texts.set(members[1].file, after.get(members[1].file));
    assert.throws(() => planOver(texts), /half-adapted tree/);
});
if(failures) process.exitCode = 1;
