'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { execFileSync, spawnSync } = require('node:child_process');
const os = require('node:os');
const { plan } = require('./adapt.cjs');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
assert.equal(ts.version, '6.0.3');

const files = ['src/compiler/checker.ts', 'src/compiler/executeCommandLine.ts', 'src/compiler/tsbuildPublic.ts'];
const pins = [
    {
        id: 1,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/createNodeBuilder/typeToTypeNodeWorker/getAccessStack',
        name: 'ids',
        original: 'const ids = [];',
        annotation: 'const ids: Identifier[] = [];',
        evolved: 'Identifier',
        annotated: 'Identifier',
        members: ['Identifier'],
        annotationType: 'Identifier[]',
        lastRead: 'return ids;',
    },
    {
        id: 2,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/createNodeBuilder/symbolTableToDeclarationStatements/makeSerializePropertySymbol/serializePropertySymbol',
        name: 'results',
        original: 'const results = [];',
        annotation: 'const results: SignatureDeclaration[] = [];',
        evolved:
            'SetAccessorDeclaration | MethodDeclaration | GetAccessorDeclaration | CallSignatureDeclaration | ConstructSignatureDeclaration | MethodSignature | IndexSignatureDeclaration | FunctionTypeNode | ConstructorTypeNode | JSDocFunctionType | FunctionDeclaration | ConstructorDeclaration | FunctionExpression | ArrowFunction',
        annotated: 'SignatureDeclaration',
        members: [
            'ArrowFunction',
            'CallSignatureDeclaration',
            'ConstructSignatureDeclaration',
            'ConstructorDeclaration',
            'ConstructorTypeNode',
            'FunctionDeclaration',
            'FunctionExpression',
            'FunctionTypeNode',
            'GetAccessorDeclaration',
            'IndexSignatureDeclaration',
            'JSDocFunctionType',
            'MethodDeclaration',
            'MethodSignature',
            'SetAccessorDeclaration',
        ],
        annotationType: 'SignatureDeclaration[]',
        lastRead: 'return results as unknown as T[];',
    },
    {
        id: 3,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/createNodeBuilder/symbolTableToDeclarationStatements/serializeSignatures',
        name: 'results',
        original: 'const results = [];',
        annotation: 'const results: SignatureDeclaration[] = [];',
        evolved:
            'SetAccessorDeclaration | MethodDeclaration | GetAccessorDeclaration | CallSignatureDeclaration | ConstructSignatureDeclaration | MethodSignature | IndexSignatureDeclaration | FunctionTypeNode | ConstructorTypeNode | JSDocFunctionType | FunctionDeclaration | ConstructorDeclaration | FunctionExpression | ArrowFunction',
        annotated: 'SignatureDeclaration',
        members: [
            'ArrowFunction',
            'CallSignatureDeclaration',
            'ConstructSignatureDeclaration',
            'ConstructorDeclaration',
            'ConstructorTypeNode',
            'FunctionDeclaration',
            'FunctionExpression',
            'FunctionTypeNode',
            'GetAccessorDeclaration',
            'IndexSignatureDeclaration',
            'JSDocFunctionType',
            'MethodDeclaration',
            'MethodSignature',
            'SetAccessorDeclaration',
        ],
        annotationType: 'SignatureDeclaration[]',
        lastRead: 'return results;',
    },
    {
        id: 4,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/getUnionIndexInfos',
        name: 'result',
        original: 'const result = [];',
        annotation: 'const result: IndexInfo[] = [];',
        evolved: 'IndexInfo',
        annotated: 'IndexInfo',
        members: ['IndexInfo'],
        annotationType: 'IndexInfo[]',
        lastRead: 'return result;',
    },
    {
        id: 5,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/createTupleTargetType',
        name: 'literalTypes',
        original: 'const literalTypes = [];',
        annotation: 'const literalTypes: NumberLiteralType[] = [];',
        evolved: 'NumberLiteralType',
        annotated: 'NumberLiteralType',
        members: ['NumberLiteralType'],
        annotationType: 'NumberLiteralType[]',
        lastRead: 'lengthSymbol.links.type = getUnionType(literalTypes);',
    },
    {
        id: 6,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/getVariancesWorker',
        name: 'variances',
        original: 'const variances = [];',
        annotation: 'const variances: VarianceFlags[] = [];',
        evolved: 'VarianceFlags',
        annotated: 'VarianceFlags',
        members: [
            'VarianceFlags.AllowsStructuralFallback',
            'VarianceFlags.Bivariant',
            'VarianceFlags.Contravariant',
            'VarianceFlags.Covariant',
            'VarianceFlags.Independent',
            'VarianceFlags.Invariant',
            'VarianceFlags.Unmeasurable',
            'VarianceFlags.Unreliable',
            'VarianceFlags.VarianceMask',
        ],
        annotationType: 'VarianceFlags[]',
        lastRead: 'tracing?.pop({ variances: variances.map(Debug.formatVariance) });',
    },
    {
        id: 7,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/isMemberOfStringMapping',
        name: 'mappingStack',
        original: 'const mappingStack = [];',
        annotation: 'const mappingStack: Symbol[] = [];',
        evolved: 'Symbol',
        annotated: 'Symbol',
        members: ['Symbol'],
        annotationType: 'Symbol[]',
        lastRead:
            'const mappedSource = reduceLeft(mappingStack, (memo, value) => getStringMappingType(value, memo), source);',
    },
    {
        id: 8,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/checkObjectLiteral/createObjectLiteralType',
        name: 'indexInfos',
        original: 'const indexInfos = [];',
        annotation: 'const indexInfos: IndexInfo[] = [];',
        evolved: 'IndexInfo',
        annotated: 'IndexInfo',
        members: ['IndexInfo'],
        annotationType: 'IndexInfo[]',
        lastRead:
            'const result = createAnonymousType(node.symbol, propertiesTable, emptyArray, emptyArray, indexInfos);',
    },
    {
        id: 9,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/getSpreadArgumentType',
        name: 'names',
        original: 'const names = [];',
        annotation: 'const names: (NamedTupleMember | ParameterDeclaration | undefined)[] = [];',
        evolved: 'NamedTupleMember | ParameterDeclaration | undefined',
        annotated: 'NamedTupleMember | ParameterDeclaration | undefined',
        members: ['NamedTupleMember', 'ParameterDeclaration', 'undefined'],
        annotationType: '(NamedTupleMember | ParameterDeclaration | undefined)[]',
        lastRead:
            'return createTupleType(types, flags, inConstContext && !someType(restType, isMutableArrayLikeType), names);',
    },
    {
        id: 10,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/getRestTypeAtPosition',
        name: 'types',
        original: 'const types = [];',
        annotation: 'const types: Type[] = [];',
        evolved: 'Type',
        annotated: 'Type',
        members: ['Type'],
        annotationType: 'Type[]',
        lastRead: 'return createTupleType(types, flags, readonly, names);',
    },
    {
        id: 11,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/getRestTypeAtPosition',
        name: 'flags',
        original: 'const flags = [];',
        annotation: 'const flags: ElementFlags[] = [];',
        evolved: 'ElementFlags',
        annotated: 'ElementFlags',
        members: [
            'ElementFlags.Fixed',
            'ElementFlags.NonRequired',
            'ElementFlags.NonRest',
            'ElementFlags.Optional',
            'ElementFlags.Required',
            'ElementFlags.Rest',
            'ElementFlags.Variable',
            'ElementFlags.Variadic',
        ],
        annotationType: 'ElementFlags[]',
        lastRead: 'return createTupleType(types, flags, readonly, names);',
    },
    {
        id: 12,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/getRestTypeAtPosition',
        name: 'names',
        original: 'const names = [];',
        annotation: 'const names: (NamedTupleMember | ParameterDeclaration | undefined)[] = [];',
        evolved: 'NamedTupleMember | ParameterDeclaration | undefined',
        annotated: 'NamedTupleMember | ParameterDeclaration | undefined',
        members: ['NamedTupleMember', 'ParameterDeclaration', 'undefined'],
        annotationType: '(NamedTupleMember | ParameterDeclaration | undefined)[]',
        lastRead: 'return createTupleType(types, flags, readonly, names);',
    },
    {
        id: 13,
        file: 'src/compiler/checker.ts',
        chain: 'createTypeChecker/checkTemplateExpression',
        name: 'types',
        original: 'const types = [];',
        annotation: 'const types: Type[] = [];',
        evolved: 'Type',
        annotated: 'Type',
        members: ['Type'],
        annotationType: 'Type[]',
        lastRead: 'return getTemplateLiteralType(texts, types);',
    },
    {
        id: 14,
        file: 'src/compiler/executeCommandLine.ts',
        chain: 'generateOptionOutput/getPrettyOutput',
        name: 'res',
        original: 'const res = [];',
        annotation: 'const res: string[] = [];',
        evolved: 'string',
        annotated: 'string',
        members: ['string'],
        annotationType: 'string[]',
        lastRead: 'return res;',
    },
];

