#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');
if(ts.version !== '6.0.3') throw new Error(`expected stock TypeScript 6.0.3, got ${ts.version}`);

const checkerFile = 'src/compiler/checker.ts';
const coreFile = 'src/compiler/core.ts';
const barrelFile = 'src/compiler/_namespaces/ts.ts';
const inputs = [checkerFile, coreFile, barrelFile];
const typeArguments = '<Symbol, readonly [() => Type, __String]>';
const callback = 's => [() => undefinedType, s.escapedName] as const';

// The two local owners, the producer and its only two consumers.
const sites = [
    [
        'discriminateContextualTypeByObjectMembers',
        [
            'function discriminateContextualTypeByObjectMembers(node: ObjectLiteralExpression, contextualType: UnionType) {',
            '        const key = `D${getNodeId(node)},${getTypeId(contextualType)}`;',
            '        return getCachedType(key) ?? setCachedType(',
            '            key,',
            '            getMatchingUnionConstituentForObjectLiteral(contextualType, node) ?? discriminateTypeByDiscriminableItems(',
            '                contextualType,',
            '                concatenate(',
            '                    map(',
            '                        filter(node.properties, (p): p is PropertyAssignment | ShorthandPropertyAssignment => {',
            '                            if (!p.symbol) {',
            '                                return false;',
            '                            }',
            '                            if (p.kind === SyntaxKind.PropertyAssignment) {',
            '                                return isPossiblyDiscriminantValue(p.initializer) && isDiscriminantProperty(contextualType, p.symbol.escapedName);',
            '                            }',
            '                            if (p.kind === SyntaxKind.ShorthandPropertyAssignment) {',
            '                                return isDiscriminantProperty(contextualType, p.symbol.escapedName);',
            '                            }',
            '                            return false;',
            '                        }),',
            '                        prop => ([() => getContextFreeTypeOfExpression(prop.kind === SyntaxKind.PropertyAssignment ? prop.initializer : prop.name), prop.symbol.escapedName] as const),',
            '                    ),',
            '                    map(',
            '                        filter(getPropertiesOfType(contextualType), s => !!(s.flags & SymbolFlags.Optional) && !!node?.symbol?.members && !node.symbol.members.has(s.escapedName) && isDiscriminantProperty(contextualType, s.escapedName)),',
            '                        s => [() => undefinedType, s.escapedName] as const,',
            '                    ),',
            '                ),',
            '                isTypeAssignableTo,',
            '            ),',
            '        );',
            '    }',
        ].join('\n'),
    ],
    [
        'discriminateContextualTypeByJSXAttributes',
        [
            'function discriminateContextualTypeByJSXAttributes(node: JsxAttributes, contextualType: UnionType) {',
            '        const key = `D${getNodeId(node)},${getTypeId(contextualType)}`;',
            '        const cached = getCachedType(key);',
            '        if (cached) return cached;',
            '        const jsxChildrenPropertyName = getJsxElementChildrenPropertyName(getJsxNamespaceAt(node));',
            '        return setCachedType(',
            '            key,',
            '            discriminateTypeByDiscriminableItems(',
            '                contextualType,',
            '                concatenate(',
            '                    map(',
            '                        filter(node.properties, p => !!p.symbol && p.kind === SyntaxKind.JsxAttribute && isDiscriminantProperty(contextualType, p.symbol.escapedName) && (!p.initializer || isPossiblyDiscriminantValue(p.initializer))),',
            '                        prop => ([!(prop as JsxAttribute).initializer ? (() => trueType) : (() => getContextFreeTypeOfExpression((prop as JsxAttribute).initializer!)), prop.symbol.escapedName] as const),',
            '                    ),',
            '                    map(',
            '                        filter(getPropertiesOfType(contextualType), s => {',
            '                            if (!(s.flags & SymbolFlags.Optional) || !node?.symbol?.members) {',
            '                                return false;',
            '                            }',
            '                            const element = node.parent.parent;',
            '                            if (s.escapedName === jsxChildrenPropertyName && isJsxElement(element) && getSemanticJsxChildren(element.children).length) {',
            '                                return false;',
            '                            }',
            '                            return !node.symbol.members.has(s.escapedName) && isDiscriminantProperty(contextualType, s.escapedName);',
            '                        }),',
            '                        s => [() => undefinedType, s.escapedName] as const,',
            '                    ),',
            '                ),',
            '                isTypeAssignableTo,',
            '            ),',
            '        );',
            '    }',
        ].join('\n'),
    ],
];
const consumerName = 'discriminateTypeByDiscriminableItems';
const consumerText = [
    'function discriminateTypeByDiscriminableItems(target: UnionType, discriminators: readonly (readonly [() => Type, __String])[], related: (source: Type, target: Type) => boolean | Ternary) {',
    '        const types = target.types;',
    '        const include: Ternary[] = types.map(t => t.flags & TypeFlags.Primitive || getReducedType(t).flags & TypeFlags.Never ? Ternary.False : Ternary.True);',
    '        for (const [getDiscriminatingType, propertyName] of discriminators) {',
    '            // If the remaining target types include at least one with a matching discriminant, eliminate those that',
    '            // have non-matching discriminants. This ensures that we ignore erroneous discriminators and gradually',
    '            // refine the target set without eliminating every constituent (which would lead to `never`).',
    '            let matched = false;',
    '            for (let i = 0; i < types.length; i++) {',
    '                if (include[i]) {',
    '                    const targetType = getTypeOfPropertyOrIndexSignatureOfType(types[i]!, propertyName);',
    '                    if (targetType) {',
    '                        if (someType(getDiscriminatingType(), t => !!related(t, targetType))) {',
    '                            matched = true;',
    '                        }',
    '                        else {',
    '                            include[i] = Ternary.Maybe;',
    '                        }',
    '                    }',
    '                }',
    '            }',
    '            // Turn each Ternary.Maybe into Ternary.False if there was a match. Otherwise, revert to Ternary.True.',
    '            for (let i = 0; i < types.length; i++) {',
    '                if (include[i] === Ternary.Maybe) {',
    '                    include[i] = matched ? Ternary.False : Ternary.True;',
    '                }',
    '            }',
    '        }',
    '        const filtered = contains(include, Ternary.False) ? getUnionType(types.filter((_, i) => include[i]), UnionReduction.None) : target;',
    '        return filtered.flags & TypeFlags.Never ? target : filtered;',
    '    }',
].join('\n');
const mapText = [
    'export function map<T, U>(array: readonly T[], f: (x: T, i: number) => U): U[];',
    'export function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined;',
    'export function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined {',
    '    let result: U[] | undefined;',
    '    if (array !== undefined) {',
    '        result = [];',
    '        for (let i = 0; i < array.length; i++) {',
    '            result.push(f(array[i]!, i));',
    '        }',
    '    }',
    '    return result;',
    '}',
].join('\n');
const concatenateText = [
    'export function concatenate<T>(array1: T[], array2: T[]): T[];',
    'export function concatenate<T>(array1: readonly T[], array2: readonly T[]): readonly T[];',
    'export function concatenate<T>(array1: T[], array2: T[] | undefined): T[];',
    'export function concatenate<T>(array1: T[] | undefined, array2: T[]): T[] | undefined;',
    'export function concatenate<T>(array1: readonly T[], array2: readonly T[] | undefined): readonly T[];',
    'export function concatenate<T>(array1: readonly T[] | undefined, array2: readonly T[]): readonly T[] | undefined;',
    'export function concatenate<T>(array1: T[] | undefined, array2: T[] | undefined): T[] | undefined;',
    'export function concatenate<T>(array1: readonly T[] | undefined, array2: readonly T[] | undefined): readonly T[] | undefined;',
    'export function concatenate<T>(array1: readonly T[] | undefined, array2: readonly T[] | undefined): readonly T[] | undefined {',
    '    if (array2 === undefined || array2.length === 0) return array1;',
    '    if (array1 === undefined || array1.length === 0) return array2;',
    '    return [...array1, ...array2];',
    '}',
].join('\n');

