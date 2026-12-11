'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
assert.equal(ts.version, '6.0.3');

// Each pin names its function's full lexical path and exact text. The
// producer and cache pins hold the writes and both identity-return paths.
const pins = [
    {
        file: 'checker.ts',
        route: ['createTypeChecker', 'getExpandedParameters', 'expandSignatureParametersWithTupleMembers'],
        binding: 'restParams',
        type: 'readonly Symbol[]',
        expected: [
            'function expandSignatureParametersWithTupleMembers(restType: TupleTypeReference, restIndex: number, restSymbol: Symbol) {\n' +
                '            const elementTypes = getTypeArguments(restType);\n' +
                '            const associatedNames = getUniqAssociatedNamesFromTupleType(restType, restSymbol);\n' +
                '            const restParams = map(elementTypes, (t, i) => {\n' +
                '                // Lookup the label from the individual tuple passed in before falling back to the signature `rest` parameter name\n' +
                '                const name = associatedNames && associatedNames[i] ? associatedNames[i] :\n' +
                '                    getParameterNameAtPosition(sig, restIndex + i, restType);\n' +
                '                const flags = restType.target.elementFlags[i]!;\n' +
                '                const checkFlags = flags & ElementFlags.Variable ? CheckFlags.RestParameter :\n' +
                '                    flags & ElementFlags.Optional ? CheckFlags.OptionalParameter : 0;\n' +
                '                const symbol = createSymbol(SymbolFlags.FunctionScopedVariable, name, checkFlags);\n' +
                '                symbol.links.type = flags & ElementFlags.Rest ? createArrayType(t) : t;\n' +
                '                return symbol;\n' +
                '            });\n' +
                '            return concatenate(sig.parameters.slice(0, restIndex), restParams);\n' +
                '        }',
        ],
    },
    {
        file: 'checker.ts',
        route: ['createTypeChecker', 'getDiagnosticsWorker'],
        binding: 'semanticDiagnostics',
        type: 'readonly DiagnosticWithLocation[]',
        expected: [
            'function getDiagnosticsWorker(sourceFile: SourceFile | undefined, nodesToCheck: Node[] | undefined): readonly Diagnostic[] {\n' +
                '        if (sourceFile) {\n' +
                '            ensurePendingDiagnosticWorkComplete();\n' +
                '            // Some global diagnostics are deferred until they are needed and\n' +
                '            // may not be reported in the first call to getGlobalDiagnostics.\n' +
                '            // We should catch these changes and report them.\n' +
                '            const previousGlobalDiagnostics = diagnostics.getGlobalDiagnostics();\n' +
                '            const previousGlobalDiagnosticsSize = previousGlobalDiagnostics.length;\n' +
                '\n' +
                '            checkSourceFileWithEagerDiagnostics(sourceFile, nodesToCheck);\n' +
                '            const semanticDiagnostics = diagnostics.getDiagnostics(sourceFile.fileName);\n' +
                '            if (nodesToCheck) {\n' +
                '                // No need to get global diagnostics.\n' +
                '                return semanticDiagnostics;\n' +
                '            }\n' +
                '            const currentGlobalDiagnostics = diagnostics.getGlobalDiagnostics();\n' +
                '            if (currentGlobalDiagnostics !== previousGlobalDiagnostics) {\n' +
                '                // If the arrays are not the same reference, new diagnostics were added.\n' +
                '                const deferredGlobalDiagnostics = relativeComplement(previousGlobalDiagnostics, currentGlobalDiagnostics, compareDiagnostics);\n' +
                '                return concatenate(deferredGlobalDiagnostics, semanticDiagnostics);\n' +
                '            }\n' +
                '            else if (previousGlobalDiagnosticsSize === 0 && currentGlobalDiagnostics.length > 0) {\n' +
                '                // If the arrays are the same reference, but the length has changed, a single\n' +
                '                // new diagnostic was added as DiagnosticCollection attempts to reuse the\n' +
                '                // same array.\n' +
                '                return concatenate(currentGlobalDiagnostics, semanticDiagnostics);\n' +
                '            }\n' +
                '\n' +
                '            return semanticDiagnostics;\n' +
                '        }\n' +
                '\n' +
                '        // Global diagnostics are always added when a file is not provided to\n' +
                '        // getDiagnostics\n' +
                '        forEach(host.getSourceFiles(), file => checkSourceFileWithEagerDiagnostics(file));\n' +
                '        return diagnostics.getDiagnostics();\n' +
                '    }',
        ],
    },
    {
        file: 'core.ts',
        route: ['map'],
        expected: [
            'export function map<T, U>(array: readonly T[], f: (x: T, i: number) => U): U[];',
            'export function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined;',
            'export function map<T, U>(array: readonly T[] | undefined, f: (x: T, i: number) => U): U[] | undefined {\n' +
                '    let result: U[] | undefined;\n' +
                '    if (array !== undefined) {\n' +
                '        result = [];\n' +
                '        for (let i = 0; i < array.length; i++) {\n' +
                '            result.push(f(array[i]!, i));\n' +
                '        }\n' +
                '    }\n' +
                '    return result;\n' +
                '}',
        ],
    },
    {
        file: 'core.ts',
        route: ['insertSorted'],
        expected: [
            'export function insertSorted<T>(\n' +
                '    array: SortedArray<T>,\n' +
                '    insert: T,\n' +
                '    compare: Comparer<T>,\n' +
                '    equalityComparer?: EqualityComparer<T>,\n' +
                '    allowDuplicates?: boolean,\n' +
                '): boolean {\n' +
                '    if (array.length === 0) {\n' +
                '        array.push(insert);\n' +
                '        return true;\n' +
                '    }\n' +
                '\n' +
                '    const insertIndex = binarySearch(array, insert, identity, compare);\n' +
                '    if (insertIndex < 0) {\n' +
                '        if (equalityComparer && !allowDuplicates) {\n' +
                '            const idx = ~insertIndex;\n' +
                '            if (idx > 0 && equalityComparer(insert, array[idx - 1]!)) {\n' +
                '                return false;\n' +
                '            }\n' +
                '            if (idx < array.length && equalityComparer(insert, array[idx]!)) {\n' +
                '                array.splice(idx, 1, insert);\n' +
                '                return true;\n' +
                '            }\n' +
                '        }\n' +
                '        array.splice(~insertIndex, 0, insert);\n' +
                '        return true;\n' +
                '    }\n' +
                '\n' +
                '    if (allowDuplicates) {\n' +
                '        array.splice(insertIndex, 0, insert);\n' +
                '        return true;\n' +
                '    }\n' +
                '\n' +
                '    return false;\n' +
                '}',
        ],
    },
    {
        file: 'core.ts',
        route: ['concatenate'],
        expected: [
            'export function concatenate<T>(array1: T[], array2: T[]): T[];',
            'export function concatenate<T>(array1: readonly T[], array2: readonly T[]): readonly T[];',
            'export function concatenate<T>(array1: T[], array2: T[] | undefined): T[];',
            'export function concatenate<T>(array1: T[] | undefined, array2: T[]): T[] | undefined;',
            'export function concatenate<T>(array1: readonly T[], array2: readonly T[] | undefined): readonly T[];',
            'export function concatenate<T>(array1: readonly T[] | undefined, array2: readonly T[]): readonly T[] | undefined;',
            'export function concatenate<T>(array1: T[] | undefined, array2: T[] | undefined): T[] | undefined;',
            'export function concatenate<T>(array1: readonly T[] | undefined, array2: readonly T[] | undefined): readonly T[] | undefined;',
            'export function concatenate<T>(array1: readonly T[] | undefined, array2: readonly T[] | undefined): readonly T[] | undefined {\n' +
                '    if (array2 === undefined || array2.length === 0) return array1;\n' +
                '    if (array1 === undefined || array1.length === 0) return array2;\n' +
                '    return [...array1, ...array2];\n' +
                '}',
        ],
    },
    {
        file: 'utilities.ts',
        route: ['createDiagnosticCollection'],
        expected: [
            'export function createDiagnosticCollection(): DiagnosticCollection {\n' +
                '    let nonFileDiagnostics = [] as Diagnostic[] as SortedArray<Diagnostic>; // See GH#19873\n' +
                '    const filesWithDiagnostics = [] as string[] as SortedArray<string>;\n' +
                '    const fileDiagnostics = new Map<string, SortedArray<DiagnosticWithLocation>>();\n' +
                '    let hasReadNonFileDiagnostics = false;\n' +
                '\n' +
                '    return {\n' +
                '        add,\n' +
                '        lookup,\n' +
                '        getGlobalDiagnostics,\n' +
                '        getDiagnostics,\n' +
                '    };\n' +
                '\n' +
                '    function lookup(diagnostic: Diagnostic): Diagnostic | undefined {\n' +
                '        let diagnostics: SortedReadonlyArray<Diagnostic> | undefined;\n' +
                '        if (diagnostic.file) {\n' +
                '            diagnostics = fileDiagnostics.get(diagnostic.file.fileName);\n' +
                '        }\n' +
                '        else {\n' +
                '            diagnostics = nonFileDiagnostics;\n' +
                '        }\n' +
                '        if (!diagnostics) {\n' +
                '            return undefined;\n' +
                '        }\n' +
                '        const result = binarySearch(diagnostics, diagnostic, identity, compareDiagnosticsSkipRelatedInformation);\n' +
                '        if (result >= 0) {\n' +
                '            return diagnostics[result];\n' +
                '        }\n' +
                '        if (~result > 0 && diagnosticsEqualityComparer(diagnostic, diagnostics[~result - 1]!)) {\n' +
                '            return diagnostics[~result - 1];\n' +
                '        }\n' +
                '        return undefined;\n' +
                '    }\n' +
                '\n' +
                '    function add(diagnostic: Diagnostic): void {\n' +
                '        let diagnostics: SortedArray<Diagnostic> | undefined;\n' +
                '        if (diagnostic.file) {\n' +
                '            diagnostics = fileDiagnostics.get(diagnostic.file.fileName);\n' +
                '            if (!diagnostics) {\n' +
                '                diagnostics = [] as unknown as SortedArray<DiagnosticWithLocation>; // See GH#19873\n' +
                '                fileDiagnostics.set(diagnostic.file.fileName, diagnostics as SortedArray<DiagnosticWithLocation>);\n' +
                '                insertSorted(filesWithDiagnostics, diagnostic.file.fileName, compareStringsCaseSensitive);\n' +
                '            }\n' +
                '        }\n' +
                '        else {\n' +
                "            // If we've already read the non-file diagnostics, do not modify the existing array.\n" +
                '            if (hasReadNonFileDiagnostics) {\n' +
                '                hasReadNonFileDiagnostics = false;\n' +
                '                nonFileDiagnostics = nonFileDiagnostics.slice() as SortedArray<Diagnostic>;\n' +
                '            }\n' +
                '\n' +
                '            diagnostics = nonFileDiagnostics;\n' +
                '        }\n' +
                '\n' +
                '        insertSorted(diagnostics, diagnostic, compareDiagnosticsSkipRelatedInformation, diagnosticsEqualityComparer);\n' +
                '    }\n' +
                '\n' +
                '    function getGlobalDiagnostics(): Diagnostic[] {\n' +
                '        hasReadNonFileDiagnostics = true;\n' +
                '        return nonFileDiagnostics;\n' +
                '    }\n' +
                '\n' +
                '    function getDiagnostics(fileName: string): DiagnosticWithLocation[];\n' +
                '    function getDiagnostics(): Diagnostic[];\n' +
                '    function getDiagnostics(fileName?: string): readonly Diagnostic[] {\n' +
                '        if (fileName) {\n' +
                '            return fileDiagnostics.get(fileName) || [];\n' +
                '        }\n' +
                '\n' +
                '        const fileDiags: Diagnostic[] = flatMapToMutable(filesWithDiagnostics, f => fileDiagnostics.get(f));\n' +
                '        if (!nonFileDiagnostics.length) {\n' +
                '            return fileDiags;\n' +
                '        }\n' +
                '        fileDiags.unshift(...nonFileDiagnostics);\n' +
                '        return fileDiags;\n' +
                '    }\n' +
                '}',
        ],
    },
];

