'use strict';

const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

// SHA-256 of the measured input text with CRLF normalized to LF.
const wholePins = new Map([
    ['src/compiler/tsconfig.json', '1a0e235e4bd288fae2f5d1b507d69b64b9eabe1b7bf97e85f8ad25e2750407a3'],
    ['src/tsconfig-base.json', '6bc4430c99bf6826107dbfa9c010abb5bd03bd1c7f5c2c805063008c3f9e039b'],
    ['package.json', 'f875dff6a05b632b92280bb85ba529f02e853eb12ccf3101de8ff76556ef26f2'],
    ['src/compiler/_namespaces/ts.ts', '435ed85dbf7d2aba6ca1e6d803d0c951e5aada141d0bc3cad2f30729b2562e58'],
]);
const importsPin = 'a77d7c8fa804f5c8ffe9414022aa34be9085eeb8481037393a22bef0153aadbb';
const barrel = 'src/compiler/_namespaces/ts.ts';
const compilerFiles = ['checker.ts', 'core.ts'];
const files = [...compilerFiles, ...wholePins.keys()];

function relativePath(file) {
    return compilerFiles.includes(file) ? 'src/compiler/' + file : file;
}
const statement = 'const name = names[i];';
const asserted = 'const name = names[i]!;';
const callbackText =
    '(labeledElement, i) => getTupleElementLabel(labeledElement, i, type.target.elementFlags[i]!, restSymbol)';
const pins = [
    {
        label: 'owner',
        file: 'checker.ts',
        route: ['createTypeChecker', 'getExpandedParameters', 'getUniqAssociatedNamesFromTupleType'],
        texts: [
            'function getUniqAssociatedNamesFromTupleType(type: TupleTypeReference, restSymbol: Symbol) {\n            const names = map(type.target.labeledElementDeclarations, (labeledElement, i) => getTupleElementLabel(labeledElement, i, type.target.elementFlags[i]!, restSymbol));\n            if (names) {\n                const duplicates: number[] = [];\n                const uniqueNames = new Set<__String>();\n                for (let i = 0; i < names.length; i++) {\n                    const name = names[i];\n                    if (!tryAddToSet(uniqueNames, name)) {\n                        duplicates.push(i);\n                    }\n                }\n                const counters = new Map<__String, number>();\n                for (const i of duplicates) {\n                    let counter = counters.get(names[i]!) ?? 1;\n                    let name: __String;\n                    while (!tryAddToSet(uniqueNames, name = `${names[i]}_${counter}` as __String)) {\n                        counter++;\n                    }\n                    names[i] = name;\n                    counters.set(names[i], counter + 1);\n                }\n            }\n            return names;\n        }',
        ],
    },
    {
        label: 'label',
        file: 'checker.ts',
        route: ['createTypeChecker', 'getTupleElementLabel'],
        texts: [
            'function getTupleElementLabel(d: ParameterDeclaration | NamedTupleMember): __String;',
            'function getTupleElementLabel(d: ParameterDeclaration | NamedTupleMember | undefined, index: number, elementFlags: ElementFlags | undefined, restSymbol?: Symbol): __String;',
            'function getTupleElementLabel(d: ParameterDeclaration | NamedTupleMember | undefined, index = 0, elementFlags = ElementFlags.Fixed, restSymbol?: Symbol) {\n        if (!d) {\n            const restParameter = tryCast(restSymbol?.valueDeclaration, isParameter);\n            return restParameter ? getTupleElementLabelFromBindingElement(restParameter, index, elementFlags) :\n                `${restSymbol?.escapedName ?? "arg"}_${index}` as __String;\n        }\n        Debug.assert(isIdentifier(d.name)); // Parameter declarations could be binding patterns, but we only allow identifier names\n        return d.name.escapedText;\n    }',
        ],
    },
    {
        label: 'binding label',
        file: 'checker.ts',
        route: ['createTypeChecker', 'getTupleElementLabelFromBindingElement'],
        texts: [
            "function getTupleElementLabelFromBindingElement(node: BindingElement | ParameterDeclaration, index: number, elementFlags: ElementFlags): __String {\n        switch (node.name.kind) {\n            case SyntaxKind.Identifier: {\n                const name = node.name.escapedText;\n                if (node.dotDotDotToken) {\n                    // given\n                    //   (...[x, y, ...z]: [number, number, ...number[]]) => ...\n                    // this produces\n                    //   (x: number, y: number, ...z: number[]) => ...\n                    // which preserves rest elements of 'z'\n\n                    // given\n                    //   (...[x, y, ...z]: [number, number, ...[...number[], number]]) => ...\n                    // this produces\n                    //   (x: number, y: number, ...z: number[], z_1: number) => ...\n                    // which preserves rest elements of z but gives distinct numbers to fixed elements of 'z'\n                    return elementFlags & ElementFlags.Variable ? name : `${name}_${index}` as __String;\n                }\n                else {\n                    // given\n                    //   (...[x]: [number]) => ...\n                    // this produces\n                    //   (x: number) => ...\n                    // which preserves fixed elements of 'x'\n\n                    // given\n                    //   (...[x]: ...number[]) => ...\n                    // this produces\n                    //   (x_0: number) => ...\n                    // which which numbers fixed elements of 'x' whose tuple element type is variable\n                    return elementFlags & ElementFlags.Fixed ? name : `${name}_n` as __String;\n                }\n            }\n            case SyntaxKind.ArrayBindingPattern: {\n                if (node.dotDotDotToken) {\n                    const elements = node.name.elements;\n                    const lastElement = tryCast(lastOrUndefined(elements), isBindingElement);\n                    const elementCount = elements.length - (lastElement?.dotDotDotToken ? 1 : 0);\n                    if (index < elementCount) {\n                        const element = elements[index]!;\n                        if (isBindingElement(element)) {\n                            return getTupleElementLabelFromBindingElement(element, index, elementFlags);\n                        }\n                    }\n                    else if (lastElement?.dotDotDotToken) {\n                        return getTupleElementLabelFromBindingElement(lastElement, index - elementCount, elementFlags);\n                    }\n                }\n                break;\n            }\n        }\n        return `arg_${index}` as __String;\n    }",
        ],
    },
    {
        label: 'map',
        file: 'core.ts',
        route: ['map'],
        texts: [
            'export function map<T, U>(array: readonly T[], f: (x: T, i: number) => U): U[];',
            'export function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined;',
            'export function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined {\n    let result: U[] | undefined;\n    if (array !== undefined) {\n        result = [];\n        for (let i = 0; i < array.length; i++) {\n            result.push(f(array[i]!, i));\n        }\n    }\n    return result;\n}',
        ],
    },
    {
        label: 'set',
        file: 'core.ts',
        route: ['tryAddToSet'],
        texts: [
            'export function tryAddToSet<T>(set: Set<T>, value: T): boolean {\n    if (!set.has(value)) {\n        set.add(value);\n        return true;\n    }\n    return false;\n}',
        ],
    },
];