function one(list, label) {
    if(list.length !== 1) throw new Error(`expected one ${label}, found ${list.length}`);
    return list[0];
}

function nodes(root, select) {
    const found = [];
    function visit(node) {
        if(select(node)) found.push(node);
        ts.forEachChild(node, visit);
    }
    ts.forEachChild(root, visit);
    return found;
}

function functions(block, name) {
    return block.statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name);
}

function nodeText(node) {
    return node.getText().replaceAll('\r\n', '\n');
}

// Bind only the three source inputs. The two imported symbols must resolve
// through the actual namespace barrel to the pinned core declarations.
function bind(files) {
    const sources = new Map(
        inputs.map((file) => {
            const text = files[file];
            const remainder = text.replaceAll('\r\n', '');
            if(remainder.includes('\r') || (text.includes('\r\n') && remainder.includes('\n'))) {
                throw new Error(`mixed line endings or bare CR in ${file}`);
            }
            const source = ts.createSourceFile('/' + file, text, ts.ScriptTarget.Latest, true);
            if(source.parseDiagnostics.length) throw new Error(`invalid syntax in ${file}`);
            return [source.fileName, source];
        }),
    );
    const host = {
        getSourceFile: (name) => sources.get(name),
        fileExists: (name) => sources.has(name),
        readFile: (name) => sources.get(name)?.text,
        getDefaultLibFileName: () => '',
        writeFile: () => {
            throw new Error('unexpected compiler emit');
        },
        getCurrentDirectory: () => '/',
        getCanonicalFileName: (name) => name,
        useCaseSensitiveFileNames: () => true,
        getNewLine: () => '\n',
    };
    const program = ts.createProgram(
        [...sources.keys()],
        {
            noLib: true,
            module: ts.ModuleKind.ESNext,
            moduleResolution: ts.ModuleResolutionKind.Bundler,
        },
        host,
    );
    const checker = program.getTypeChecker();
    const symbol = (node) => {
        const result = checker.getSymbolAtLocation(node);
        if(result?.flags & ts.SymbolFlags.Alias) return checker.getAliasedSymbol(result);
        return result;
    };
    return { source: sources.get('/' + checkerFile), core: sources.get('/' + coreFile), symbol };
}

