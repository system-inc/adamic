'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const paths = {
    parser: 'src/compiler/parser.ts',
    types: 'src/compiler/types.ts',
    utilities: 'src/compiler/utilities.ts',
};
const eol = '\r\n';
const keys = [
    'reference',
    'amd-dependency',
    'amd-module',
    'ts-check',
    'ts-nocheck',
    'jsx',
    'jsxfrag',
    'jsximportsource',
    'jsxruntime',
];
const flags = [
    'noImplicitAny',
    'noImplicitThis',
    'strictNullChecks',
    'strictFunctionTypes',
    'strictBindCallApply',
    'strictPropertyInitialization',
    'strictBuiltinIteratorReturn',
    'useUnknownInCatchVariables',
];
const pragmaPredicate = [
    'function isCommentPragmaName(name: string): name is keyof PragmaPseudoMap {',
    '    return Object.prototype.hasOwnProperty.call(commentPragmas, name);',
    '}',
].join(eol);
const strictPredicate = [
    'function isStrictOptionName(name: string): name is StrictOptionName {',
    '    return ' + flags.map((flag) => 'name === ' + JSON.stringify(flag)).join(' || ') + ';',
    '}',
].join(eol);
const strictHelper = [
    'export function getStrictOptionValue(compilerOptions: CompilerOptions, flag: StrictOptionName): boolean {',
    '    return compilerOptions[flag] === undefined ? (compilerOptions.strict !== false) : !!compilerOptions[flag];',
    '}',
].join(eol);
const returnSuffix =
    eol + '        option.allowJsFlag ? getAllowJSCompilerOption(options) :' + eol + '        options[option.name];';
const returnBefore =
    'return option.strictFlag ? getStrictOptionValue(options, option.name as StrictOptionName) :' + returnSuffix;
const returnAfter = [
    'if (option.strictFlag) {',
    '        const name = option.name;',
    '        return isStrictOptionName(name) ? getStrictOptionValue(options, name) :',
    '            options[name] === undefined ? options.strict !== false : !!options[name];',
    '    }',
    '    return option.allowJsFlag ? getAllowJSCompilerOption(options) :',
    '        options[option.name];',
].join(eol);

function one(nodes, message) {
    assert.equal(nodes.length, 1, message);
    return nodes[0];
}

function declarationNames(statement) {
    if(ts.isImportDeclaration(statement)) {
        const bindings = statement.importClause?.namedBindings;
        return [
            statement.importClause?.name,
            bindings?.name,
            ...(bindings?.elements ?? []).map((element) => element.name),
        ];
    }
    if(ts.isVariableStatement(statement)) {
        return statement.declarationList.declarations.flatMap((declaration) => bindingNames(declaration.name));
    }
    return [statement.name];
}

function bindingNames(name) {
    return ts.isIdentifier(name)
        ? [name]
        : name.elements.filter(ts.isBindingElement).flatMap((element) => bindingNames(element.name));
}

function owner(file, name, kind) {
    const node = one(
        file.statements.filter((statement) =>
            declarationNames(statement).some((identifier) => identifier?.text === name),
        ),
        name + ' declaration',
    );
    assert(kind(node), name + ' declaration kind');
    return node;
}

function predicateDeclaration(file, name, expected) {
    return file.statements.find(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === name && node.getText(file) === expected,
    );
}

function identifiers(node, name) {
    const found = [];
    function visit(child) {
        if(ts.isIdentifier(child) && child.text === name) found.push(child);
        ts.forEachChild(child, visit);
    }
    visit(node);
    return found;
}

function predicateCall(node, name) {
    return one(
        identifiers(node, name).filter(
            (identifier) => ts.isCallExpression(identifier.parent) && identifier.parent.expression === identifier,
        ),
        'predicate name screen: ' + name + ' call at the pinned site',
    );
}

function screenName(file, name, allowed = []) {
    const positions = new Set(allowed.map((identifier) => identifier.getStart(file)));
    for(const identifier of identifiers(file, name)) {
        const start = identifier.getStart(file);
        if(positions.delete(start)) continue;
        const { line, character } = file.getLineAndCharacterOfPosition(start);
        assert.fail(
            'predicate name screen: ' + name + ' in ' + file.fileName + ':' + (line + 1) + ':' + (character + 1),
        );
    }
    assert.equal(positions.size, 0, name + ' replay positions');
}

