#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const ts = require('typescript');

if(ts.version !== '6.0.3') throw new Error(`expected TypeScript 6.0.3, got ${ts.version}`);
if(process.argv.length !== 3) throw new Error('usage: node adapt.cjs <tree>');

const root = path.resolve(process.argv[2], 'src/compiler');
const beforePath = 'Readonly<PathPathComponents>';
const afterPath = 'readonly Path[]';
const helperPins = require('./helpers.json');
const edits = new Map([
    [
        'getDirectoryToWatchFailedLookupLocation',
        [
            ['parameter', 'rootPathComponents'],
            ['const', 'failedLookupPathComponents'],
        ],
    ],
    [
        'getDirectoryToWatchFromFailedLookupLocationDirectory',
        [
            ['parameter', 'dirPathComponents'],
            ['parameter', 'rootPathComponents'],
        ],
    ],
    [
        'getDirectoryOfFailedLookupWatch',
        [
            ['parameter', 'dirPathComponents'],
            ['let', 'packageDirLength'],
        ],
    ],
    ['getDirectoryToWatchFailedLookupLocationFromTypeRoot', [['parameter', 'rootPathComponents']]],
]);
const internalHelpers = new Set([
    'getDirectoryToWatchFailedLookupLocation',
    'getDirectoryToWatchFailedLookupLocationFromTypeRoot',
]);
const firstHead = [
    ['perceivedOsRootLengthForWatching', ['pathComponents']],
    ['canWatchDirectoryOrFile', ['pathComponents']],
    ['isInDirectoryPath', ['dirComponents', 'fileOrDirComponents']],
];

function one(matches, label) {
    if(matches.length !== 1) throw new Error(`expected one ${label}, found ${matches.length}`);
    return matches[0];
}

function binding(node, name) {
    return node.name && ts.isIdentifier(node.name) && node.name.text === name;
}

function owner(source, name) {
    return one(
        source.statements.filter((n) => ts.isFunctionDeclaration(n) && binding(n, name) && n.body),
        name,
    );
}

