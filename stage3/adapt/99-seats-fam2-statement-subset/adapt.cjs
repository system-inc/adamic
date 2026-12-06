#!/usr/bin/env node
'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

const relative = 'src/compiler/checker.ts';
const ownerName = 'serializeAsNamespaceDeclaration';
const bindingName = 'exportModifierStripped';
const annotation = ': readonly Statement[]';
const originalStatement =
    'const exportModifierStripped = every(defaultReplaced, d => hasSyntacticModifier(d, ModifierFlags.Export)) ? map(defaultReplaced as Extract<HasModifiers, Statement>[], removeExportModifier) : defaultReplaced;';
const ownerText =
    'function serializeAsNamespaceDeclaration(props: readonly Symbol[], localName: ModuleName, modifierFlags: ModifierFlags, suppressNewPrivateContext: boolean) {\n                const nodeFlags = isIdentifier(localName) ? NodeFlags.Namespace : NodeFlags.None;\n                const expanding = isExpanding(context);\n                if (length(props)) {\n                    context.approximateLength += 14; // "namespace { }"\n                    const localVsRemoteMap = arrayToMultiMap(props, p => !length(p.declarations) || some(p.declarations, d => getSourceFileOfNode(d) === getSourceFileOfNode(context.enclosingDeclaration!)) || expanding ? "local" : "remote");\n                    const localProps: readonly Symbol[] = localVsRemoteMap.get("local") || emptyArray;\n                    // handle remote props first - we need to make an `import` declaration that points at the module containing each remote\n                    // prop in the outermost scope (TODO: a namespace within a namespace would need to be appropriately handled by this)\n                    // Example:\n                    // import Foo_1 = require("./exporter");\n                    // export namespace ns {\n                    //     import Foo = Foo_1.Foo;\n                    //     export { Foo };\n                    //     export const c: number;\n                    // }\n                    // This is needed because in JS, statements like `const x = require("./f")` support both type and value lookup, even if they\'re\n                    // normally just value lookup (so it functions kinda like an alias even when it\'s not an alias)\n                    // _Usually_, we\'ll simply print the top-level as an alias instead of a `var` in such situations, however is is theoretically\n                    // possible to encounter a situation where a type has members from both the current file and other files - in those situations,\n                    // emit akin to the above would be needed.\n\n                    // Add a namespace\n                    // Create namespace as non-synthetic so it is usable as an enclosing declaration\n                    let fakespace = parseNodeFactory.createModuleDeclaration(/*modifiers*/ undefined, localName, factory.createModuleBlock([]), nodeFlags);\n                    setParent(fakespace, enclosingDeclaration as SourceFile | NamespaceDeclaration);\n                    fakespace.locals = createSymbolTable(props);\n                    fakespace.symbol = props[0]!.parent!;\n\n                    const oldResults = results;\n                    results = [];\n                    const oldAddingDeclare = addingDeclare;\n                    addingDeclare = false;\n                    const subcontext = { ...context, enclosingDeclaration: fakespace };\n                    const oldContext = context;\n                    context = subcontext;\n                    // TODO: implement handling for the localVsRemoteMap.get("remote") - should be difficult to trigger (see comment above), as only interesting cross-file js merges should make this possible\n                    visitSymbolTable(createSymbolTable(localProps), suppressNewPrivateContext, /*propertyAsAlias*/ true);\n                    context = oldContext;\n                    addingDeclare = oldAddingDeclare;\n                    const declarations = results;\n                    results = oldResults;\n                    // replace namespace with synthetic version\n                    const defaultReplaced = map(declarations, d =>\n                        isExportAssignment(d) && !d.isExportEquals && isIdentifier(d.expression) ? factory.createExportDeclaration(\n                            /*modifiers*/ undefined,\n                            /*isTypeOnly*/ false,\n                            factory.createNamedExports([factory.createExportSpecifier(/*isTypeOnly*/ false, d.expression, factory.createIdentifier(InternalSymbolName.Default))]),\n                        ) : d);\n                    const exportModifierStripped = every(defaultReplaced, d => hasSyntacticModifier(d, ModifierFlags.Export)) ? map(defaultReplaced as Extract<HasModifiers, Statement>[], removeExportModifier) : defaultReplaced;\n                    fakespace = factory.updateModuleDeclaration(\n                        fakespace,\n                        fakespace.modifiers,\n                        fakespace.name,\n                        factory.createModuleBlock(exportModifierStripped),\n                    );\n                    addResult(fakespace, modifierFlags); // namespaces can never be default exported\n                }\n                else if (expanding) {\n                    context.approximateLength += 14; // "namespace { }"\n                    addResult(\n                        factory.createModuleDeclaration(\n                            /*modifiers*/ undefined,\n                            localName,\n                            factory.createModuleBlock([]),\n                            nodeFlags,\n                        ),\n                        modifierFlags,\n                    );\n                }\n            }';
