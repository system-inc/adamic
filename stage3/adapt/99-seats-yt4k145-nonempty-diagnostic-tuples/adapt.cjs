'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
assert.equal(ts.version, '6.0.3');

const file = 'src/compiler/checker.ts';
const ownerName = 'checkGrammarForUseStrictSimpleParameterList';
const assertion = ' as [DiagnosticWithLocation, ...DiagnosticWithLocation[]]';
const beforeLines = [
    'const diagnostics = nonSimpleParameters.map((parameter, index) => (',
    '                        index === 0 ? createDiagnosticForNode(parameter, Diagnostics.Non_simple_parameter_declared_here) : createDiagnosticForNode(parameter, Diagnostics.and_here)',
    '                    ))' + assertion + ';',
];
const consumer =
    'addRelatedInfo(error(useStrictDirective, Diagnostics.use_strict_directive_cannot_be_used_with_non_simple_parameter_list), ...diagnostics);';

function collect(root, predicate) {
    const matches = [];
    function visit(node) {
        if(predicate(node)) matches.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return matches;
}

function plan(text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, 'invalid checker.ts syntax');
    const factories = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'createTypeChecker',
    );
    assert.equal(factories.length, 1, 'missing or duplicate createTypeChecker');
    const owners = collect(factories[0], (node) => ts.isFunctionDeclaration(node) && node.name?.text === ownerName);
    assert.equal(owners.length, 1, 'missing or duplicate ' + ownerName);
    const statements = collect(
        owners[0],
        (node) =>
            ts.isVariableStatement(node) &&
            node.declarationList.declarations.some(
                (declaration) => ts.isIdentifier(declaration.name) && declaration.name.text === 'diagnostics',
            ),
    );
    assert.equal(statements.length, 1, 'missing or duplicate N2 diagnostics statement');
    const statement = statements[0];
    const eol = text.includes('\r\n') ? '\r\n' : '\n';
    const before = beforeLines.join(eol);
    const after = before.replace(assertion, '');
    const current = statement.getText(source);
    assert(current === before || current === after, 'N2 diagnostics statement drift');
    assert(ts.isBlock(statement.parent), 'N2 diagnostics statement is outside its block');
    const siblings = statement.parent.statements;
    const next = siblings[siblings.indexOf(statement) + 1];
    assert(
        next &&
            ts.isExpressionStatement(next) &&
            ts.isCallExpression(next.expression) &&
            next.getText(source) === consumer,
        'N2 addRelatedInfo consumer drift',
    );
    if(current === after) return { text, edits: 0 };
    const initializer = statement.declarationList.declarations[0].initializer;
    assert(ts.isAsExpression(initializer) && ts.isCallExpression(initializer.expression));
    const replacement = '';
    return {
        text: text.slice(0, initializer.expression.end) + replacement + text.slice(initializer.end),
        edits: 1,
    };
}

function adapt(tree) {
    const filePath = path.join(tree, file);
    const original = fs.readFileSync(filePath, 'utf8');
    const result = plan(original);
    if(result.text !== original) {
        assert.equal(fs.readFileSync(filePath, 'utf8'), original, 'checker.ts changed during planning');
        fs.writeFileSync(filePath, result.text);
    }
    return { files: Number(result.text !== original), edits: result.edits };
}

module.exports = { plan, adapt };
if(require.main === module) {
    try {
        assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
        console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
    }
    catch(error) {
        console.error(error.message);
        process.exitCode = 1;
    }
}