function plan(file, configure) {
    const fileName = path.join(root, file);
    const before = fs.readFileSync(fileName, 'utf8');
    const source = ts.createSourceFile(fileName, before, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error(`cannot parse ${file}`);
    const edits = [];
    const states = [];
    function replace(node, expected, replacement) {
        const text = node.getText(source);
        if(text === replacement) {
            states.push('after');
            return 'after';
        }
        if(text !== expected) throw new Error(`${file}: unexpected snapshot ${JSON.stringify(text)}`);
        states.push('before');
        edits.push({ start: node.getStart(source), end: node.end, replacement });
        return 'before';
    }
    configure(source, replace);
    let after = before;
    for(const edit of edits.sort((a, b) => b.start - a.start)) {
        after = after.slice(0, edit.start) + edit.replacement + after.slice(edit.end);
    }
    return { fileName, before, after, states };
}

function bindsName(bindingName, name) {
    if(!bindingName) return false;
    if(ts.isIdentifier(bindingName)) return bindingName.text === name;
    if(ts.isArrayBindingPattern(bindingName) || ts.isObjectBindingPattern(bindingName)) {
        return bindingName.elements.some((element) => ts.isBindingElement(element) && bindsName(element.name, name));
    }
    return false;
}

function declaresName(statement, name) {
    if(ts.isVariableStatement(statement)) {
        return statement.declarationList.declarations.some((declaration) => bindsName(declaration.name, name));
    }
    if(ts.isImportDeclaration(statement)) {
        const clause = statement.importClause;
        if(!clause) return false;
        const bindings = clause.namedBindings;
        return (
            bindsName(clause.name, name) ||
            (!!bindings &&
                (ts.isNamedImports(bindings)
                    ? bindings.elements.some((element) => bindsName(element.name, name))
                    : bindsName(bindings.name, name)))
        );
    }
    return (
        (ts.isFunctionDeclaration(statement) ||
            ts.isClassDeclaration(statement) ||
            ts.isInterfaceDeclaration(statement) ||
            ts.isTypeAliasDeclaration(statement) ||
            ts.isEnumDeclaration(statement) ||
            ts.isModuleDeclaration(statement) ||
            ts.isImportEqualsDeclaration(statement)) &&
        bindsName(statement.name, name)
    );
}

function onlyDeclaration(source, name) {
    const declarations = source.statements.filter((statement) => declaresName(statement, name));
    if(declarations.length !== 1) {
        throw new Error(name + ': expected one declaration statement, found ' + declarations.length);
    }
    return declarations[0];
}

function verifySourceExtensions() {
    const src = path.dirname(root);
    const unsupported = fs
        .readdirSync(src, { recursive: true, withFileTypes: true })
        .filter((entry) => !entry.isDirectory() && /\.(mts|cts|tsx)$/.test(entry.name))
        .map((entry) => path.relative(path.dirname(src), path.join(entry.parentPath, entry.name)))
        .sort();
    if(unsupported.length) {
        throw new Error('getDirectoryToWatchFailedLookupLocation: unscanned source file ' + unsupported[0]);
    }
}

function verifyExportBindings(source, fn, name) {
    const exported = fn.modifiers?.some((node) => node.kind === ts.SyntaxKind.ExportKeyword);
    const defaultExport = fn.modifiers?.some((node) => node.kind === ts.SyntaxKind.DefaultKeyword);
    const internalOwner = internalHelpers.has(name);

    function unexpected(text) {
        throw new Error(`${name}: unexpected export binding ${text}`);
    }

    if(defaultExport) unexpected(`export default function ${name}`);
    if(exported && !internalOwner) unexpected(`export function ${name}`);

    for(const statement of source.statements) {
        if(
            ts.isExportDeclaration(statement) &&
            !statement.moduleSpecifier &&
            statement.exportClause &&
            ts.isNamedExports(statement.exportClause)
        ) {
            for(const specifier of statement.exportClause.elements) {
                if((specifier.propertyName ?? specifier.name).text === name) {
                    unexpected(`export { ${specifier.getText(source)} }`);
                }
            }
        }
        if(
            ts.isExportAssignment(statement) &&
            ts.isIdentifier(statement.expression) &&
            statement.expression.text === name
        ) {
            unexpected(statement.getText(source));
        }
    }

    if(internalOwner && (!exported || !ts.getJSDocTags(fn).some((tag) => tag.tagName.text === 'internal'))) {
        throw new Error(`${name}: expected export function ${name} with @internal`);
    }
}

const namespaceModules = new Set([
    'src/compiler/_namespaces/ts.ts',
    'src/compiler/resolutionCache.ts',
    'src/deprecatedCompat/_namespaces/ts.ts',
    'src/harness/_namespaces/ts.ts',
    'src/jsTyping/_namespaces/ts.ts',
    'src/server/_namespaces/ts.ts',
    'src/services/_namespaces/ts.ts',
    'src/testRunner/_namespaces/ts.ts',
    'src/tsc/_namespaces/ts.ts',
    'src/typescript/_namespaces/ts.ts',
    'src/typescript/typescript.ts',
    'src/typingsInstallerCore/_namespaces/ts.ts',
]);

function verifyCallOnly(source, name, declaration) {
    const external = declaration === undefined;
    const namespaces = new Set();

    function exposesOwner(specifier) {
        if(!specifier || !ts.isStringLiteralLike(specifier) || !specifier.text.startsWith('.')) return false;
        const target = path.posix.normalize(path.posix.join(path.posix.dirname(source.fileName), specifier.text));
        return (
            namespaceModules.has(target) ||
            namespaceModules.has(target.replace(/\.js$/, '.ts')) ||
            namespaceModules.has(target + '.ts')
        );
    }

    if(external) {
        for(const statement of source.statements) {
            if(ts.isImportDeclaration(statement)) {
                const binding = statement.importClause?.namedBindings;
                if(binding && ts.isNamespaceImport(binding) && exposesOwner(statement.moduleSpecifier)) {
                    namespaces.add(binding.name.text);
                }
            }
            else if(
                ts.isImportEqualsDeclaration(statement) &&
                ts.isExternalModuleReference(statement.moduleReference) &&
                exposesOwner(statement.moduleReference.expression)
            ) {
                namespaces.add(statement.name.text);
            }
        }
    }

    function namespaceName(node) {
        return ts.isIdentifier(node) && namespaces.has(node.text);
    }

    function namespaceType(node) {
        while(ts.isParenthesizedTypeNode(node)) node = node.type;
        return (
            (ts.isTypeQueryNode(node) && namespaceName(node.exprName)) ||
            (ts.isImportTypeNode(node) &&
                !node.qualifier &&
                ts.isLiteralTypeNode(node.argument) &&
                exposesOwner(node.argument.literal))
        );
    }

    function memberName(node) {
        let key = node;
        while(ts.isParenthesizedExpression(key.parent)) key = key.parent;
        const parent = key.parent;
        if(ts.isLiteralTypeNode(parent)) {
            key = parent;
            while(ts.isParenthesizedTypeNode(key.parent)) key = key.parent;
            return ts.isIndexedAccessTypeNode(key.parent) && key.parent.indexType === key;
        }
        return (
            (ts.isElementAccessExpression(parent) && parent.argumentExpression === key) ||
            (ts.isComputedPropertyName(parent) && parent.expression === key)
        );
    }

    function unsafeNamespaceUse(node) {
        if(ts.isElementAccessExpression(node) && namespaceName(ts.skipParentheses(node.expression))) {
            // Literal owner keys are covered by memberName. Stock tsc checks that other literal keys exist.
            return !node.argumentExpression || !ts.isStringLiteralLike(ts.skipParentheses(node.argumentExpression));
        }
        return (
            (ts.isIndexedAccessTypeNode(node) && namespaceType(node.objectType)) ||
            (ts.isTypeOperatorNode(node) && node.operator === ts.SyntaxKind.KeyOfKeyword && namespaceType(node.type))
        );
    }

    function refuse(node) {
        let statement = node;
        while(!ts.isStatement(statement) && statement.parent) statement = statement.parent;
        const { line, character } = source.getLineAndCharacterOfPosition(node.getStart(source));
        const file = external ? source.fileName + ':' : '';
        throw new Error(
            name +
                ': reference outside a call at ' +
                file +
                (line + 1) +
                ':' +
                (character + 1) +
                ' in ' +
                statement.getText(source),
        );
    }

    function visit(node) {
        if(ts.isIdentifier(node) && node.text === name && node !== declaration) {
            const parent = node.parent;
            const callee = ts.isCallExpression(parent) && parent.expression === node;
            const imported = external && ts.isImportSpecifier(parent) && !parent.propertyName && parent.name === node;
            const qualifiedCallee =
                external &&
                ts.isPropertyAccessExpression(parent) &&
                parent.name === node &&
                ts.isCallExpression(parent.parent) &&
                parent.parent.expression === parent;
            if(!callee && !imported && !qualifiedCallee) refuse(node);
        }
        if(ts.isStringLiteralLike(node) && node.text === name && memberName(node)) refuse(node);
        if(external && unsafeNamespaceUse(node)) refuse(node);
        ts.forEachChild(node, visit);
    }
    visit(source);
}

function verifyExternalCalls(name) {
    const src = path.dirname(root);
    const tree = path.dirname(src);
    for(const module of namespaceModules) {
        if(!fs.statSync(path.join(tree, module), { throwIfNoEntry: false })?.isFile()) {
            throw new Error(name + ': expected namespace module ' + module);
        }
    }
    const files = fs
        .readdirSync(src, { recursive: true, withFileTypes: true })
        .filter((entry) => entry.isFile() && entry.name.endsWith('.ts'))
        .map((entry) => path.join(entry.parentPath, entry.name))
        .sort();
    for(const file of files) {
        if(file === path.join(root, 'resolutionCache.ts')) continue;
        const relative = path.relative(tree, file);
        const source = ts.createSourceFile(relative, fs.readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true);
        if(source.parseDiagnostics.length) throw new Error('cannot parse ' + relative);
        verifyCallOnly(source, name);
    }
}

function parameter(fn, member, label) {
    return one(
        fn.parameters.filter((node) => binding(node, member)),
        label,
    );
}

function verifyFirstHead(source) {
    for(const [name, members] of firstHead) {
        const fn = owner(source, name);
        for(const member of members) {
            const label = name + '.' + member;
            if(parameter(fn, member, label).type?.getText(source) !== afterPath) {
                throw new Error(label + ": expected the first head's readonly Path[]");
            }
        }
    }
}

function local(fn, kind, member, label) {
    const flag = kind === 'const' ? ts.NodeFlags.Const : ts.NodeFlags.Let;
    const declarations = fn.body.statements
        .filter(
            (statement) =>
                ts.isVariableStatement(statement) &&
                (statement.declarationList.flags & ts.NodeFlags.BlockScoped) === flag,
        )
        .flatMap((statement) => Array.from(statement.declarationList.declarations))
        .filter((declaration) => binding(declaration, member));
    const declaration = one(declarations, label);
    if(kind === 'let' && (declaration.initializer || declaration.parent.declarations.length !== 1)) {
        throw new Error(label + ': expected a single uninitialized let declaration');
    }
    return declaration;
}

function slots(fn, name) {
    return edits.get(name).map(([kind, member]) => {
        const label = name + '.' + member;
        const declaration = kind === 'parameter' ? parameter(fn, member, label) : local(fn, kind, member, label);
        if(kind === 'let') {
            return { member, label, node: declaration, before: member, after: member + ': number | undefined' };
        }
        if(!declaration.type) throw new Error(label + ': expected a type annotation');
        return { member, label, node: declaration.type, before: beforePath, after: afterPath };
    });
}

function verifyOutput(text) {
    const source = ts.createSourceFile('resolutionCache.ts', text, ts.ScriptTarget.Latest, true);
    if(source.parseDiagnostics.length) throw new Error('cannot parse planned resolutionCache.ts');
    const owners = new Map();
    for(const name of edits.keys()) {
        const fn = owner(source, name);
        owners.set(name, fn);
        for(const slot of slots(fn, name)) {
            if(slot.node.getText(source) !== slot.after) {
                throw new Error(slot.label + ' after: expected ' + slot.after);
            }
        }
    }
    for(const [name, fn] of owners) {
        if(fn.getText(source) !== helperPins[name].after) {
            throw new Error(name + ' after: planned helper text differs from its pinned after text');
        }
    }
}

const change = plan('resolutionCache.ts', (source, replace) => {
    verifyFirstHead(source);
    verifySourceExtensions();
    for(const name of edits.keys()) {
        onlyDeclaration(source, name);
        const fn = owner(source, name);
        verifyExportBindings(source, fn, name);
        verifyCallOnly(source, name, fn.name);
        if(internalHelpers.has(name)) verifyExternalCalls(name);
        const states = new Set();
        for(const slot of slots(fn, name)) {
            states.add(replace(slot.node, slot.before, slot.after));
        }
        // The file-wide state check handles mixed input, including a mixed helper.
        if(states.size === 1) {
            const [side] = states;
            if(fn.getText(source) !== helperPins[name][side]) {
                throw new Error(name + ': helper text differs from its pinned ' + side + ' text');
            }
        }
    }
});

if(new Set(change.states).size !== 1) {
    throw new Error('expected a wholly original or wholly adapted failed-lookup snapshot');
}
verifyOutput(change.after);
if(change.before !== change.after) fs.writeFileSync(change.fileName, change.after);