const paths = [
    [
        'src/compiler/core.ts',
        'map',
        'export function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined {\n    let result: U[] | undefined;\n    if (array !== undefined) {\n        result = [];\n        for (let i = 0; i < array.length; i++) {\n            result.push(f(array[i]!, i));\n        }\n    }\n    return result;\n}',
    ],
    [
        'src/compiler/core.ts',
        'every',
        'export function every<T>(array: readonly T[] | undefined, callback: (element: T, index: number) => boolean): boolean {\n    if (array !== undefined) {\n        for (let i = 0; i < array.length; i++) {\n            if (!callback(array[i]!, i)) {\n                return false;\n            }\n        }\n    }\n\n    return true;\n}',
    ],
    [
        'src/compiler/checker.ts',
        'removeExportModifier',
        'function removeExportModifier(node: Extract<HasModifiers, Statement>) {\n                const flags = getEffectiveModifierFlags(node) & ~ModifierFlags.Export;\n                return factory.replaceModifiers(node, flags);\n            }',
    ],
    [
        'src/compiler/factory/nodeFactory.ts',
        'createModuleBlock',
        'function createModuleBlock(statements: readonly Statement[]) {\n        const node = createBaseNode<ModuleBlock>(SyntaxKind.ModuleBlock);\n        node.statements = createNodeArray(statements);\n        node.transformFlags |= propagateChildrenFlags(node.statements);\n\n        node.jsDoc = undefined; // initialized by parser (JsDocContainer)\n        return node;\n    }',
    ],
    [
        'src/compiler/factory/nodeFactory.ts',
        'createNodeArray',
        'function createNodeArray<T extends Node>(elements?: readonly T[], hasTrailingComma?: boolean): NodeArray<T> {\n        if (elements === undefined || elements === emptyArray) {\n            elements = [];\n        }\n        else if (isNodeArray(elements)) {\n            if (hasTrailingComma === undefined || elements.hasTrailingComma === hasTrailingComma) {\n                // Ensure the transform flags have been aggregated for this NodeArray\n                if (elements.transformFlags === undefined) {\n                    aggregateChildrenFlags(elements as MutableNodeArray<T>);\n                }\n                Debug.attachNodeArrayDebugInfo(elements);\n                return elements;\n            }\n\n            // This *was* a `NodeArray`, but the `hasTrailingComma` option differs. Recreate the\n            // array with the same elements, text range, and transform flags but with the updated\n            // value for `hasTrailingComma`\n            const array = elements.slice() as MutableNodeArray<T>;\n            array.pos = elements.pos;\n            array.end = elements.end;\n            array.hasTrailingComma = hasTrailingComma;\n            array.transformFlags = elements.transformFlags;\n            Debug.attachNodeArrayDebugInfo(array);\n            return array;\n        }\n\n        // Since the element list of a node array is typically created by starting with an empty array and\n        // repeatedly calling push(), the list may not have the optimal memory layout. We invoke slice() for\n        // small arrays (1 to 4 elements) to give the VM a chance to allocate an optimal representation.\n        const length = elements.length;\n        const array = (length >= 1 && length <= 4 ? elements.slice() : elements) as MutableNodeArray<T>;\n        array.pos = -1;\n        array.end = -1;\n        array.hasTrailingComma = !!hasTrailingComma;\n        array.transformFlags = TransformFlags.None;\n        aggregateChildrenFlags(array);\n        Debug.attachNodeArrayDebugInfo(array);\n        return array;\n    }',
    ],
    [
        'src/compiler/factory/nodeFactory.ts',
        'aggregateChildrenFlags',
        'function aggregateChildrenFlags(children: MutableNodeArray<Node>) {\n    let subtreeFlags = TransformFlags.None;\n    for (const child of children) {\n        subtreeFlags |= propagateChildFlags(child);\n    }\n    children.transformFlags = subtreeFlags;\n}',
    ],
    [
        'src/compiler/debug.ts',
        'attachNodeArrayDebugInfo',
        'export function attachNodeArrayDebugInfo(array: NodeArray<Node>): void {\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n    }',
    ],
    [
        'src/compiler/debug.ts',
        'attachNodeArrayDebugInfoWorker',
        'function attachNodeArrayDebugInfoWorker(array: NodeArray<Node>) {\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n    }',
    ],
    [
        'src/compiler/factory/nodeFactory.ts',
        'propagateChildrenFlags',
        'function propagateChildrenFlags(children: NodeArray<Node> | undefined): TransformFlags {\n    return children ? children.transformFlags : TransformFlags.None;\n}',
    ],
    [
        'src/compiler/types.ts',
        'NodeArray',
        'export interface NodeArray<T extends Node> extends ReadonlyArray<T>, TextRange {\n    readonly hasTrailingComma: boolean;\n    /** @internal */ transformFlags: TransformFlags; // Flags for transforms, possibly undefined\n}',
    ],
    ['src/compiler/checker.ts', 'map', 'map'],
    ['src/compiler/checker.ts', 'every', 'every'],
    ['src/compiler/checker.ts', 'factory', 'factory'],
];