const inputs = new Map();
for(const file of new Set(pins.map((pin) => pin.file))) {
    const target = path.join(process.argv[2], 'src/compiler', file);
    const text = fs.readFileSync(target, 'utf8');
    const stripped = text.replaceAll('\r\n', '');
    assert(
        !stripped.includes('\r') && !(text.includes('\r\n') && stripped.includes('\n')),
        `mixed or bare CR line endings in ${file}`,
    );
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, `cannot parse ${file}`);
    inputs.set(file, { target, text, source });
}

function declarationsAt(source, route) {
    let scope = source;
    let declarations;
    for(const name of route) {
        declarations = scope.statements.filter((node) => ts.isFunctionDeclaration(node) && node.name?.text === name);
        const bodies = declarations.filter((node) => node.body);
        assert(bodies.length === 1, `expected one body for ${route.join('/')}`);
        scope = bodies[0].body;
    }
    return { declarations, scope };
}

const edits = [];
for(const pin of pins) {
    const { source } = inputs.get(pin.file);
    const { declarations, scope } = declarationsAt(source, pin.route);
    const label = pin.route.join('/');
    const actual = declarations.map((node) => node.getText(source).replaceAll('\r\n', '\n'));
    assert(JSON.stringify(actual) === JSON.stringify(pin.expected), `unexpected pinned text in ${label}`);
    if(!pin.binding) continue;
    const matches = [];
    function visit(node) {
        if(ts.isFunctionLike(node)) return;
        if(
            ts.isVariableDeclaration(node) &&
            ts.isIdentifier(node.name) &&
            node.name.text === pin.binding &&
            node.parent.flags & ts.NodeFlags.Const
        )
            matches.push(node);
        ts.forEachChild(node, visit);
    }
    visit(scope);
    assert(
        matches.length === 1 && !matches[0].type && matches[0].initializer,
        `expected one untyped const ${pin.binding} in ${label}`,
    );
    edits.push({ binding: pin.binding, at: matches[0].name.end, text: ': ' + pin.type });
}

const { target, text } = inputs.get('checker.ts');
let after = text;
for(const edit of edits.sort((left, right) => right.at - left.at)) {
    after = after.slice(0, edit.at) + edit.text + after.slice(edit.at);
}
assert.equal(fs.readFileSync(target, 'utf8'), text, 'checker.ts changed while planning');
fs.writeFileSync(target, after);
console.log(JSON.stringify({ files: 1, declarations: edits.map((edit) => edit.binding) }));
