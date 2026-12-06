'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

assert.equal(ts.version, '6.0.3');

const file = 'src/compiler/checker.ts';
const cachePins = [
    {
        name: 'cachedResolvedSignatures',
        before: 'const cachedResolvedSignatures = [];',
        after: 'const cachedResolvedSignatures: (readonly [NodeLinksShape, Signature | undefined])[] = [];',
        push: 'cachedResolvedSignatures.push([nodeLinks, nodeLinks.resolvedSignature] as const);',
        loop: [
            'for (const [nodeLinks, resolvedSignature] of cachedResolvedSignatures) {',
            '                nodeLinks.resolvedSignature = resolvedSignature;',
            '            }',
        ].join('\n'),
    },
    {
        name: 'cachedTypes',
        before: 'const cachedTypes = [];',
        after: 'const cachedTypes: (readonly [SymbolLinksShape, Type | undefined])[] = [];',
        push: 'cachedTypes.push([symbolLinks, type] as const);',
        loop: [
            'for (const [symbolLinks, type] of cachedTypes) {',
            '                symbolLinks.type = type;',
            '            }',
        ].join('\n'),
    },
];

const resetBefore = 'candidates.length = 0;';
const resetAfter = 'candidates.splice(0);';
const worker = 'getResolvedSignatureWorker(call, candidates, /*argumentCount*/ undefined, CheckMode.Normal)';
const candidateLoop = [
    'for (const candidate of candidates) {',
    '            candidatesSet.add(candidate);',
    '        }',
].join('\n');

function find(root, predicate, descend = () => true) {
    const matches = [];
    function visit(node) {
        if(predicate(node)) matches.push(node);
        if(descend(node)) ts.forEachChild(node, visit);
    }
    visit(root);
    return matches;
}

function one(nodes, label) {
    assert.equal(nodes.length, 1, `${label}: expected one match`);
    return nodes[0];
}

function functionNamed(statements, name) {
    const owner = one(
        statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name),
        name,
    );
    assert(owner.body, `${name}: expected a body`);
    return owner;
}

function binds(binding, name) {
    if(ts.isIdentifier(binding)) return binding.text === name;
    return binding.elements.some((element) => ts.isBindingElement(element) && binds(element.name, name));
}

function variable(owner, name) {
    const declaration = one(
        find(
            owner.body,
            (node) => ts.isVariableDeclaration(node) && binds(node.name, name),
            (node) => !ts.isFunctionLike(node),
        ),
        `${owner.name.text} ${name} declaration`,
    );
    assert(ts.isIdentifier(declaration.name), `${name}: expected an identifier binding`);
    return declaration;
}

function statementOf(declaration) {
    const list = declaration.parent;
    assert(
        ts.isVariableDeclarationList(list) &&
            list.flags & ts.NodeFlags.Const &&
            ts.isVariableStatement(list.parent) &&
            list.declarations.length === 1 &&
            declaration.initializer &&
            ts.isArrayLiteralExpression(declaration.initializer) &&
            declaration.initializer.elements.length === 0,
        `${declaration.name.getText()}: expected const with empty array`,
    );
    return list.parent;
}

function references(owner, binding, checker) {
    const symbol = checker.getSymbolAtLocation(binding.name);
    assert(symbol, `${binding.name.getText()}: missing binding`);
    return find(
        owner.body,
        (node) =>
            ts.isIdentifier(node) &&
            node !== binding.name &&
            (ts.isShorthandPropertyAssignment(node.parent) && node.parent.name === node
                ? checker.getShorthandAssignmentValueSymbol(node.parent)
                : checker.getSymbolAtLocation(node)) === symbol,
    );
}

function nodeText(node) {
    return node.getText().replace(/\r\n/g, '\n');
}