function find(root, predicate, descend = () => true) {
    const found = [];
    function visit(node) {
        if(predicate(node)) found.push(node);
        if(descend(node)) ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function one(nodes, label) {
    assert.equal(nodes.length, 1, label + ': expected one match');
    return nodes[0];
}

function binds(binding, name) {
    if(ts.isIdentifier(binding)) return binding.text === name;
    return binding.elements.some((element) => ts.isBindingElement(element) && binds(element.name, name));
}

function locate(source, pin) {
    const [outerName, ...chain] = pin.chain.split('/');
    const outer = one(
        source.statements.filter(
            (node) => ts.isFunctionDeclaration(node) && node.body && node.name?.text === outerName,
        ),
        outerName,
    );
    const owner = chain.reduce(
        (parent, name) =>
            one(
                find(
                    parent.body,
                    (node) => ts.isFunctionLike(node) && node.body && node.name?.text === name,
                    (node) => !ts.isFunctionLike(node),
                ),
                name,
            ),
        outer,
    );
    const declaration = one(
        find(
            owner.body,
            (node) => ts.isVariableDeclaration(node) && binds(node.name, pin.name),
            (node) => !ts.isFunctionLike(node),
        ),
        owner.name.text + ' ' + pin.name + ' declaration',
    );
    assert(ts.isIdentifier(declaration.name), pin.name + ': expected identifier binding');
    return { owner, declaration };
}

function programOf(tree, texts = {}) {
    const tsPackage = require.resolve(process.env.CENSUS_TYPESCRIPT || 'typescript');
    const nodeTypes = require.resolve('@types/node/package.json', { paths: [path.dirname(tsPackage)] });
    const options = {
        types: ['node'],
        typeRoots: [path.dirname(path.dirname(nodeTypes))],
        composite: false,
        isolatedDeclarations: false,
        noEmit: true,
        incremental: false,
        emitDeclarationOnly: false,
        declarationMap: false,
    };
    const config = ts.getParsedCommandLineOfConfigFile(path.join(tree, 'src/compiler/tsconfig.json'), options, {
        ...ts.sys,
        onUnRecoverableConfigFileDiagnostic: (d) => {
            throw new Error(ts.flattenDiagnosticMessageText(d.messageText, '\n'));
        },
    });
    assert(config && config.errors.length === 0, 'compiler tsconfig');
    const host = ts.createCompilerHost(config.options, true);
    const load = host.getSourceFile;
    host.getSourceFile = (file, languageVersion, ...args) => {
        const text = texts[path.relative(tree, file)];
        return text === undefined
            ? load(file, languageVersion, ...args)
            : ts.createSourceFile(file, text, languageVersion, true);
    };
    return ts.createProgram(config.fileNames, config.options, host);
}

function references(owner, declaration, checker) {
    const binding = checker.getSymbolAtLocation(declaration.name);
    assert(binding, declaration.name.text + ': missing binding');
    return find(
        owner.body,
        (node) =>
            ts.isIdentifier(node) &&
            node !== declaration.name &&
            (ts.isShorthandPropertyAssignment(node.parent) && node.parent.name === node
                ? checker.getShorthandAssignmentValueSymbol(node.parent)
                : checker.getSymbolAtLocation(node)) === binding,
    );
}

function isWrite(ref) {
    let receiver = ref;
    if(
        ts.isBinaryExpression(ref.parent) &&
        ref.parent.left === ref &&
        ref.parent.operatorToken.kind === ts.SyntaxKind.BarBarEqualsToken &&
        ts.isParenthesizedExpression(ref.parent.parent)
    ) {
        receiver = ref.parent.parent;
    }
    const access = receiver.parent;
    return (
        ts.isPropertyAccessExpression(access) &&
        access.expression === receiver &&
        (access.name.text === 'push' || access.name.text === 'unshift') &&
        ts.isCallExpression(access.parent) &&
        access.parent.expression === access
    );
}

function statement(node) {
    while(!ts.isStatement(node)) node = node.parent;
    return node;
}

function finalRead(refs, label) {
    const last = refs.at(-1);
    const write = refs.findLast(isWrite);
    assert(last && write && last.getStart() > write.getStart(), label + ': missing read after final write');
    return last;
}

function element(type, checker) {
    const branches = type.isUnion() ? type.types.filter((t) => !(t.flags & ts.TypeFlags.Undefined)) : [type];
    const array = one(branches, 'array alternative');
    assert(checker.isArrayType(array), 'expected array type, got ' + checker.typeToString(array));
    return one(checker.getTypeArguments(array), 'element');
}

function containsAny(type, checker) {
    if(type.flags & ts.TypeFlags.Any) return true;
    if(type.isUnionOrIntersection()) return type.types.some((part) => containsAny(part, checker));
    if(checker.isArrayType(type) || checker.isTupleType(type))
        return checker.getTypeArguments(type).some((part) => containsAny(part, checker));
    if(type.objectFlags & ts.ObjectFlags.Anonymous && !type.aliasSymbol && type.symbol?.name === '__object')
        return checker.getPropertiesOfType(type).some((prop) => containsAny(checker.getTypeOfSymbol(prop), checker));
    return false;
}

function printed(type, checker, node) {
    return checker.typeToString(type, node, ts.TypeFormatFlags.NoTruncation);
}

function members(type, checker, node) {
    return (type.isUnion() ? type.types : [type]).map((part) => printed(part, checker, node)).sort();
}

assert.equal(process.argv.length, 3, 'usage: node test.cjs <applied tree>');
const tree = path.resolve(process.argv[2]);
const ref = 'refs/stage3/99-seats-candidate-arrays-6xwsjdh-evolving';
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'evolving-arrays-'));
let failures = 0;