function parse(fileName, text) {
    assert(text.includes(eol) && !text.replaceAll(eol, '').includes('\n'), fileName + ' line endings');
    const file = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true);
    assert.equal(file.parseDiagnostics.length, 0, fileName + ' parse diagnostics');
    return file;
}

function checkKeys(file) {
    const declaration = one(
        file.statements
            .filter(ts.isVariableStatement)
            .flatMap((statement) => [...statement.declarationList.declarations])
            .filter((node) => node.name.getText(file) === 'commentPragmas'),
        'commentPragmas declaration',
    );
    const init = declaration.initializer;
    assert(
        init &&
            ts.isAsExpression(init) &&
            init.type.getText(file) === 'const' &&
            ts.isObjectLiteralExpression(init.expression),
        'commentPragmas object as const',
    );
    const names = init.expression.properties.map((property) => {
        assert(ts.isPropertyAssignment(property) && ts.isStringLiteral(property.name), 'commentPragmas property');
        return property.name.text;
    });
    assert.deepEqual(names, keys, 'commentPragmas keys');
}

function pragmaSite(file, block, capture, indent, ownerName, done) {
    const statements = [...block.statements];
    const statement = one(
        statements.filter(
            (node) => ts.isVariableStatement(node) && declarationNames(node).some((name) => name.text === 'name'),
        ),
        ownerName + ' name declaration',
    );
    const declaration = one(statement.declarationList.declarations, ownerName + ' name binding');
    assert(statement.declarationList.flags & ts.NodeFlags.Const, ownerName + ' name const');
    const start = statement.getStart(file);
    const end = file.text.indexOf(eol, statement.end);
    assert(
        end !== -1 && file.text.slice(file.text.lastIndexOf('\n', start) + 1, start) === indent,
        ownerName + ' name line',
    );
    const operand = capture + '[1]!.toLowerCase()';
    const guard = capture === 'match' ? 'if (!isCommentPragmaName(name)) {' : 'if (!isCommentPragmaName(name)) {';
    const guardText = [guard, indent + '    return;', indent + '}'].join(eol);
    const next = statements.indexOf(statement) + 1;
    assert.equal(
        statements[next + Number(done)]?.getText(file),
        'const pragma = commentPragmas[name] as PragmaDefinition;',
        ownerName + ' pragma read',
    );
    if(done) {
        assert.equal(file.text.slice(start, end), 'const name = ' + operand + ';', ownerName + ' adapted name');
        assert.equal(statements[next]?.getText(file), guardText, ownerName + ' guard');
        return null;
    }
    const init = declaration.initializer;
    assert(
        init &&
            ts.isAsExpression(init) &&
            init.expression.getText(file) === operand &&
            init.type.getText(file) === 'keyof PragmaPseudoMap',
        ownerName + ' name cast',
    );
    const article = capture === 'match' ? 'they' : 'the';
    assert.equal(
        file.text.slice(start, end),
        'const name = ' +
            operand +
            ' as keyof PragmaPseudoMap; // Technically unsafe cast, but we do it so ' +
            article +
            ' below check to make it safe typechecks',
        ownerName + ' name statement',
    );
    return { start, end, text: 'const name = ' + init.expression.getText(file) + ';' + eol + indent + guardText };
}

function edit(text, edits) {
    let boundary = text.length;
    for(const { start, end, text: replacement } of edits.sort((a, b) => b.start - a.start)) {
        assert(end <= boundary, 'overlapping edits');
        text = text.slice(0, start) + replacement + text.slice(end);
        boundary = start;
    }
    return text;
}