function collect(root, predicate) {
    const found = [];
    function visit(node) {
        if(predicate(node)) found.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return found;
}

function one(nodes, name) {
    assert.equal(nodes.length, 1, `expected one ${name}`);
    return nodes[0];
}

function normalize(text) {
    return text.replaceAll('\r\n', '\n');
}

function read(tree, file) {
    const full = path.join(tree, file);
    const text = fs.readFileSync(full, 'utf8');
    const source = ts.createSourceFile(full, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file);
    return { full, text, source };
}

function adapt(tree) {
    const { full, text, source } = read(tree, relative);
    const withoutCRLF = text.replaceAll('\r\n', '');
    if(withoutCRLF.includes('\r') || (text.includes('\r\n') && withoutCRLF.includes('\n'))) {
        throw new Error('family 2 mixed or bare CR line endings');
    }

    const owner = one(
        collect(source, (node) => ts.isFunctionDeclaration(node) && node.name?.text === ownerName),
        ownerName,
    );
    assert(
        collect(
            source,
            (node) =>
                ts.isFunctionDeclaration(node) &&
                node.name?.text === 'createTypeChecker' &&
                node.getStart(source) < owner.getStart(source) &&
                node.end > owner.end,
        ).length === 1,
        'expected the namespace serializer inside createTypeChecker',
    );
    const binding = one(
        collect(
            owner,
            (node) => ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && node.name.text === bindingName,
        ),
        bindingName,
    );
    const statement = binding.parent.parent;
    assert(ts.isVariableStatement(statement) && ts.isConditionalExpression(binding.initializer));
    const actual = statement.getText(source);
    if(actual === originalStatement.replace(bindingName, bindingName + annotation)) {
        throw new Error('family 2 statement already adapted');
    }
    if(actual !== originalStatement) {
        throw new Error('family 2 target statement drift');
    }
    const start = statement.getStart(source);
    const ownerWithPin =
        source.text.slice(owner.getStart(source), start) +
        originalStatement +
        source.text.slice(statement.end, owner.end);
    if(normalize(ownerWithPin) !== ownerText) {
        throw new Error('family 2 namespace serializer path drift');
    }

    const sources = new Map([[relative, source]]);
    for(const [file, name, expected] of paths) {
        if(!sources.has(file)) sources.set(file, read(tree, file).source);
        const entry = sources.get(file);
        const node = one(
            collect(
                entry,
                (node) =>
                    node.name?.getText(entry) === name &&
                    ((ts.isFunctionDeclaration(node) && node.body) ||
                        (ts.isInterfaceDeclaration(node) && name === 'NodeArray') ||
                        (ts.isImportSpecifier(node) && name !== 'NodeArray')),
            ),
            name,
        );
        if(ts.isImportSpecifier(node)) {
            const declaration = node.parent.parent.parent;
            assert(ts.isImportDeclaration(declaration));
            assert.equal(declaration.moduleSpecifier.getText(entry), '"./_namespaces/ts.js"');
        }
        if(normalize(node.getText(entry)) !== expected) {
            throw new Error(`family 2 ${name} writer path drift`);
        }
    }

    const end = binding.name.end;
    const output = text.slice(0, end) + annotation + text.slice(end);
    assert.equal(fs.readFileSync(full, 'utf8'), text, 'source changed during planning');
    fs.writeFileSync(full, output);
    return { files: 1, edits: 1 };
}

assert.equal(ts.version, '6.0.3');
assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
console.log(JSON.stringify(adapt(path.resolve(process.argv[2]))));