function row(name, check) {
    try {
        const details = check();
        console.log('PASS ' + name + (details ? ' ' + details : ''));
    }
    catch(error) {
        failures++;
        console.error('FAIL ' + name + ': ' + error.message);
    }
}

function archive(side) {
    const directory = path.join(scratch, side);
    fs.mkdirSync(directory);
    const bytes = execFileSync(
        'git',
        ['-C', tree, 'archive', ref + '-' + side, 'src/compiler', 'src/tsconfig-base.json', 'package.json'],
        { maxBuffer: 48 * 1024 * 1024 },
    );
    execFileSync('tar', ['-x', '-C', directory], { input: bytes });
    return directory;
}

function read(directory) {
    return Object.fromEntries(files.map((file) => [file, fs.readFileSync(path.join(directory, file), 'utf8')]));
}

function sameText(actual, expected) {
    for(const file of files) assert(actual[file] === expected[file], file + ': bytes differ');
}

function replaceOnce(text, before, after) {
    assert.equal(text.split(before).length, 2, 'expected one fixture anchor');
    return text.replace(before, () => after);
}

function cleanup(directory) {
    for(const entry of fs.readdirSync(directory, { withFileTypes: true })) {
        const target = path.join(directory, entry.name);
        if(entry.isDirectory()) cleanup(target);
        else fs.unlinkSync(target);
    }
    fs.rmdirSync(directory);
}

