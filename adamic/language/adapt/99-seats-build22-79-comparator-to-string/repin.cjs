'use strict';

const assert = require('node:assert/strict');
const ts = require('typescript');

function bindingNames(name) {
    if(ts.isIdentifier(name)) return [name.text];
    return name.elements.flatMap((element) => (ts.isBindingElement(element) ? bindingNames(element.name) : []));
}

function statementNames(statement) {
    if(ts.isImportDeclaration(statement)) {
        const clause = statement.importClause;
        const names = clause?.name ? [clause.name.text] : [];
        const bindings = clause?.namedBindings;
        if(bindings && ts.isNamespaceImport(bindings)) names.push(bindings.name.text);
        if(bindings && ts.isNamedImports(bindings))
            names.push(...bindings.elements.map((element) => element.name.text));
        return names;
    }
    if(ts.isVariableStatement(statement)) {
        return statement.declarationList.declarations.flatMap((declaration) => bindingNames(declaration.name));
    }
    if(
        ts.isClassDeclaration(statement) ||
        ts.isFunctionDeclaration(statement) ||
        ts.isInterfaceDeclaration(statement) ||
        ts.isTypeAliasDeclaration(statement) ||
        ts.isEnumDeclaration(statement) ||
        ts.isModuleDeclaration(statement)
    ) {
        return statement.name ? [statement.name.text] : [];
    }
    return [];
}

function statementRecord(source, statement, index) {
    return {
        index,
        kind: ts.isVariableStatement(statement) ? 'VariableStatement' : ts.SyntaxKind[statement.kind],
        names: statementNames(statement),
        text: statement.getText(source).replaceAll('\r\n', '\n'),
    };
}

module.exports = { statementRecord };

if(require.main === module) {
    const crypto = require('node:crypto');
    const { execFileSync } = require('node:child_process');
    const fs = require('node:fs');
    const path = require('node:path');

    assert.equal(process.argv.length, 3, 'usage: node repin.cjs <tree adamic/language/apply.sh wrote>');
    assert.equal(ts.version, '6.0.3');
    const tree = path.resolve(process.argv[2]);
    const relative = 'src/compiler/semver.ts';
    const file = path.join(tree, relative);
    const ref = 'refs/stage3/' + path.basename(__dirname);
    const read = (side) =>
        execFileSync('git', ['-C', tree, 'show', `${ref}-${side}:${relative}`], { encoding: 'utf8' });
    const source = ts.createSourceFile(file, read('before'), ts.ScriptTarget.Latest, true);
    const after = ts.createSourceFile(file, read('after'), ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0);
    assert.equal(after.parseDiagnostics.length, 0);
    const statements = source.statements.map((node, index) => statementRecord(source, node, index));
    const afterStatements = after.statements.map((node, index) => statementRecord(after, node, index));
    assert.equal(statements.length, afterStatements.length);
    const differences = [];
    for(const [index, record] of statements.entries()) {
        const other = afterStatements[index];
        const line = source.getLineAndCharacterOfPosition(source.statements[index].getStart(source)).line + 1;
        console.log(`statement ${index} line ${line} ${record.kind} ${record.names.join(',') || '(none)'}`);
        if(JSON.stringify(record) !== JSON.stringify(other)) differences.push(index);
    }
    const formatter = statements.find(
        (record) => record.kind === 'FunctionDeclaration' && record.names[0] === 'formatComparator',
    );
    assert(formatter);
    assert.deepEqual(differences, [formatter.index], 'snapshot statement differences');
    assert.equal(
        formatter.text,
        'function formatComparator(comparator: Comparator) {\n    return `${comparator.operator}${comparator.operand}`;\n}',
    );
    assert.deepEqual(afterStatements[formatter.index], {
        ...formatter,
        text: 'function formatComparator(comparator: Comparator) {\n    return `${comparator.operator}${comparator.operand.toString()}`;\n}',
    });
    console.log(`Only before/after difference: statement ${formatter.index} formatComparator`);

    const roots = [
        ['ClassDeclaration', 'Version'],
        ['ClassDeclaration', 'VersionRange'],
        ['InterfaceDeclaration', 'Comparator'],
        ...[
            'parseRange',
            'parsePartial',
            'parseHyphen',
            'parseComparator',
            'createComparator',
            'testDisjunction',
            'testAlternative',
            'testComparator',
            'formatDisjunction',
            'formatAlternative',
        ].map((name) => ['FunctionDeclaration', name]),
    ];
    const options = { strict: true, target: ts.ScriptTarget.ES2020, module: ts.ModuleKind.CommonJS, types: [] };
    const host = ts.createCompilerHost(options);
    const getSourceFile = host.getSourceFile.bind(host);
    host.getSourceFile = (name, ...args) => (name === file ? source : getSourceFile(name, ...args));
    const program = ts.createProgram([file], options, host);
    const checker = program.getTypeChecker();

    function moduleDeclaration(kind, name) {
        const matches = [];
        function visit(node) {
            if(ts.SyntaxKind[node.kind] === kind && node.name?.text === name) matches.push(node);
            ts.forEachChild(node, visit);
        }
        visit(source);
        assert.equal(matches.length, 1, `expected exactly one ${kind} ${name}`);
        assert(matches[0].parent === source, `${name} must be at module scope`);
        return matches[0];
    }

    const nodes = roots.map(([kind, name]) => moduleDeclaration(kind, name));
    const queue = [...nodes, moduleDeclaration('FunctionDeclaration', 'formatComparator')];
    const visited = new Set(queue);
    const edges = new Set();
    for(const caller of queue) {
        function follow(symbol) {
            for(const declaration of symbol?.declarations ?? []) {
                if(declaration.getSourceFile() !== source || !ts.isFunctionDeclaration(declaration)) continue;
                const name = declaration.name.text;
                assert(moduleDeclaration('FunctionDeclaration', name) === declaration);
                const line = source.getLineAndCharacterOfPosition(declaration.getStart(source)).line + 1;
                edges.add(`call ${caller.name.text} -> ${name} at line ${line}`);
                if(!visited.has(declaration)) {
                    visited.add(declaration);
                    queue.push(declaration);
                    nodes.push(declaration);
                }
            }
        }

        function visit(node) {
            if(ts.isCallExpression(node)) {
                const callee = ts.skipParentheses(node.expression);
                const symbol = checker.getSymbolAtLocation(callee);
                if(ts.isIdentifier(callee)) assert(symbol, `unresolved call: ${callee.text}`);
                follow(symbol);
                // The namespace map helper calls the local callback it receives.
                for(const argument of node.arguments) {
                    if(ts.isIdentifier(argument)) follow(checker.getSymbolAtLocation(argument));
                }
            }
            ts.forEachChild(node, visit);
        }
        visit(caller);
    }
    for(const edge of edges) console.log(edge);
    const pins = nodes.map((node) => {
        const { kind, text } = statementRecord(source, node, source.statements.indexOf(node));
        return { kind, name: node.name.text, text, sha256: crypto.createHash('sha256').update(text).digest('hex') };
    });
    for(const [filename, data] of [
        ['pins.json', pins],
        ['statements.json', statements],
    ]) {
        fs.writeFileSync(path.join(__dirname, filename), JSON.stringify(data, null, 2) + '\n');
    }
    console.log(`Wrote ${pins.length} declaration pins and ${statements.length} statement pins`);
}
