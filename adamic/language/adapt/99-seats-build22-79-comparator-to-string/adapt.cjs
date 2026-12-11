'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');
const pins = require('./pins.json');
const statements = require('./statements.json');
const { statementRecord } = require('./repin.cjs');

assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
assert.equal(ts.version, '6.0.3');
const file = path.join(process.argv[2], 'src/compiler/semver.ts');
const text = fs.readFileSync(file, 'utf8');
const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
assert.equal(source.parseDiagnostics.length, 0, 'semver.ts has syntax errors');

const owners = source.statements.filter(
    (statement) => ts.isFunctionDeclaration(statement) && statement.name?.text === 'formatComparator',
);
assert.equal(owners.length, 1, 'expected one formatComparator declaration');
const [owner] = owners;
const template = '`${comparator.operator}${comparator.operand}`';
const adapted = '`${comparator.operator}${comparator.operand.toString()}`';
const leadingText = '';
const ownerText = (expression) =>
    ['function formatComparator(comparator: Comparator) {', '    return ' + expression + ';', '}'].join('\n');
assert(owner.body && owner.body.statements.length === 1, 'formatComparator body changed');
const [statement] = owner.body.statements;
assert(
    ts.isReturnStatement(statement) && statement.expression && ts.isTemplateExpression(statement.expression),
    'expected formatComparator to return a template',
);
const { expression } = statement;
assert.equal(expression.templateSpans.length, 2, 'expected two interpolations');
const operand = expression.templateSpans[1].expression;
const original = owner.getText(source).replaceAll('\r\n', '\n');
assert.equal(
    text.split('Symbol.toPrimitive').length - 1,
    0,
    'Version dispatch premise: Symbol.toPrimitive occurs in semver.ts',
);

const declarations = [];
let subclasses = 0;
function visit(node) {
    if(node.name && ts.isIdentifier(node.name)) declarations.push(node);
    if(ts.isClassDeclaration(node) || ts.isClassExpression(node)) {
        for(const clause of node.heritageClauses ?? []) {
            if(clause.token !== ts.SyntaxKind.ExtendsKeyword) continue;
            for(const type of clause.types) {
                if(ts.skipParentheses(type.expression).getText(source) === 'Version') subclasses++;
            }
        }
    }
    ts.forEachChild(node, visit);
}
visit(source);
assert.equal(subclasses, 0, 'Version dispatch premise: a class extends Version');

for(const { kind, name, text: expected } of pins) {
    const label = `Version dispatch premise: ${kind} ${name}`;
    const matches = declarations.filter((node) => node.kind === ts.SyntaxKind[kind] && node.name.text === name);
    assert.equal(matches.length, 1, label + ' must occur exactly once');
    const [declaration] = matches;
    assert(declaration.parent === source, label + ' must be at module scope');
    assert.equal(declaration.getText(source).replaceAll('\r\n', '\n') === expected, true, label + ' text changed');
}

assert.equal(
    text.slice(0, source.statements[0].getStart(source)),
    leadingText,
    'Version dispatch premise: text before statement 0 changed',
);

const moduleCommentDirective = /@ts-|^\/\/\/\s*</;
for(let index = 0; index <= source.statements.length; index++) {
    const pos = index === 0 ? 0 : source.statements[index - 1].end;
    const next = source.statements[index];
    const limit = next ? next.getStart(source) : text.length;
    const ranges = [
        ...(ts.getLeadingCommentRanges(text, pos) ?? []),
        ...(ts.getTrailingCommentRanges(text, pos) ?? []),
    ];
    const hasDirective = ranges.some(
        (range) => range.end <= limit && moduleCommentDirective.test(text.slice(range.pos, range.end)),
    );
    if(hasDirective) {
        const record = next && statementRecord(source, next, index);
        const found = record ? `${record.kind} ${record.names.join(',') || '(none)'}` : 'none';
        assert.fail(
            `Version dispatch premise: module-scope comment before statement ${index} matches ${moduleCommentDirective}: found ${found}`,
        );
    }
}

function sameStatement(found, pinned) {
    if(!found || !pinned || found.kind !== pinned.kind || found.names.join(',') !== pinned.names.join(','))
        return false;
    if(pinned.kind === 'FunctionDeclaration' && pinned.names[0] === 'formatComparator') {
        return (
            pinned.text === ownerText(template) &&
            (found.text === ownerText(template) || found.text === ownerText(adapted))
        );
    }
    return found.text === pinned.text;
}

const describe = (record) => (record ? `${record.kind} ${record.names.join(',') || '(none)'}` : 'none');
const actual = source.statements.map((node, index) => statementRecord(source, node, index));
for(let index = 0; index < Math.max(actual.length, statements.length); index++) {
    const found = actual[index];
    const pinned = statements[index];
    assert(
        sameStatement(found, pinned),
        `Version dispatch premise: module-scope statement ${index} differs: found ${describe(found)}, pinned ${describe(pinned)}`,
    );
}

if(original === ownerText(adapted)) {
    assert.equal(operand.getText(source), 'comparator.operand.toString()');
    console.log('formatComparator already adapted');
}
else {
    assert.equal(original, ownerText(template), 'formatComparator snapshot changed');
    assert(ts.isPropertyAccessExpression(operand));
    assert.equal(operand.getText(source), 'comparator.operand');
    fs.writeFileSync(file, text.slice(0, operand.end) + '.toString()' + text.slice(operand.end));
    console.log('adapted src/compiler/semver.ts:formatComparator');
}
