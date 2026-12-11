'use strict';

const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node test.cjs APPLIED_TREE');
assert.equal(ts.version, '6.0.3');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/' + path.basename(__dirname);
const relative = 'src/compiler/checker.ts';

function git(...args) {
    return execFileSync('git', ['-C', tree, ...args], { encoding: 'utf8', maxBuffer: 32 * 1024 * 1024 });
}
function read(side) {
    return git('show', `${ref}-${side}:${relative}`);
}
function parse(text) {
    const source = ts.createSourceFile(relative, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    return source;
}
function named(parent, name) {
    const nodes = parent.statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name);
    assert.equal(nodes.length, 1, name);
    return nodes[0];
}
function inspect(text) {
    const source = parse(text);
    const owner = named(source, 'createTypeChecker');
    const filter = named(owner.body, 'removeStringLiteralsMatchedByTemplateLiterals');
    const reader = named(owner.body, 'isTypeMatchedByTemplateLiteralOrStringMapping');
    const statements = filter.body.statements.filter(
        (node) =>
            ts.isVariableStatement(node) && node.declarationList.declarations[0]?.name.getText(source) === 'templates',
    );
    assert.equal(statements.length, 1);
    const [statement] = statements;
    const initializer = statement.declarationList.declarations[0].initializer;
    assert.equal(reader.parameters.length, 2);
    assert.equal(reader.parameters[1].name.getText(source), 'template');
    return { statement, initializer, reader, parameter: reader.parameters[1].type };
}
const before = read('before');
const after = read('after');
const original = inspect(before);
const adapted = inspect(after);
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'adamic-pattern-filter-'));
const target = path.join(scratch, relative);
fs.mkdirSync(path.dirname(target), { recursive: true });

function apply(text) {
    fs.writeFileSync(target, text);
    const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), scratch], {
        encoding: 'utf8',
        timeout: 60000,
    });
    if(result.error) throw result.error;
    return { ...result, text: fs.readFileSync(target, 'utf8') };
}
function refuse(text, reason) {
    const result = apply(text);
    assert.equal(result.status, 1, result.stderr);
    assert(result.stderr.split('\n').includes(`Error: ${reason}`), result.stderr);
    assert(result.text === text, 'refusal wrote to the fixture');
}
let failures = 0;
function row(label, test) {
    try {
        test();
        console.log('PASS ' + label);
    }
    catch(error) {
        failures++;
        console.error('FAIL ' + label + ': ' + error.message.split('\n')[0]);
    }
}

try {
    row('family 200 site and reader', () => {
        assert.equal(
            original.statement.getText(),
            'const templates = filter(types, isPatternLiteralType) as (TemplateLiteralType | StringMappingType)[];',
        );
        assert.equal(adapted.statement.getText(), 'const templates = filter(types, isPatternLiteralType);');
        assert(ts.isAsExpression(original.initializer));
        assert(ts.isCallExpression(adapted.initializer));
        assert.equal(original.parameter.getText(), 'TemplateLiteralType | StringMappingType');
        assert.equal(adapted.parameter.getText(), 'Type');
        assert.equal(adapted.reader.body.getText(), original.reader.body.getText());
        const rebuilt = apply(before);
        assert.equal(rebuilt.status, 0, rebuilt.stderr);
        const result = inspect(rebuilt.text);
        assert.equal(result.statement.getText(), adapted.statement.getText());
        assert.equal(result.parameter.getText(), adapted.parameter.getText());
        assert(rebuilt.text === after, 'adapter output differs from its after ref');
    });
    row('only the two pinned edits', () => {
        assert.equal(git('diff', '--name-only', ref + '-before', ref + '-after').trim(), relative);
        const cast = original.initializer;
        const parameter = original.parameter;
        let expected = before.slice(0, parameter.getStart()) + 'Type' + before.slice(parameter.end);
        expected = expected.slice(0, cast.expression.end) + expected.slice(cast.end);
        assert(after === expected, 'unexpected snapshot changes');
    });
    row('refuse replay', () => refuse(after, 'family 200 already adapted'));
    row('refuse drifted filter', () => {
        const cast = original.initializer;
        const drift =
            before.slice(0, cast.getStart()) +
            cast.getText().replace('filter(types,', 'filter(types /* drift */,') +
            before.slice(cast.end);
        refuse(drift, 'family 200 templates statement drift');
    });
    row('refuse drifted reader', () => {
        const parameter = original.parameter;
        const drift =
            before.slice(0, parameter.getStart()) +
            'StringMappingType | TemplateLiteralType' +
            before.slice(parameter.end);
        refuse(drift, 'family 200 reader declaration drift');
    });
}
finally {
    fs.rmSync(scratch, { recursive: true, force: true });
}
process.exitCode = Number(failures !== 0);