function cacheEdit(owner, pin, checker) {
    const declaration = variable(owner, pin.name);
    const statement = statementOf(declaration);
    const block = statement.parent;
    const guard = block.parent;
    assert(
        ts.isBlock(block) &&
            ts.isIfStatement(guard) &&
            guard.thenStatement === block &&
            guard.parent === owner.body &&
            guard.expression.getText() === 'node',
        `${pin.name}: expected declaration in if (node)`,
    );
    const refs = references(owner, declaration, checker);
    assert.equal(refs.length, 2, `${pin.name}: expected two references`);
    const [push, loop] = refs;
    const access = push.parent;
    const call = access.parent;
    assert(
        ts.isPropertyAccessExpression(access) &&
            access.expression === push &&
            ts.isCallExpression(call) &&
            call.expression === access &&
            ts.isExpressionStatement(call.parent) &&
            call.parent.getText() === pin.push,
        `${pin.name}: push drift`,
    );
    assert(
        ts.isForOfStatement(loop.parent) && loop.parent.expression === loop && nodeText(loop.parent) === pin.loop,
        `${pin.name}: restore loop drift`,
    );

    if(pin.name === 'cachedTypes') {
        const tuple = call.arguments[0].expression;
        const [links, type] = tuple.elements;
        const alias = checker.getSymbolAtLocation(type)?.valueDeclaration;
        const read = alias?.initializer;
        const linkBinding = checker.getSymbolAtLocation(links);
        assert(
            linkBinding &&
                alias &&
                ts.isVariableDeclaration(alias) &&
                read &&
                ts.isPropertyAccessExpression(read) &&
                alias.parent.parent.getText() === 'const type = symbolLinks.type;' &&
                alias.parent.parent.parent === call.parent.parent &&
                alias.end < call.getStart() &&
                checker.getSymbolAtLocation(read.expression) === linkBinding,
            'cachedTypes: cached type read drift',
        );
    }
    return { node: statement, before: pin.before, after: pin.after, label: pin.name };
}

function passStatement(ref, helper) {
    const call = ref.parent;
    assert(
        ts.isCallExpression(call) && call.arguments[1] === ref && call.getText() === worker,
        `${helper}: worker argument drift`,
    );
    const arrow = call.parent;
    const wrapper = arrow.parent;
    assert(
        ts.isArrowFunction(arrow) &&
            arrow.body === call &&
            ts.isCallExpression(wrapper) &&
            wrapper.arguments[1] === arrow &&
            ts.isExpressionStatement(wrapper.parent) &&
            wrapper.parent.getText() === `${helper}(editingArgument, () => ${worker});`,
        `${helper}: pass drift`,
    );
    return wrapper.parent;
}

function completionEdit(owner, checker) {
    const declaration = variable(owner, 'candidates');
    const statement = statementOf(declaration);
    assert(
        statement.parent === owner.body && statement.getText() === 'const candidates: Signature[] = [];',
        'candidates: declaration drift',
    );
    const refs = references(owner, declaration, checker);
    assert.equal(refs.length, 5, 'candidates: expected five references');
    const [first, firstLoop, reset, second, secondLoop] = refs;
    for(const loop of [firstLoop, secondLoop]) {
        assert(
            ts.isForOfStatement(loop.parent) &&
                loop.parent.expression === loop &&
                nodeText(loop.parent) === candidateLoop,
            'candidates: collection loop drift',
        );
    }
    const firstPass = passStatement(first, 'runWithInferenceBlockedFromSourceNode');
    const secondPass = passStatement(second, 'runWithoutResolvedSignatureCaching');
    const expression = reset.parent.parent;
    const resetStatement = expression.parent;
    assert(
        ts.isPropertyAccessExpression(reset.parent) &&
            reset.parent.expression === reset &&
            (ts.isBinaryExpression(expression) || ts.isCallExpression(expression)) &&
            ts.isExpressionStatement(resetStatement),
        'candidates: reset shape drift',
    );

    const set = variable(owner, 'candidatesSet');
    const setStatement = set.parent.parent;
    assert(
        ts.isVariableStatement(setStatement) &&
            setStatement.getText() === 'const candidatesSet = new Set<Signature>();',
        'candidatesSet: declaration drift',
    );
    const setRefs = references(owner, set, checker);
    assert.equal(setRefs.length, 3, 'candidatesSet: expected three references');
    for(const [index, loop] of [firstLoop, secondLoop].entries()) {
        const access = setRefs[index].parent;
        const call = access.parent;
        assert(
            ts.isPropertyAccessExpression(access) &&
                ts.isCallExpression(call) &&
                call.getText() === 'candidatesSet.add(candidate)' &&
                call.parent.parent === loop.parent.statement,
            'candidatesSet: add drift',
        );
    }
    const returned = setRefs[2].parent.parent;
    assert(
        ts.isReturnStatement(returned) && returned.getText() === 'return arrayFrom(candidatesSet);',
        'candidatesSet: return drift',
    );
    const inOrder = [
        setStatement,
        statement,
        firstPass,
        firstLoop.parent,
        resetStatement,
        secondPass,
        secondLoop.parent,
        returned,
    ];
    assert(
        inOrder.every((node, i) => node.parent === owner.body && (i === 0 || inOrder[i - 1].end <= node.getStart())),
        'candidates: pass ordering drift',
    );
    return { node: resetStatement, before: resetBefore, after: resetAfter, label: 'candidates reset' };
}