function normalize(text) {
    return text.replaceAll('\r\n', '\n');
}

function checkEndings(file, text) {
    const rest = text.replaceAll('\r\n', '');
    assert(
        !rest.includes('\r') && !(text.includes('\r\n') && rest.includes('\n')),
        `dense names: mixed or bare CR line endings in ${file}`,
    );
}

function parse(file, text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `dense names: cannot parse ${file}`);
    return source;
}

function declarationsAt(source, route) {
    let scope = source;
    let declarations;
    for(const name of route) {
        declarations = scope.statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name);
        const bodies = declarations.filter((node) => node.body);
        assert.equal(bodies.length, 1, `dense names: expected one body in ${source.fileName} for ${route.join('/')}`);
        scope = bodies[0].body;
    }
    return declarations;
}

function one(found, message) {
    assert.equal(found.length, 1, message);
    return found[0];
}

function find(root, predicate) {
    const found = [];
    function visit(node) {
        if(predicate(node)) found.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function checkReturnPins(sources, owner) {
    for(const pin of pins.slice(1)) {
        const actual = declarationsAt(sources[pin.file], pin.route).map((node) => normalize(node.getText()));
        assert(
            JSON.stringify(actual) === JSON.stringify(pin.texts),
            `dense names: pinned text drift in ${pin.file} ${pin.route.join('/')}`,
        );
    }
    const names = one(
        find(owner, (node) => ts.isVariableDeclaration(node) && node.name.getText() === 'names'),
        'dense names: expected one names initializer in checker.ts',
    );
    const callback = names.initializer?.arguments?.[1];
    assert(
        callback && ts.isArrowFunction(callback) && normalize(callback.getText()) === callbackText,
        'dense names: pinned callback drift in checker.ts getUniqAssociatedNamesFromTupleType',
    );
}

function isImportStatement(node) {
    return ts.isImportDeclaration(node) || ts.isImportEqualsDeclaration(node);
}

function requireRelativeSpecifiers(sources) {
    for(const source of sources) {
        for(const node of source.statements) {
            const specifier =
                ts.isImportDeclaration(node) || ts.isExportDeclaration(node)
                    ? node.moduleSpecifier
                    : ts.isImportEqualsDeclaration(node) && ts.isExternalModuleReference(node.moduleReference)
                      ? node.moduleReference.expression
                      : undefined;
            if(!specifier) continue;
            assert(
                specifier.text.startsWith('./') || specifier.text.startsWith('../'),
                `${relativePath(source.fileName)}: module specifier ${JSON.stringify(specifier.text)} is not relative`,
            );
        }
    }
}

function hash(text) {
    return createHash('sha256').update(normalize(text)).digest('hex');
}

function checkBindingText(inputs, checker) {
    for(const [file, expected] of wholePins) {
        assert(hash(inputs[file]) === expected, file + ' text drift');
    }
    const imports = checker.statements
        .filter(isImportStatement)
        .map((node) => normalize(node.getText()))
        .join('\n');
    assert(hash(imports) === importsPin, 'src/compiler/checker.ts import statements text drift');
}

function checkScopes(owner, source) {
    const watched = new Set(['map', 'getTupleElementLabel', 'getTupleElementLabelFromBindingElement', 'tryAddToSet']);
    // Reserve the four structural slots. The return pins verify their full text
    // after the walk, so helper drift retains its specific refusal.
    const slots = new Map([
        ['getTupleElementLabel:overload', 2],
        ['getTupleElementLabel:body', 1],
        ['getTupleElementLabelFromBindingElement:body', 1],
    ]);
    for(let scope = owner; ; scope = scope.parent === source ? source : scope.parent.parent) {
        const moduleScope = scope === source;
        const scopeName = moduleScope ? 'module scope' : scope.name.text;
        const statements = moduleScope ? source.statements : scope.body.statements;
        const checked = new Set();
        function binding(name, declaration) {
            if(!ts.isIdentifier(name)) {
                for(const element of name.elements) {
                    if(ts.isBindingElement(element)) binding(element.name, element);
                }
                return;
            }
            if(!watched.has(name.text)) return;
            const kind = ts.SyntaxKind[declaration.kind];
            const slot = name.text + (declaration.body ? ':body' : ':overload');
            const allowed =
                scopeName === 'createTypeChecker' &&
                ts.isFunctionDeclaration(declaration) &&
                declaration.parent === scope.body &&
                slots.get(slot) > 0;
            assert(allowed, `src/compiler/checker.ts: ${kind} declaration of ${name.text} in ${scopeName}`);
            slots.set(slot, slots.get(slot) - 1);
        }
        function variables(list) {
            if(checked.has(list)) return;
            checked.add(list);
            for(const declaration of list.declarations) binding(declaration.name, declaration);
        }
        if(!moduleScope) {
            for(const parameter of scope.parameters) binding(parameter.name, parameter);
        }
        for(const node of statements) {
            if(ts.isVariableStatement(node)) variables(node.declarationList);
            else if(
                (ts.isFunctionDeclaration(node) ||
                    ts.isClassDeclaration(node) ||
                    ts.isEnumDeclaration(node) ||
                    ts.isModuleDeclaration(node) ||
                    ts.isInterfaceDeclaration(node) ||
                    ts.isTypeAliasDeclaration(node) ||
                    (!moduleScope && ts.isImportEqualsDeclaration(node))) &&
                node.name &&
                ts.isIdentifier(node.name)
            ) {
                binding(node.name, node);
            }
        }
        function nestedVars(node) {
            if(ts.isFunctionLike(node) || ts.isClassLike(node) || ts.isModuleDeclaration(node)) return;
            if(ts.isVariableDeclarationList(node) && !(node.flags & ts.NodeFlags.BlockScoped)) variables(node);
            ts.forEachChild(node, nestedVars);
        }
        if(moduleScope) break;
        nestedVars(scope.body);
    }
}

function plan(inputs) {
    assert.equal(ts.version, '6.0.3');
    for(const file of files) checkEndings(file, inputs[file]);
    const sources = Object.fromEntries([...compilerFiles, barrel].map((file) => [file, parse(file, inputs[file])]));
    const pin = pins[0];
    const owner = one(
        declarationsAt(sources[pin.file], pin.route),
        'dense names: expected one dense owner in checker.ts',
    );
    checkScopes(owner, sources['checker.ts']);
    requireRelativeSpecifiers([sources['checker.ts'], sources[barrel]]);
    checkBindingText(inputs, sources['checker.ts']);
    const actual = normalize(owner.getText());
    const original = pin.texts[0];
    assert(actual !== original.replace(statement, asserted), 'dense names: already adapted in checker.ts');
    checkReturnPins(sources, owner);
    assert(actual === original, 'dense names: owner text drift in checker.ts getUniqAssociatedNamesFromTupleType');
    const binding = one(
        find(owner, (node) => ts.isVariableStatement(node) && node.getText() === statement),
        'dense names: expected one dense read statement in checker.ts',
    );
    const read = binding.declarationList.declarations[0].initializer;
    assert(ts.isElementAccessExpression(read), 'dense names: expected an indexed read in checker.ts');
    const at = read.end;
    const text = inputs['checker.ts'];
    return text.slice(0, at) + '!' + text.slice(at);
}

function adapt(tree) {
    const paths = Object.fromEntries(files.map((file) => [file, path.join(tree, relativePath(file))]));
    const inputs = Object.fromEntries(files.map((file) => [file, fs.readFileSync(paths[file], 'utf8')]));
    const text = plan(inputs);
    for(const file of files) {
        assert(fs.readFileSync(paths[file], 'utf8') === inputs[file], `dense names: source changed in ${file}`);
    }
    if(text !== inputs['checker.ts']) fs.writeFileSync(paths['checker.ts'], text);
}

module.exports = { adapt, declarationsAt, plan };
if(require.main === module) {
    try {
        assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
        adapt(path.resolve(process.argv[2]));
        console.log('dense names: checked checker.ts indexed read');
    }
    catch(error) {
        console.error(error.message);
        process.exitCode = 1;
    }
}