function checkCli(directory, expected) {
    function state() {
        return files.map((file) => {
            const target = path.join(directory, file);
            return { bytes: fs.readFileSync(target), mtime: fs.statSync(target, { bigint: true }).mtimeNs };
        });
    }
    const initial = state();
    const result = spawnSync(process.execPath, [path.join(__dirname, 'adapt.cjs'), directory], { encoding: 'utf8' });
    assert.ifError(result.error);
    assert.equal(result.signal, null);
    if(expected) {
        assert.equal(typeof result.status, 'number');
        assert.notEqual(result.status, 0, 'expected CLI refusal');
        assert(result.stderr.includes(expected), result.stderr);
    }
    else {
        assert.equal(result.status, 0, result.stderr);
    }
    for(const [index, { bytes, mtime }] of state().entries()) {
        assert(bytes.equals(initial[index].bytes), files[index] + ': bytes changed');
        assert.equal(mtime, initial[index].mtime, files[index] + ': mtimeNs changed');
    }
}

function verify(beforeDir, afterDir) {
    const before = read(beforeDir);
    const after = read(afterDir);
    let beforeProgram = programOf(beforeDir);
    let afterProgram = programOf(afterDir);
    let beforeChecker = beforeProgram.getTypeChecker();
    let afterChecker = afterProgram.getTypeChecker();
    const nodeAt = (program, dir, pin) => locate(program.getSourceFile(path.join(dir, pin.file)), pin);
    const patches = new Map();
    for(const pin of pins) {
        const { owner, declaration } = nodeAt(beforeProgram, beforeDir, pin);
        const node = declaration.parent.parent;
        patches.set(pin.id, {
            start: node.getStart(),
            end: node.end,
            pin,
            ownerStart: owner.getStart(),
            ownerEnd: owner.end,
        });
        row('#' + pin.id + ' declaration text', () => {
            assert.equal(node.getText(), pin.original);
            const other = nodeAt(afterProgram, afterDir, pin);
            assert.equal(other.declaration.parent.parent.getText(), pin.annotation);
            assert.equal(other.owner.getText().split(pin.annotation).length, 2);
        });
    }
    const ordered = [...patches.values()].sort((a, b) => b.start - a.start);
    function buildExpected() {
        const expected = { ...before };
        for(const { start, end, pin } of ordered) {
            const text = expected[pin.file];
            expected[pin.file] = text.slice(0, start) + pin.annotation + text.slice(end);
        }
        return expected;
    }
    const expected = buildExpected();
    for(const file of files) {
        row(file + ' only specified replacements and CRLF', () => {
            assert(before[file].includes('\r\n') && after[file].includes('\r\n'));
            assert(!/\r(?!\n)|(?<!\r)\n/.test(before[file]) && !/\r(?!\n)|(?<!\r)\n/.test(after[file]));
            assert(after[file] === expected[file], 'unexpected source bytes');
        });
        row(file + ' JavaScript identical', () => {
            const emit = (text) =>
                ts.transpileModule(text, {
                    fileName: file,
                    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
                }).outputText;
            assert(emit(before[file]) === emit(after[file]));
        });
    }
    row('replay before', () => sameText(plan(before, beforeDir), expected));
    row('idempotent after', () => sameText(plan(after, afterDir), after));

    const comparison = { ...before };
    for(const { start, pin } of ordered) {
        const text = comparison[pin.file];
        comparison[pin.file] =
            text.slice(0, start) +
            'type __EvolvingElement' +
            pin.id +
            ' = ' +
            pin.annotationType +
            '; ' +
            text.slice(start);
    }
    let comparisonProgram = programOf(beforeDir, comparison);
    let comparisonChecker = comparisonProgram.getTypeChecker();
    for(const pin of pins) {
        row('#' + pin.id + ' element', () => {
            const first = nodeAt(beforeProgram, beforeDir, pin);
            const last = finalRead(references(first.owner, first.declaration, beforeChecker), pin.name);
            const evolved = element(beforeChecker.getTypeAtLocation(last), beforeChecker);
            const { declaration } = nodeAt(afterProgram, afterDir, pin);
            assert(declaration.type, 'missing annotation');
            const actual = element(afterChecker.getTypeFromTypeNode(declaration.type), afterChecker);
            assert.equal(printed(evolved, beforeChecker, last), pin.evolved);
            assert.equal(printed(actual, afterChecker, declaration), pin.annotated);
            assert.equal(JSON.stringify(members(evolved, beforeChecker, last)), JSON.stringify(pin.members));
            assert.equal(JSON.stringify(members(actual, afterChecker, declaration)), JSON.stringify(pin.members));
            assert(!containsAny(evolved, beforeChecker) && !containsAny(actual, afterChecker));
            // Resolve both types in one checker so imported symbols share identity.
            const local = nodeAt(comparisonProgram, beforeDir, pin);
            const read = finalRead(references(local.owner, local.declaration, comparisonChecker), pin.name);
            const observed = element(comparisonChecker.getTypeAtLocation(read), comparisonChecker);
            const alias = one(
                find(
                    local.owner.body,
                    (node) => ts.isTypeAliasDeclaration(node) && node.name.text === '__EvolvingElement' + pin.id,
                ),
                pin.name + ' annotation witness',
            );
            const namedElement = element(comparisonChecker.getTypeFromTypeNode(alias.type), comparisonChecker);
            assert.equal(comparisonChecker.isTypeAssignableTo(observed, namedElement), true);
            assert.equal(comparisonChecker.isTypeAssignableTo(namedElement, observed), true);
        });
    }
    comparisonProgram = comparisonChecker = undefined;
    for(const file of files) {
        row(file + ' stock diagnostics unchanged', () => {
            const insertions = ordered
                .filter((edit) => edit.pin.file === file)
                .reverse()
                .flatMap(({ pin }) => {
                    const { declaration } = nodeAt(afterProgram, afterDir, pin);
                    return declaration.type ? [{ start: declaration.name.end, end: declaration.type.end }] : [];
                });
            function beforeStart(start) {
                if(start === undefined) return start;
                let added = 0;
                for(const insertion of insertions) {
                    if(start < insertion.start) break;
                    // A diagnostic inside the annotation maps to its insertion point.
                    if(start < insertion.end) return insertion.start - added;
                    added += insertion.end - insertion.start;
                }
                return start - added;
            }
            function identities(program, root, normalize) {
                const source = program.getSourceFile(path.join(root, file));
                return program
                    .getSemanticDiagnostics(source)
                    .map((diagnostic) =>
                        JSON.stringify({
                            code: diagnostic.code,
                            file: path.relative(root, diagnostic.file.fileName),
                            start: normalize(diagnostic.start),
                            message: ts.flattenDiagnosticMessageText(diagnostic.messageText, '\n'),
                        }),
                    )
                    .sort();
            }
            const beforeList = identities(beforeProgram, beforeDir, (start) => start);
            const afterList = identities(afterProgram, afterDir, beforeStart);
            const beforeText = '[' + beforeList.join(',') + ']';
            const afterText = '[' + afterList.join(',') + ']';
            assert.equal(afterText, beforeText);
            return 'before=' + beforeText + ' after=' + afterText;
        });
    }
    beforeProgram = afterProgram = beforeChecker = afterChecker = undefined;

    const { pin: first, start, end, ownerStart, ownerEnd } = patches.get(1);
    const source = before[first.file];
    function editFirst(revised) {
        return { ...before, [first.file]: source.slice(0, start) + revised + source.slice(end) };
    }
    row('duplicate owner declaration refuses', () =>
        assert.throws(
            () => plan(editFirst(first.original + '\r\n{ const ids = []; }'), beforeDir),
            /getAccessStack ids declaration: expected one match/,
        ),
    );
    const lastRead = first.lastRead;
    function besideLastRead(statementText) {
        return {
            ...before,
            [first.file]: replaceOnce(source, lastRead, statementText + '\r\n                ' + lastRead),
        };
    }
    row('extra bound reference refuses', () =>
        assert.throws(() => plan(besideLastRead('void ids;'), beforeDir), /getAccessStack ids: reference drift/),
    );
    row('different evolved element refuses', () =>
        assert.throws(
            () => plan(besideLastRead('ids.unshift("drift");'), beforeDir),
            /getAccessStack ids: evolved element drift/,
        ),
    );
    row('evolved any refuses', () =>
        assert.throws(
            () => plan(besideLastRead('ids.unshift(undefined as any);'), beforeDir),
            /getAccessStack ids: evolved element contains any/,
        ),
    );
    row('partly adapted input refuses', () =>
        assert.throws(() => plan(editFirst(first.annotation), beforeDir), /partly adapted input/),
    );
    row('moved declaration into nested block refuses', () => {
        const owner = source.slice(ownerStart, ownerEnd);
        const moved = replaceOnce(replaceOnce(owner, first.original, '{ ' + first.original), lastRead, lastRead + ' }');
        const text = source.slice(0, ownerStart) + moved + source.slice(ownerEnd);
        assert.throws(() => plan({ ...before, [first.file]: text }, beforeDir), {
            message: /^getAccessStack ids: declaration path drift(\n|$)/,
        });
    });
    row('loop backedge after variances handoff refuses', () => {
        const declaration = 'const variances = [];';
        const handoff = 'tracing?.pop({ variances: variances.map(Debug.formatVariance) });';
        const wrapped = replaceOnce(
            source,
            declaration,
            declaration + '\r\n            for (let pass = 0; pass < 2; pass++) {',
        );
        const text = replaceOnce(wrapped, handoff, handoff + '\r\n            }');
        assert.throws(() => plan({ ...before, [first.file]: text }, beforeDir), {
            message: /^getVariancesWorker variances: reference path drift(\n|$)/,
        });
    });

    for(const file of files) {
        const message = file + ': mixed line endings';
        for(const [side, texts, directory] of [
            ['before', before, beforeDir],
            ['replay', after, afterDir],
        ]) {
            row(file + ' bare LF ' + side + ' refuses', () =>
                assert.throws(() => plan({ ...texts, [file]: texts[file].replace('\r\n', '\n') }, directory), {
                    message,
                }),
            );
            row(file + ' bare CR ' + side + ' refuses', () =>
                assert.throws(() => plan({ ...texts, [file]: texts[file] + '\r' }, directory), { message }),
            );
        }
        row(file + ' bare CR CLI keeps all files', () => {
            const directory = fs.mkdtempSync(path.join(scratch, 'cli-'));
            fs.cpSync(beforeDir, directory, { recursive: true });
            fs.appendFileSync(path.join(directory, file), '\r');
            checkCli(directory, message);
        });
    }
    row('ordinary CLI replay keeps all files', () => checkCli(afterDir));
}
try {
    verify(archive('before'), archive('after'));
}
finally {
    cleanup(scratch);
}
process.exitCode = failures ? 1 : 0;