function checkImports(source) {
    const specifiers = find(source, ts.isImportSpecifier);
    const imports = new Map();
    for(const [name, spelling] of [
        ['NodeLinksShape', 'type NodeLinks as NodeLinksShape'],
        ['SymbolLinksShape', 'type SymbolLinks as SymbolLinksShape'],
        ['Signature', 'type Signature'],
        ['Type', 'type Type'],
    ]) {
        const specifier = one(
            specifiers.filter((node) => node.name.text === name),
            `${name} import`,
        );
        const declaration = specifier.parent.parent.parent;
        assert(
            ts.isImportDeclaration(declaration) &&
                declaration.moduleSpecifier.getText() === '"./_namespaces/ts.js"' &&
                specifier.getText() === spelling,
            `${name} import: unexpected text`,
        );
        imports.set(name, specifier.name);
    }
    return imports;
}

function plan(text) {
    // The AST pins use one line ending per input, including outside edited nodes.
    if(/\r(?!\n)/.test(text) || (text.includes('\r\n') && /(?<!\r)\n/.test(text))) {
        throw new Error(`${file}: mixed line endings`);
    }
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `${file}: invalid syntax`);
    const factory = functionNamed(source.statements, 'createTypeChecker');
    const cache = functionNamed(factory.body.statements, 'runWithoutResolvedSignatureCaching');
    const completion = functionNamed(factory.body.statements, 'getCandidateSignaturesForStringLiteralCompletions');
    const imports = checkImports(source);

    const options = { noResolve: true, noLib: true, types: [] };
    const host = ts.createCompilerHost(options);
    host.getSourceFile = (name) => (name === file ? source : undefined);
    const checker = ts.createProgram([file], options, host).getTypeChecker();
    const edits = [...cachePins.map((pin) => cacheEdit(cache, pin, checker)), completionEdit(completion, checker)];
    for(const [node, names] of [
        [edits[0].node, ['NodeLinksShape', 'Signature']],
        [edits[1].node, ['SymbolLinksShape', 'Type']],
    ]) {
        for(const name of names) {
            assert(
                checker.resolveName(name, node, ts.SymbolFlags.Type, false) ===
                    checker.getSymbolAtLocation(imports.get(name)),
                `${name} import: shadowed in cache owner`,
            );
        }
    }
    const states = edits.map(({ node, before, after, label }) => {
        const actual = node.getText(source);
        assert(actual === before || actual === after, `${label}: unexpected text`);
        return actual === after;
    });

    if(states.every(Boolean)) return text;
    assert(!states.some(Boolean), 'partly adapted input');
    let output = text;
    for(const { node, after } of edits.sort((left, right) => right.node.pos - left.node.pos)) {
        output = output.slice(0, node.getStart(source)) + after + output.slice(node.end);
    }
    return output;
}

module.exports = { file, plan };
if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    const input = path.join(process.argv[2], file);
    const text = fs.readFileSync(input, 'utf8');
    const output = plan(text);
    if(output !== text) {
        assert(fs.readFileSync(input, 'utf8') === text, `${file}: changed during planning`);
        fs.writeFileSync(input, output);
    }
    console.log(
        JSON.stringify({
            files: Number(output !== text),
            edits: output === text ? 0 : 3,
            javascriptChanging: output !== text,
        }),
    );
}