function pinGroup(core, name, expected) {
    const declarations = functions(core, name);
    const implementation = one(
        declarations.filter((node) => node.body),
        `core.${name} implementation`,
    );
    if(declarations.map(nodeText).join('\n') !== expected) {
        throw new Error(`unexpected core.${name} overload or writer path`);
    }
    return implementation;
}

function plan(files) {
    const { source, core, symbol } = bind(files);
    const map = pinGroup(core, 'map', mapText);
    const concatenate = pinGroup(core, 'concatenate', concatenateText);
    const factory = one(functions(source, 'createTypeChecker'), 'createTypeChecker');
    const consumer = one(functions(factory.body, consumerName), consumerName);
    if(nodeText(consumer) !== consumerText) throw new Error(`unexpected ${consumerName} reader path`);
    const edits = sites.map(([name, expected]) => {
        const owner = one(functions(factory.body, name), name);
        const call = one(
            nodes(
                owner,
                (node) =>
                    ts.isCallExpression(node) &&
                    ts.isIdentifier(node.expression) &&
                    node.expression.text === 'map' &&
                    ts.isArrowFunction(node.arguments[1]) &&
                    nodeText(node.arguments[1]) === callback,
            ),
            `second map in ${name}`,
        );
        if(call.typeArguments) throw new Error(`expected no existing type arguments in ${name}`);
        if(nodeText(owner) !== expected) throw new Error(`unexpected statement in ${name}`);
        const join = call.parent;
        const read = join.parent;
        if(
            !ts.isCallExpression(join) ||
            join.arguments[1] !== call ||
            join.arguments.length !== 2 ||
            !ts.isCallExpression(read) ||
            read.arguments[1] !== join ||
            symbol(call.expression) !== symbol(map.name) ||
            symbol(join.arguments[0].expression) !== symbol(map.name) ||
            symbol(join.expression) !== symbol(concatenate.name) ||
            symbol(read.expression) !== symbol(consumer.name)
        ) {
            throw new Error(`unexpected callback tuple path in ${name}`);
        }
        return call.expression.end;
    });
    let text = files[checkerFile];
    for(const at of edits.sort((left, right) => right - left)) {
        text = text.slice(0, at) + typeArguments + text.slice(at);
    }
    return text;
}

if(require.main === module) {
    if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');
    const tree = path.resolve(process.argv[2]);
    const files = Object.fromEntries(inputs.map((file) => [file, fs.readFileSync(path.join(tree, file), 'utf8')]));
    const adapted = plan(files);
    if(fs.readFileSync(path.join(tree, checkerFile), 'utf8') !== files[checkerFile]) {
        throw new Error(`source changed during planning: ${checkerFile}`);
    }
    fs.writeFileSync(path.join(tree, checkerFile), adapted);
    console.log(JSON.stringify({ files: 1, edits: sites.length, javascriptChanging: false }));
}
module.exports = { plan };
