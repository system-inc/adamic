'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
assert.equal(ts.version, '6.0.3');

const files = [
    "src/compiler/checker.ts",
    "src/compiler/executeCommandLine.ts",
    "src/compiler/tsbuildPublic.ts"
];
const pins = [
    {
        "id": 1,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/createNodeBuilder/typeToTypeNodeWorker/getAccessStack",
        "name": "ids",
        "original": "const ids = [];",
        "annotation": "const ids: Identifier[] = [];",
        "evolved": "Identifier",
        "annotated": "Identifier",
        "members": [
            "Identifier"
        ],
        "names": [
            {
                "name": "Identifier",
                "declarations": [
                    "type Identifier from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "ids.unshift(state.right);",
            "ids.unshift(state);",
            "return ids;"
        ],
        "declarationPath": "Block@3/FirstStatement@1",
        "refPaths": [
            "Block@3/WhileStatement@2/Block@1/ExpressionStatement@0",
            "Block@3/ExpressionStatement@3",
            "Block@3/ReturnStatement@4"
        ]
    },
    {
        "id": 2,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/createNodeBuilder/symbolTableToDeclarationStatements/makeSerializePropertySymbol/serializePropertySymbol",
        "name": "results",
        "original": "const results = [];",
        "annotation": "const results: SignatureDeclaration[] = [];",
        "evolved": "SetAccessorDeclaration | MethodDeclaration | GetAccessorDeclaration | CallSignatureDeclaration | ConstructSignatureDeclaration | MethodSignature | IndexSignatureDeclaration | FunctionTypeNode | ConstructorTypeNode | JSDocFunctionType | FunctionDeclaration | ConstructorDeclaration | FunctionExpression | ArrowFunction",
        "annotated": "SignatureDeclaration",
        "members": [
            "ArrowFunction",
            "CallSignatureDeclaration",
            "ConstructSignatureDeclaration",
            "ConstructorDeclaration",
            "ConstructorTypeNode",
            "FunctionDeclaration",
            "FunctionExpression",
            "FunctionTypeNode",
            "GetAccessorDeclaration",
            "IndexSignatureDeclaration",
            "JSDocFunctionType",
            "MethodDeclaration",
            "MethodSignature",
            "SetAccessorDeclaration"
        ],
        "names": [
            {
                "name": "SignatureDeclaration",
                "declarations": [
                    "type SignatureDeclaration from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "results.push(setTextRange(context, decl, location));",
            "return results as unknown as T[];"
        ],
        "declarationPath": "Block@5/IfStatement@8/Block@1/FirstStatement@3",
        "refPaths": [
            "Block@5/IfStatement@8/Block@1/ForOfStatement@4/Block@2/ExpressionStatement@3",
            "Block@5/IfStatement@8/Block@1/ReturnStatement@5"
        ]
    },
    {
        "id": 3,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/createNodeBuilder/symbolTableToDeclarationStatements/serializeSignatures",
        "name": "results",
        "original": "const results = [];",
        "annotation": "const results: SignatureDeclaration[] = [];",
        "evolved": "SetAccessorDeclaration | MethodDeclaration | GetAccessorDeclaration | CallSignatureDeclaration | ConstructSignatureDeclaration | MethodSignature | IndexSignatureDeclaration | FunctionTypeNode | ConstructorTypeNode | JSDocFunctionType | FunctionDeclaration | ConstructorDeclaration | FunctionExpression | ArrowFunction",
        "annotated": "SignatureDeclaration",
        "members": [
            "ArrowFunction",
            "CallSignatureDeclaration",
            "ConstructSignatureDeclaration",
            "ConstructorDeclaration",
            "ConstructorTypeNode",
            "FunctionDeclaration",
            "FunctionExpression",
            "FunctionTypeNode",
            "GetAccessorDeclaration",
            "IndexSignatureDeclaration",
            "JSDocFunctionType",
            "MethodDeclaration",
            "MethodSignature",
            "SetAccessorDeclaration"
        ],
        "names": [
            {
                "name": "SignatureDeclaration",
                "declarations": [
                    "type SignatureDeclaration from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "results.push(setTextRange(context, decl, sig.declaration));",
            "return results;"
        ],
        "declarationPath": "Block@5/FirstStatement@2",
        "refPaths": [
            "Block@5/ForOfStatement@3/Block@2/ExpressionStatement@2",
            "Block@5/ReturnStatement@4"
        ]
    },
    {
        "id": 4,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/getUnionIndexInfos",
        "name": "result",
        "original": "const result = [];",
        "annotation": "const result: IndexInfo[] = [];",
        "evolved": "IndexInfo",
        "annotated": "IndexInfo",
        "members": [
            "IndexInfo"
        ],
        "names": [
            {
                "name": "IndexInfo",
                "declarations": [
                    "type IndexInfo from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "result.push(createIndexInfo(indexType, getUnionType(map(types, t => getIndexTypeOfType(t, indexType)!)), some(types, t => getIndexInfoOfType(t, indexType)!.isReadonly)));",
            "return result;"
        ],
        "declarationPath": "Block@3/IfStatement@1/Block@1/FirstStatement@0",
        "refPaths": [
            "Block@3/IfStatement@1/Block@1/ForOfStatement@1/Block@2/IfStatement@1/Block@1/ExpressionStatement@0",
            "Block@3/IfStatement@1/Block@1/ReturnStatement@2"
        ]
    },
    {
        "id": 5,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/createTupleTargetType",
        "name": "literalTypes",
        "original": "const literalTypes = [];",
        "annotation": "const literalTypes: NumberLiteralType[] = [];",
        "evolved": "NumberLiteralType",
        "annotated": "NumberLiteralType",
        "members": [
            "NumberLiteralType"
        ],
        "names": [
            {
                "name": "NumberLiteralType",
                "declarations": [
                    "type NumberLiteralType from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "literalTypes.push(getNumberLiteralType(i));",
            "lengthSymbol.links.type = getUnionType(literalTypes);"
        ],
        "declarationPath": "Block@5/IfStatement@8/Block@2/FirstStatement@0",
        "refPaths": [
            "Block@5/IfStatement@8/Block@2/ForStatement@1/ExpressionStatement@3",
            "Block@5/IfStatement@8/Block@2/ExpressionStatement@2"
        ]
    },
    {
        "id": 6,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/getVariancesWorker",
        "name": "variances",
        "original": "const variances = [];",
        "annotation": "const variances: VarianceFlags[] = [];",
        "evolved": "VarianceFlags",
        "annotated": "VarianceFlags",
        "members": [
            "VarianceFlags.AllowsStructuralFallback",
            "VarianceFlags.Bivariant",
            "VarianceFlags.Contravariant",
            "VarianceFlags.Covariant",
            "VarianceFlags.Independent",
            "VarianceFlags.Invariant",
            "VarianceFlags.Unmeasurable",
            "VarianceFlags.Unreliable",
            "VarianceFlags.VarianceMask"
        ],
        "names": [
            {
                "name": "VarianceFlags",
                "declarations": [
                    "VarianceFlags from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "variances.push(variance);",
            "links.variances = variances;",
            "tracing?.pop({ variances: variances.map(Debug.formatVariance) });"
        ],
        "declarationPath": "Block@4/IfStatement@1/Block@1/FirstStatement@5",
        "refPaths": [
            "Block@4/IfStatement@1/Block@1/ForOfStatement@6/Block@2/ExpressionStatement@3",
            "Block@4/IfStatement@1/Block@1/ExpressionStatement@8",
            "Block@4/IfStatement@1/Block@1/ExpressionStatement@9"
        ]
    },
    {
        "id": 7,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/isMemberOfStringMapping",
        "name": "mappingStack",
        "original": "const mappingStack = [];",
        "annotation": "const mappingStack: Symbol[] = [];",
        "evolved": "Symbol",
        "annotated": "Symbol",
        "members": [
            "Symbol"
        ],
        "names": [
            {
                "name": "Symbol",
                "declarations": [
                    "type Symbol from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "mappingStack.unshift(target.symbol);",
            "const mappedSource = reduceLeft(mappingStack, (memo, value) => getStringMappingType(value, memo), source);"
        ],
        "declarationPath": "Block@4/IfStatement@2/Block@1/FirstStatement@0",
        "refPaths": [
            "Block@4/IfStatement@2/Block@1/WhileStatement@1/Block@1/ExpressionStatement@0",
            "Block@4/IfStatement@2/Block@1/FirstStatement@2"
        ]
    },
    {
        "id": 8,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/checkObjectLiteral/createObjectLiteralType",
        "name": "indexInfos",
        "original": "const indexInfos = [];",
        "annotation": "const indexInfos: IndexInfo[] = [];",
        "evolved": "IndexInfo",
        "annotated": "IndexInfo",
        "members": [
            "IndexInfo"
        ],
        "names": [
            {
                "name": "IndexInfo",
                "declarations": [
                    "type IndexInfo from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "indexInfos.push(getObjectLiteralIndexInfo(isReadonly, offset, propertiesArray, stringType));",
            "indexInfos.push(getObjectLiteralIndexInfo(isReadonly, offset, propertiesArray, numberType));",
            "indexInfos.push(getObjectLiteralIndexInfo(isReadonly, offset, propertiesArray, esSymbolType));",
            "const result = createAnonymousType(node.symbol, propertiesTable, emptyArray, emptyArray, indexInfos);"
        ],
        "declarationPath": "Block@1/FirstStatement@0",
        "refPaths": [
            "Block@1/IfStatement@2/ExpressionStatement@1",
            "Block@1/IfStatement@3/ExpressionStatement@1",
            "Block@1/IfStatement@4/ExpressionStatement@1",
            "Block@1/FirstStatement@5"
        ]
    },
    {
        "id": 9,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/getSpreadArgumentType",
        "name": "names",
        "original": "const names = [];",
        "annotation": "const names: (NamedTupleMember | ParameterDeclaration | undefined)[] = [];",
        "evolved": "NamedTupleMember | ParameterDeclaration | undefined",
        "annotated": "NamedTupleMember | ParameterDeclaration | undefined",
        "members": [
            "NamedTupleMember",
            "ParameterDeclaration",
            "undefined"
        ],
        "names": [
            {
                "name": "NamedTupleMember",
                "declarations": [
                    "type NamedTupleMember from \"./_namespaces/ts.js\""
                ]
            },
            {
                "name": "ParameterDeclaration",
                "declarations": [
                    "type ParameterDeclaration from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "names.push((arg as SyntheticExpression).tupleNameSource!);",
            "names.push(undefined);",
            "return createTupleType(types, flags, inConstContext && !someType(restType, isMutableArrayLikeType), names);"
        ],
        "declarationPath": "Block@7/FirstStatement@4",
        "refPaths": [
            "Block@7/ForStatement@5/Block@3/IfStatement@2/Block@1/ExpressionStatement@0",
            "Block@7/ForStatement@5/Block@3/IfStatement@2/Block@2/ExpressionStatement@0",
            "Block@7/ReturnStatement@6"
        ]
    },
    {
        "id": 10,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/getRestTypeAtPosition",
        "name": "types",
        "original": "const types = [];",
        "annotation": "const types: Type[] = [];",
        "evolved": "Type",
        "annotated": "Type",
        "members": [
            "Type"
        ],
        "names": [
            {
                "name": "Type",
                "declarations": [
                    "type Type from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "types.push(getTypeAtPosition(source, i));",
            "types.push(restType);",
            "return createTupleType(types, flags, readonly, names);"
        ],
        "declarationPath": "Block@5/FirstStatement@4",
        "refPaths": [
            "Block@5/ForStatement@7/Block@3/IfStatement@0/Block@1/ExpressionStatement@0",
            "Block@5/ForStatement@7/Block@3/IfStatement@0/Block@2/ExpressionStatement@0",
            "Block@5/ReturnStatement@8"
        ]
    },
    {
        "id": 11,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/getRestTypeAtPosition",
        "name": "flags",
        "original": "const flags = [];",
        "annotation": "const flags: ElementFlags[] = [];",
        "evolved": "ElementFlags",
        "annotated": "ElementFlags",
        "members": [
            "ElementFlags.Fixed",
            "ElementFlags.NonRequired",
            "ElementFlags.NonRest",
            "ElementFlags.Optional",
            "ElementFlags.Required",
            "ElementFlags.Rest",
            "ElementFlags.Variable",
            "ElementFlags.Variadic"
        ],
        "names": [
            {
                "name": "ElementFlags",
                "declarations": [
                    "ElementFlags from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "flags.push(i < minArgumentCount ? ElementFlags.Required : ElementFlags.Optional);",
            "flags.push(ElementFlags.Variadic);",
            "return createTupleType(types, flags, readonly, names);"
        ],
        "declarationPath": "Block@5/FirstStatement@5",
        "refPaths": [
            "Block@5/ForStatement@7/Block@3/IfStatement@0/Block@1/ExpressionStatement@1",
            "Block@5/ForStatement@7/Block@3/IfStatement@0/Block@2/ExpressionStatement@1",
            "Block@5/ReturnStatement@8"
        ]
    },
    {
        "id": 12,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/getRestTypeAtPosition",
        "name": "names",
        "original": "const names = [];",
        "annotation": "const names: (NamedTupleMember | ParameterDeclaration | undefined)[] = [];",
        "evolved": "NamedTupleMember | ParameterDeclaration | undefined",
        "annotated": "NamedTupleMember | ParameterDeclaration | undefined",
        "members": [
            "NamedTupleMember",
            "ParameterDeclaration",
            "undefined"
        ],
        "names": [
            {
                "name": "NamedTupleMember",
                "declarations": [
                    "type NamedTupleMember from \"./_namespaces/ts.js\""
                ]
            },
            {
                "name": "ParameterDeclaration",
                "declarations": [
                    "type ParameterDeclaration from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "names.push(getNameableDeclarationAtPosition(source, i));",
            "return createTupleType(types, flags, readonly, names);"
        ],
        "declarationPath": "Block@5/FirstStatement@6",
        "refPaths": [
            "Block@5/ForStatement@7/Block@3/ExpressionStatement@1",
            "Block@5/ReturnStatement@8"
        ]
    },
    {
        "id": 13,
        "file": "src/compiler/checker.ts",
        "chain": "createTypeChecker/checkTemplateExpression",
        "name": "types",
        "original": "const types = [];",
        "annotation": "const types: Type[] = [];",
        "evolved": "Type",
        "annotated": "Type",
        "members": [
            "Type"
        ],
        "names": [
            {
                "name": "Type",
                "declarations": [
                    "type Type from \"./_namespaces/ts.js\""
                ]
            }
        ],
        "refs": [
            "types.push(isTypeAssignableTo(type, templateConstraintType) ? type : stringType);",
            "return getTemplateLiteralType(texts, types);"
        ],
        "declarationPath": "Block@3/FirstStatement@1",
        "refPaths": [
            "Block@3/ForOfStatement@2/Block@2/ExpressionStatement@3",
            "Block@3/IfStatement@5/Block@1/ReturnStatement@0"
        ]
    },
    {
        "id": 14,
        "file": "src/compiler/executeCommandLine.ts",
        "chain": "generateOptionOutput/getPrettyOutput",
        "name": "res",
        "original": "const res = [];",
        "annotation": "const res: string[] = [];",
        "evolved": "string",
        "annotated": "string",
        "members": [
            "string"
        ],
        "names": [],
        "refs": [
            "res.push(`${curLeft}${curRight}`);",
            "return res;"
        ],
        "declarationPath": "Block@7/FirstStatement@0",
        "refPaths": [
            "Block@7/WhileStatement@4/Block@1/ExpressionStatement@4",
            "Block@7/ReturnStatement@5"
        ]
    }
];

function find(root, predicate, descend = () => true) {
    const found = [];
    function visit(node) {
        if (predicate(node)) found.push(node);
        if (descend(node)) ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function one(nodes, label) {
    assert.equal(nodes.length, 1, label + ': expected one match');
    return nodes[0];
}

function binds(binding, name) {
    if (ts.isIdentifier(binding)) return binding.text === name;
    return binding.elements.some(element => ts.isBindingElement(element) && binds(element.name, name));
}

function locate(source, pin) {
    const [outerName, ...chain] = pin.chain.split('/');
    const outer = one(source.statements.filter(node =>
        ts.isFunctionDeclaration(node) && node.body && node.name?.text === outerName), outerName);
    const owner = chain.reduce((parent, name) => one(
        find(parent.body, node => ts.isFunctionLike(node) && node.body && node.name?.text === name,
            node => !ts.isFunctionLike(node)), name), outer);
    const declaration = one(find(owner.body, node => ts.isVariableDeclaration(node) &&
        binds(node.name, pin.name), node => !ts.isFunctionLike(node)),
    owner.name.text + ' ' + pin.name + ' declaration');
    assert(ts.isIdentifier(declaration.name), pin.name + ': expected identifier binding');
    return {owner, declaration};
}

function programOf(tree, texts = {}) {
    const tsPackage = require.resolve(process.env.CENSUS_TYPESCRIPT || 'typescript');
    const nodeTypes = require.resolve('@types/node/package.json', {paths: [path.dirname(tsPackage)]});
    const options = {
        types: ['node'], typeRoots: [path.dirname(path.dirname(nodeTypes))],
        composite: false, isolatedDeclarations: false, noEmit: true, incremental: false,
        emitDeclarationOnly: false, declarationMap: false,
    };
    const config = ts.getParsedCommandLineOfConfigFile(path.join(tree, 'src/compiler/tsconfig.json'), options,
        {...ts.sys, onUnRecoverableConfigFileDiagnostic: d => {
            throw new Error(ts.flattenDiagnosticMessageText(d.messageText, '\n'));
        }});
    assert(config && config.errors.length === 0, 'compiler tsconfig');
    const host = ts.createCompilerHost(config.options, true);
    const load = host.getSourceFile;
    host.getSourceFile = (file, languageVersion, ...args) => {
        const text = texts[path.relative(tree, file)];
        return text === undefined ? load(file, languageVersion, ...args) :
            ts.createSourceFile(file, text, languageVersion, true);
    };
    return ts.createProgram(config.fileNames, config.options, host);
}

function references(owner, declaration, checker) {
    const binding = checker.getSymbolAtLocation(declaration.name);
    assert(binding, declaration.name.text + ': missing binding');
    return find(owner.body, node => ts.isIdentifier(node) && node !== declaration.name &&
        (ts.isShorthandPropertyAssignment(node.parent) && node.parent.name === node
            ? checker.getShorthandAssignmentValueSymbol(node.parent)
            : checker.getSymbolAtLocation(node)) === binding);
}

function isWrite(ref) {
    let receiver = ref;
    if (ts.isBinaryExpression(ref.parent) && ref.parent.left === ref &&
        ref.parent.operatorToken.kind === ts.SyntaxKind.BarBarEqualsToken &&
        ts.isParenthesizedExpression(ref.parent.parent)) {
        receiver = ref.parent.parent;
    }
    const access = receiver.parent;
    return ts.isPropertyAccessExpression(access) && access.expression === receiver &&
        (access.name.text === 'push' || access.name.text === 'unshift') &&
        ts.isCallExpression(access.parent) && access.parent.expression === access;
}

function statement(node) {
    while (!ts.isStatement(node)) node = node.parent;
    return node;
}

function statementPath(body, node) {
    const steps = [];
    for (let current = node; ; current = current.parent) {
        if (ts.isStatement(current) || ts.isBlock(current) || ts.isCaseClause(current) ||
            ts.isDefaultClause(current) || ts.isCatchClause(current) || ts.isFunctionLike(current)) {
            const children = [];
            ts.forEachChild(current.parent, child => { children.push(child); });
            const index = children.indexOf(current);
            assert(index >= 0, 'statement path child');
            steps.push(ts.SyntaxKind[current.kind] + '@' + index);
        }
        if (current === body) return steps.reverse().join('/');
    }
}

function finalRead(refs, label) {
    const last = refs.at(-1);
    const write = refs.findLast(isWrite);
    assert(last && write && last.getStart() > write.getStart(), label + ': missing read after final write');
    return last;
}

function element(type, checker) {
    const branches = type.isUnion() ? type.types.filter(t => !(t.flags & ts.TypeFlags.Undefined)) : [type];
    const array = one(branches, 'array alternative');
    assert(checker.isArrayType(array), 'expected array type, got ' + checker.typeToString(array));
    return one(checker.getTypeArguments(array), 'element');
}

function containsAny(type, checker) {
    if (type.flags & ts.TypeFlags.Any) return true;
    if (type.isUnionOrIntersection()) return type.types.some(part => containsAny(part, checker));
    if (checker.isArrayType(type) || checker.isTupleType(type))
        return checker.getTypeArguments(type).some(part => containsAny(part, checker));
    if ((type.objectFlags & ts.ObjectFlags.Anonymous) && !type.aliasSymbol && type.symbol?.name === '__object')
        return checker.getPropertiesOfType(type).some(prop => containsAny(checker.getTypeOfSymbol(prop), checker));
    return false;
}

function printed(type, checker, node) {
    return checker.typeToString(type, node, ts.TypeFormatFlags.NoTruncation);
}

function members(type, checker, node) {
    return (type.isUnion() ? type.types : [type]).map(part => printed(part, checker, node)).sort();
}

function checkNames(pin, source, declaration, checker) {
    for (const {name, declarations} of pin.names) {
        const symbol = checker.resolveName(name, declaration, ts.SymbolFlags.Type, false);
        const actual = symbol?.declarations?.filter(node => node.getSourceFile() === source)
            .map(node => {
                const top = ts.isImportSpecifier(node) ? node.parent.parent.parent : node;
                assert(top.parent === source, name + ': shadowed type');
                return nameDeclaration(node);
            });
        assert(JSON.stringify(actual) === JSON.stringify(declarations), name + ': type binding drift');
    }
}

function nameDeclaration(node) {
    if (ts.isImportSpecifier(node)) {
        return node.getText() + ' from ' + node.parent.parent.parent.moduleSpecifier.getText();
    }
    return ts.SyntaxKind[node.kind] + ' ' + node.name?.getText();
}

function plan(texts, tree) {
    for (const file of files) {
        const text = texts[file];
        if (/\r(?!\n)/.test(text) || (text.includes('\r\n') && /(?<!\r)\n/.test(text))) {
            throw new Error(file + ': mixed line endings');
        }
    }
    const root = path.resolve(tree);
    const program = programOf(root, texts);
    const checker = program.getTypeChecker();
    for (const file of files) {
        const source = program.getSourceFile(path.join(root, file));
        assert(source && !source.parseDiagnostics.length, file + ': invalid source');
    }
    const edits = pins.map(pin => {
        const source = program.getSourceFile(path.join(root, pin.file));
        const {owner, declaration} = locate(source, pin);
        const label = owner.name.text + ' ' + pin.name;
        assert.equal(statementPath(owner.body, statement(declaration)), pin.declarationPath,
            label + ': declaration path drift');
        const list = declaration.parent;
        assert(ts.isVariableDeclarationList(list) && list.declarations.length === 1 &&
            (list.flags & ts.NodeFlags.Const) && ts.isVariableStatement(list.parent) &&
            declaration.initializer && ts.isArrayLiteralExpression(declaration.initializer) &&
            declaration.initializer.elements.length === 0, pin.name + ': expected const empty array');
        const node = list.parent;
        const text = node.getText(source);
        assert(text === pin.original || text === pin.annotation, pin.name + ': declaration text drift');
        return {pin, source, owner, declaration, node, adapted: text === pin.annotation};
    });
    const adapted = edits.filter(edit => edit.adapted).length;
    assert(adapted === 0 || adapted === edits.length, 'partly adapted input');

    for (const {pin, source, owner, declaration} of edits) {
        const label = owner.name.text + ' ' + pin.name;
        checkNames(pin, source, declaration, checker);
        const refs = references(owner, declaration, checker);
        const last = finalRead(refs, label);
        const type = element(checker.getTypeAtLocation(last), checker);
        assert(!containsAny(type, checker), label + ': evolved element contains any');
        const rendered = printed(type, checker, last);
        const expected = adapted ? pin.annotated : pin.evolved;
        assert(rendered === expected && JSON.stringify(members(type, checker, last)) === JSON.stringify(pin.members),
            label + ': evolved element drift: ' + rendered);
        const actualRefs = refs.map(ref => statement(ref).getText(source).replaceAll('\r\n', '\n'));
        assert(JSON.stringify(actualRefs) === JSON.stringify(pin.refs), label + ': reference drift');
        const actualPaths = refs.map(ref => statementPath(owner.body, statement(ref)));
        assert.equal(JSON.stringify(actualPaths), JSON.stringify(pin.refPaths), label + ': reference path drift');
    }
    if (adapted) return texts;
    const output = {...texts};
    for (const {pin, node} of edits.sort((left, right) => right.node.pos - left.node.pos)) {
        const text = output[pin.file];
        output[pin.file] = text.slice(0, node.getStart()) + pin.annotation + text.slice(node.end);
    }
    return output;
}

module.exports = {plan};
if (require.main === module) {
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs <tree>');
    const tree = path.resolve(process.argv[2]);
    const inputs = Object.fromEntries(files.map(file => [file, fs.readFileSync(path.join(tree, file), 'utf8')]));
    const output = plan(inputs, tree);
    const changes = files.filter(file => inputs[file] !== output[file]);
    for (const file of files) {
        assert(fs.readFileSync(path.join(tree, file), 'utf8') === inputs[file], file + ': changed during planning');
    }
    for (const file of changes) fs.writeFileSync(path.join(tree, file), output[file]);
    console.log(JSON.stringify({files: changes.length, edits: changes.length ? pins.length : 0,
        javascriptChanging: false}));
}