function plan(texts) {
    assert.equal(ts.version, '6.0.3');
    const parser = parse(paths.parser, texts.parser);
    const utilities = parse(paths.utilities, texts.utilities);
    checkKeys(parse(paths.types, texts.types));
    const pragmaDeclaration = predicateDeclaration(parser, 'isCommentPragmaName', pragmaPredicate);
    const strictDeclaration = predicateDeclaration(utilities, 'isStrictOptionName', strictPredicate);
    if(!pragmaDeclaration) screenName(parser, 'isCommentPragmaName');
    if(!strictDeclaration) screenName(utilities, 'isStrictOptionName');
    const pragmaDone = Boolean(pragmaDeclaration);
    const strictDone = Boolean(strictDeclaration);
    assert.equal(pragmaDone, strictDone, 'partial adaptation');
    const imported = parser.statements
        .filter(ts.isImportDeclaration)
        .flatMap((statement) => [...(statement.importClause?.namedBindings?.elements ?? [])])
        .filter((element) => element.name.text === 'commentPragmas');
    assert.equal(one(imported, 'commentPragmas import').getText(parser), 'commentPragmas');
    const extract = owner(parser, 'extractPragmas', ts.isFunctionDeclaration);
    const add = owner(parser, 'addPragmaForMatch', ts.isFunctionDeclaration);
    const branch = one(
        extract.body.statements.filter(
            (node) => ts.isIfStatement(node) && node.expression.getText(parser) === 'tripleSlash',
        ),
        'tripleSlash block',
    );
    assert(ts.isBlock(branch.thenStatement), 'tripleSlash block');
    if(pragmaDone) {
        screenName(parser, 'isCommentPragmaName', [
            pragmaDeclaration.name,
            predicateCall(branch.thenStatement, 'isCommentPragmaName'),
            predicateCall(add.body, 'isCommentPragmaName'),
        ]);
    }
    const xml = pragmaSite(parser, branch.thenStatement, 'tripleSlash', '        ', 'extractPragmas', pragmaDone);
    const positional = pragmaSite(parser, add.body, 'match', '    ', 'addPragmaForMatch', pragmaDone);

    const alias = owner(utilities, 'StrictOptionName', ts.isTypeAliasDeclaration);
    assert(ts.isUnionTypeNode(alias.type), 'StrictOptionName union');
    assert.deepEqual(
        alias.type.types.map((type) => {
            assert(ts.isLiteralTypeNode(type) && ts.isStringLiteral(type.literal), 'StrictOptionName literal');
            return type.literal.text;
        }),
        flags,
        'StrictOptionName members',
    );
    const strict = owner(utilities, 'getStrictOptionValue', ts.isFunctionDeclaration);
    assert.equal(strict.getText(utilities), strictHelper, 'getStrictOptionValue text');
    const getOption = owner(utilities, 'getCompilerOptionValue', ts.isFunctionDeclaration);
    if(strictDone) {
        screenName(utilities, 'isStrictOptionName', [
            strictDeclaration.name,
            predicateCall(getOption.body, 'isStrictOptionName'),
        ]);
    }
    const statements = getOption.body.statements;
    assert(statements.length, 'getCompilerOptionValue body');
    const start = statements[0].getStart(utilities);
    const end = statements.at(-1).end;
    assert.equal(
        utilities.text.slice(start, end),
        strictDone ? returnAfter : returnBefore,
        'getCompilerOptionValue return text',
    );

    if(pragmaDone) return { parser: texts.parser, utilities: texts.utilities };
    const parserStart = extract.getStart(parser, true);
    const strictStart = strict.getStart(utilities, true);
    return {
        parser: edit(texts.parser, [
            xml,
            positional,
            {
                start: parserStart,
                end: parserStart,
                text: pragmaPredicate + eol + eol,
            },
        ]),
        utilities: edit(texts.utilities, [
            { start: strictStart, end: strictStart, text: strictPredicate + eol + eol },
            { start, end, text: returnAfter },
        ]),
    };
}

if(require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    const tree = process.argv[2];
    const files = Object.fromEntries(Object.entries(paths).map(([key, file]) => [key, path.join(tree, file)]));
    const before = Object.fromEntries(Object.entries(files).map(([key, file]) => [key, fs.readFileSync(file, 'utf8')]));
    const after = plan(before);
    assert.deepEqual(plan({ ...before, ...after }), after, 'adapted replay');
    const changed = Object.keys(after).filter((key) => after[key] !== before[key]);
    for(const key of changed) fs.writeFileSync(files[key], after[key]);
    console.log(JSON.stringify({ files: changed.length, javascriptChanging: true }));
}
module.exports = { plan, paths };
