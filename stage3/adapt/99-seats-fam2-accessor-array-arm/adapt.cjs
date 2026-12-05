'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

if(ts.version !== '6.0.3') throw new Error(`expected stock TypeScript 6.0.3, got ${ts.version}`);
const file = 'src/compiler/checker.ts';
const stock = 'T | AccessorDeclaration | (T | AccessorDeclaration)[]';
const resultSignature = '(p: Symbol, isStatic: boolean, baseType: Type | undefined) => ';

function find(root, predicate) {
    const found = [];
    function visit(node) {
        if(predicate(node)) found.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function one(nodes, label) {
    if(nodes.length !== 1) throw new Error(`expected one ${label}, found ${nodes.length}`);
    return nodes[0];
}

function named(statements, name) {
    return one(
        statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name && node.body),
        name,
    );
}

function exact(node, expected, label) {
    const text = node?.getText().replaceAll('\r\n', '\n');
    if(text !== expected) throw new Error(`unexpected ${label}: ${text}`);
}

function checkProducer(serializer) {
    const arm = one(
        serializer.body.statements.filter(
            (node) =>
                ts.isIfStatement(node) &&
                node.expression.getText() === 'p.flags & SymbolFlags.Accessor && useAccessors',
        ),
        'accessor arm',
    );
    const block = arm.thenStatement;
    if(!ts.isBlock(block) || block.statements.length !== 4) throw new Error('unexpected accessor producer statements');
    const [binding, setter, getter, returned] = block.statements;
    if(!ts.isVariableStatement(binding) || !ts.isReturnStatement(returned))
        throw new Error('unexpected accessor producer binding or return');
    exact(binding, 'const result: AccessorDeclaration[] = [];', 'accessor producer binding');
    exact(returned, 'return result;', 'accessor producer return');
    for(const [branch, flag, expected] of [
        [setter, 'SetAccessor', setPush],
        [getter, 'GetAccessor', getPush],
    ]) {
        if(!ts.isIfStatement(branch) || !ts.isBlock(branch.thenStatement) || branch.elseStatement) {
            throw new Error(`unexpected ${flag} producer branch`);
        }
        exact(branch.expression, `p.flags & SymbolFlags.${flag}`, `${flag} producer guard`);
        const push = one(
            branch.thenStatement.statements.filter(
                (node) =>
                    ts.isExpressionStatement(node) &&
                    ts.isCallExpression(node.expression) &&
                    node.expression.expression.getText() === 'result.push',
            ),
            `${flag} producer push`,
        );
        exact(push, expected, `${flag} producer push`);
    }
    if(find(block, (node) => ts.isIdentifier(node) && node.text === 'result').length !== 4) {
        throw new Error('unexpected accessor producer result alias or reference');
    }
}

// Bind the exact input in isolation. Import aliases have a local symbol
// even without resolving their modules, so planning needs only this text.
// The directory is a fixed virtual one and holds no directories, so the
// host never reads the machine it runs on.
function bindingChecker(source) {
    const options = { noResolve: true, noLib: true, types: [] };
    const host = {
        ...ts.createCompilerHost(options),
        getCurrentDirectory: () => '/',
        directoryExists: () => false,
        getSourceFile: (name) => (name === file ? source : undefined),
        fileExists: (name) => name === file,
        readFile: (name) => (name === file ? source.text : undefined),
    };
    return ts.createProgram([file], options, host).getTypeChecker();
}

function stockArrayBinding(source, symbols) {
    const imports = source.statements.flatMap((node) => {
        if(
            !ts.isImportDeclaration(node) ||
            !ts.isStringLiteral(node.moduleSpecifier) ||
            node.moduleSpecifier.text !== './_namespaces/ts.js' ||
            node.importClause?.isTypeOnly
        )
            return [];
        const named = node.importClause?.namedBindings;
        return named && ts.isNamedImports(named)
            ? named.elements.filter(
                  (element) => element.name.text === 'isArray' && !element.propertyName && !element.isTypeOnly,
              )
            : [];
    });
    const specifier = one(imports, 'stock isArray import');
    const symbol = symbols.getSymbolAtLocation(specifier.name);
    if(symbol?.declarations?.length !== 1 || symbol.declarations[0] !== specifier) {
        throw new Error('unexpected stock isArray import binding');
    }
    return symbol;
}

function checkFactoryReferences(table, group, symbols) {
    const declarations = new Set(group.map((node) => node.name));
    const factory = symbols.getSymbolAtLocation(group[2].name);
    if(
        factory?.declarations?.length !== group.length ||
        group.some((node) => symbols.getSymbolAtLocation(node.name) !== factory)
    ) {
        throw new Error('unexpected makeSerializePropertySymbol binding');
    }
    const callees = [
        ['serializePropertySymbolForClass', ts.SyntaxKind.TrueKeyword],
        ['serializePropertySymbolForInterfaceWorker', ts.SyntaxKind.FalseKeyword],
    ].map(([name, mode]) => {
        const binding = one(
            find(table, (node) => ts.isVariableDeclaration(node) && node.name.getText() === name),
            name,
        );
        const call = binding.initializer;
        if(
            !call ||
            !ts.isCallExpression(call) ||
            !ts.isIdentifier(call.expression) ||
            symbols.getSymbolAtLocation(call.expression) !== factory ||
            call.arguments.at(-1)?.kind !== mode
        ) {
            throw new Error(`unexpected ${name} factory binding`);
        }
        return call.expression;
    });
    const references = find(
        table,
        (node) =>
            ts.isIdentifier(node) &&
            node.text === 'makeSerializePropertySymbol' &&
            !declarations.has(node) &&
            (ts.isShorthandPropertyAssignment(node.parent)
                ? symbols.getShorthandAssignmentValueSymbol(node.parent)
                : symbols.getSymbolAtLocation(node)) === factory,
    );
    if(references.length !== callees.length || callees.some((node) => !references.includes(node))) {
        throw new Error('unexpected makeSerializePropertySymbol reference or alias');
    }
}

function checkReaders(table, symbols, arrayBinding) {
    const callable = one(
        find(
            table,
            (node) => ts.isVariableDeclaration(node) && node.name.getText() === 'serializePropertySymbolForClass',
        ),
        'class serializer binding',
    );
    exact(
        callable.initializer,
        'makeSerializePropertySymbol<ClassElement>(factoryView.createPropertyDeclaration, SyntaxKind.MethodDeclaration, /*useAccessors*/ true)',
        'class serializer factory call',
    );
    const calls = find(
        table,
        (node) => ts.isCallExpression(node) && node.expression.getText() === 'serializePropertySymbolForClass',
    );
    if(
        calls.length !== 2 ||
        find(table, (node) => ts.isIdentifier(node) && node.text === 'serializePropertySymbolForClass').length !== 3
    ) {
        throw new Error('unexpected class serializer call or alias');
    }
    for(const [index, call] of calls.entries()) {
        const argument = index === 0 ? 'props[props.length - 1]!' : 'prop';
        exact(call, `serializePropertySymbolForClass(${argument}, isStatic!, baseType)`, 'class serializer call');
        const conditional = call.parent;
        const binding = conditional.parent;
        const statement = binding.parent.parent;
        if(
            !ts.isConditionalExpression(conditional) ||
            conditional.whenTrue !== call ||
            !ts.isVariableDeclaration(binding) ||
            binding.initializer !== conditional ||
            binding.name.getText() !== 'result' ||
            !ts.isVariableStatement(statement) ||
            !ts.isBlock(statement.parent)
        )
            throw new Error('unexpected class result binding');
        const block = statement.parent;
        const reader = block.statements[block.statements.indexOf(statement) + 1];
        if(
            !reader ||
            !ts.isIfStatement(reader) ||
            !ts.isBlock(reader.thenStatement) ||
            !reader.elseStatement ||
            !ts.isBlock(reader.elseStatement) ||
            reader.thenStatement.statements.length !== 1 ||
            reader.elseStatement.statements.length !== 1
        ) {
            throw new Error('unexpected class array reader');
        }
        exact(reader.expression, 'isArray(result)', 'class reader guard');
        if(symbols.getSymbolAtLocation(reader.expression.expression) !== arrayBinding) {
            throw new Error('unexpected class reader isArray binding');
        }
        exact(reader.thenStatement.statements[0], 'elements.push(...result);', 'class array spread');
        exact(reader.elseStatement.statements[0], 'elements.push(result);', 'class single element push');
        // Skip scopes containing the other local result binding.
        const uses = block.statements
            .slice(block.statements.indexOf(statement))
            .flatMap((node) => find(node, (value) => ts.isIdentifier(value) && value.text === 'result'));
        if(uses.length !== 4) throw new Error('unexpected class result alias or write');
    }
}

function plan(text) {
    if(/\r(?!\n)/.test(text)) throw new Error('checker.ts contains a bare CR');
    if(text.includes('\r\n') && /(?<!\r)\n/.test(text)) throw new Error('checker.ts contains mixed line endings');
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error('cannot parse checker.ts');
    const checker = named(source.statements, 'createTypeChecker');
    const builder = named(checker.body.statements, 'createNodeBuilder');
    const table = named(builder.body.statements, 'symbolTableToDeclarationStatements');
    const group = table.body.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === 'makeSerializePropertySymbol',
    );
    if(group.length !== 3) throw new Error('expected three makeSerializePropertySymbol declarations');
    const [classOverload, interfaceOverload, implementation] = group;
    if(classOverload.body || interfaceOverload.body || !implementation.body)
        throw new Error('unexpected factory overload group');
    for(const [node, mode] of [
        [classOverload, 'true'],
        [interfaceOverload, 'false'],
        [implementation, 'boolean'],
    ]) {
        const parameter = one(
            node.parameters.filter((p) => p.name.getText() === 'useAccessors'),
            `${mode} overload discriminator`,
        );
        exact(parameter, `useAccessors: ${mode}`, `${mode} overload discriminator`);
    }
    exact(interfaceOverload.type, resultSignature + 'T | T[]', 'interface overload return');
    const serializer = one(
        find(
            implementation.body,
            (node) => ts.isFunctionExpression(node) && node.name?.text === 'serializePropertySymbol',
        ),
        'returned serializer',
    );
    if(!ts.isReturnStatement(serializer.parent)) throw new Error('serializer is not returned directly');
    const symbols = bindingChecker(source);
    checkFactoryReferences(table, group, symbols);
    // Check bindings before testing the return annotations, including on replay.
    checkReaders(table, symbols, stockArrayBinding(source, symbols));
    const entries = [
        [classOverload.type, 'class overload return', true],
        [implementation.type, 'factory implementation return', true],
        [serializer.type, 'serializer return', false],
    ];
    const arms = entries.map(([type, label, factory]) => {
        exact(type, (factory ? resultSignature : '') + stock, label);
        if(factory && !ts.isFunctionTypeNode(type)) throw new Error(`expected a function type for ${label}`);
        const result = factory ? type.type : type;
        if(!ts.isUnionTypeNode(result)) throw new Error(`expected a union for ${label}`);
        const arm = one(result.types.filter(ts.isArrayTypeNode), `${label} array arm`);
        exact(arm, '(T | AccessorDeclaration)[]', `${label} array arm`);
        return { label, start: arm.getStart(source) };
    });
    checkProducer(serializer);
    let output = text;
    for(const { start } of arms.slice().reverse()) {
        output = output.slice(0, start) + 'readonly ' + output.slice(start);
    }
    return {
        output,
        slots: arms.map(({ label, start }) => {
            const position = source.getLineAndCharacterOfPosition(start);
            return `${label}: edited (${file}:${position.line + 1}:${position.character + 1}, local to createTypeChecker)`;
        }),
    };
}
const setPush = [
    'result.push(setTextRange(',
    '                                context,',
    '                                factory.createSetAccessorDeclaration(',
    '                                    factory.createModifiersFromModifierFlags(flag),',
    '                                    name,',
    '                                    [factory.createParameterDeclaration(',
    '                                        /*modifiers*/ undefined,',
    '                                        /*dotDotDotToken*/ undefined,',
    '                                        paramSymbol ? parameterToParameterDeclarationName(paramSymbol, getEffectiveParameterDeclaration(paramSymbol), context) : "value",',
    '                                        /*questionToken*/ undefined,',
    '                                        omitType ? undefined : serializeTypeForDeclaration(context, setterDeclaration, getWriteTypeOfSymbol(p), p),',
    '                                    )],',
    '                                    /*body*/ undefined,',
    '                                ),',
    '                                setterDeclaration ?? firstPropertyLikeDecl,',
    '                            ));',
].join('\n');
const getPush = [
    'result.push(setTextRange(',
    '                                context,',
    '                                factory.createGetAccessorDeclaration(',
    '                                    factory.createModifiersFromModifierFlags(flag),',
    '                                    name,',
    '                                    [],',
    '                                    omitType ? undefined : serializeTypeForDeclaration(context, getterDeclaration, getTypeOfSymbol(p), p),',
    '                                    /*body*/ undefined,',
    '                                ),',
    '                                getterDeclaration ?? firstPropertyLikeDecl,',
    '                            ));',
].join('\n');

module.exports = { plan };
if(require.main === module) {
    if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');
    const name = path.join(path.resolve(process.argv[2]), file);
    const text = fs.readFileSync(name, 'utf8');
    const { output, slots } = plan(text);
    if(fs.readFileSync(name, 'utf8') !== text) throw new Error(`source changed during adaptation: ${file}`);
    fs.writeFileSync(name, output);
    for(const slot of slots) console.log(slot);
}
