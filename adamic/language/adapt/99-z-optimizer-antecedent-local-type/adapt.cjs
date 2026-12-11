'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const file = 'src/compiler/checker.ts';
const annotation = ': FlowNode | undefined';
const initializer = [
    'canHaveFlowNode(expr) && expr.flowNode ||',
    '            expr.parent.kind === SyntaxKind.ReturnStatement && (expr.parent as ReturnStatement).flowNode ||',
    '            createFlowNode(FlowFlags.Start, /*node*/ undefined, /*antecedent*/ undefined)',
].join('\n');

function adapt(tree) {
    assert.equal(ts.version, '6.0.3');
    const target = path.join(tree, file);
    const text = fs.readFileSync(target, 'utf8');
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'checker.ts has a syntax error');
    const matches = [];
    function visit(node) {
        if(
            ts.isVariableDeclaration(node) &&
            ts.isIdentifier(node.name) &&
            node.name.text === 'antecedent' &&
            node.initializer?.getText(source).replaceAll('\r\n', '\n') === initializer
        ) {
            matches.push(node);
        }
        ts.forEachChild(node, visit);
    }
    visit(source);
    assert.equal(matches.length, 1, 'expected exactly one antecedent declaration with the reviewed initializer');

    const [declaration] = matches;
    const list = declaration.parent;
    const statement = list.parent;
    const body = statement.parent;
    const owner = body.parent;
    assert(
        list.flags & ts.NodeFlags.Const &&
            list.declarations.length === 1 &&
            ts.isVariableStatement(statement) &&
            ts.isBlock(body) &&
            body.statements[0] === statement &&
            ts.isFunctionDeclaration(owner) &&
            owner.name?.text === 'checkIfExpressionRefinesParameter',
        'antecedent declaration owner drift',
    );
    const original = declaration.getText(source);
    const rhs = declaration.initializer.getText(source);
    if(original === 'antecedent' + annotation + ' = ' + rhs) return { files: 0, edits: 0 };
    assert.equal(original, 'antecedent = ' + rhs, 'antecedent declaration drift');
    const offset = declaration.name.end;
    fs.writeFileSync(target, text.slice(0, offset) + annotation + text.slice(offset));
    return { files: 1, edits: 1 };
}

module.exports = { adapt, file };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
}
