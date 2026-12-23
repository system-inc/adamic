'use strict';

// Holds the names checker.ts takes from the compiler's barrel to the declarations the two family 2 adapters read,
// without pinning a file either one never edits. For each binding: checker.ts imports it from the barrel under its
// own name, exactly once; TypeScript's resolver, under the compiler's config, takes both hops to the expected files;
// the barrel stars that file exactly once; and nothing else under src/ can supply the name.

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require(process.env.CENSUS_TYPESCRIPT || 'typescript');

const checker = 'src/compiler/checker.ts';
const barrel = 'src/compiler/_namespaces/ts.ts';
const barrelSpecifier = './_namespaces/ts.js';
const compilerConfig = 'src/compiler/tsconfig.json';
// A directory no tree has, so the resolver sees only the files it's handed.
const virtualRoot = '/family-2-bindings/';
const isSourceFile = (file) => /\.[cm]?tsx?$/.test(file);

// Answers TypeScript's config parser and resolver through `read`, which takes a path within the tree and gives its
// text, or undefined for a file that isn't there.
function treeHost(read) {
    const relative = (name) => path.posix.relative(virtualRoot, name);
    return {
        useCaseSensitiveFileNames: true,
        readDirectory: () => [],
        fileExists: (name) => read(relative(name)) !== undefined,
        readFile: (name) => read(relative(name)),
    };
}

// The compiler's options as tsc computes them, with every config it extends applied.
function compilerOptions(host) {
    const name = virtualRoot + compilerConfig;
    const refuse = (diagnostic) => {
        const reason = ts.flattenDiagnosticMessageText(diagnostic.messageText, ' ');
        assert.fail(`${compilerConfig} can't be read: ${reason}`);
    };
    const text = host.readFile(name);
    assert(text !== undefined, `${compilerConfig} can't be read: it isn't in the tree`);
    const config = ts.parseConfigFileTextToJson(name, text);
    if(config.error) refuse(config.error);
    const parsed = ts.parseJsonConfigFileContent(config.config, host, path.posix.dirname(name), undefined, name);
    // 18003 is "no inputs were found", which a host that lists no directory always earns.
    const error = parsed.errors.find((diagnostic) => diagnostic.code !== 18003);
    if(error) refuse(error);
    return parsed.options;
}

// Every file the guard reads: all of src/'s TypeScript, and each config the compiler's config extends.
function readInputs(tree) {
    const root = fs.realpathSync(tree);
    const inputs = {};
    function read(file) {
        const target = fs.realpathSync(path.join(root, file));
        const within = path.relative(root, target);
        assert(
            within !== '..' && !within.startsWith('..' + path.sep) && !path.isAbsolute(within),
            file + ' outside the input root',
        );
        inputs[file] = fs.readFileSync(target, 'utf8');
        return inputs[file];
    }
    function visit(directory) {
        for(const entry of fs.readdirSync(path.join(root, directory), { withFileTypes: true })) {
            const file = path.posix.join(directory, entry.name);
            if(entry.isDirectory()) visit(file);
            else {
                assert(entry.isFile(), file + ' is not a regular file or a directory');
                if(isSourceFile(file)) read(file);
            }
        }
    }
    visit('src');
    const host = treeHost((file) => {
        if(Object.hasOwn(inputs, file)) return inputs[file];
        // Nothing outside the tree is read, so a config found only there is one that can't be read.
        if(file.startsWith('../') || !fs.statSync(path.join(root, file), { throwIfNoEntry: false })?.isFile()) {
            return undefined;
        }
        return read(file);
    });
    compilerOptions(host);
    return inputs;
}

function parse(file, text) {
    const source = ts.createSourceFile(
        file,
        text,
        ts.ScriptTarget.Latest,
        true,
        ts.getScriptKindFromFileName(file),
    );
    assert.equal(source.parseDiagnostics.length, 0, file + ' does not parse');
    return source;
}

function moduleSpecifier(statement) {
    if(ts.isImportDeclaration(statement) || ts.isExportDeclaration(statement)) {
        return statement.moduleSpecifier?.text;
    }
    if(ts.isImportEqualsDeclaration(statement) && ts.isExternalModuleReference(statement.moduleReference)) {
        return statement.moduleReference.expression?.text;
    }
}

// A relative specifier bypasses node_modules, package imports, package exports and self-name lookup.
function requireRelativeSpecifiers(sources) {
    for(const source of sources) {
        for(const statement of source.statements) {
            const specifier = moduleSpecifier(statement);
            if(specifier === undefined) continue;
            assert(
                /^\.{1,2}\//.test(specifier),
                `${source.fileName}: module specifier ${JSON.stringify(specifier)} is not relative`,
            );
        }
    }
}

// checker.ts binds each name to the barrel's export of that name, and to nothing else.
function requireOwnImports(source, bindings) {
    const introduced = [];
    for(const statement of source.statements) {
        if(ts.isImportEqualsDeclaration(statement)) introduced.push({ local: statement.name.text });
        if(!ts.isImportDeclaration(statement) || !statement.importClause) continue;
        const { name, namedBindings } = statement.importClause;
        if(name) introduced.push({ local: name.text });
        if(!namedBindings) continue;
        if(ts.isNamespaceImport(namedBindings)) introduced.push({ local: namedBindings.name.text });
        else {
            for(const element of namedBindings.elements) {
                introduced.push({
                    local: element.name.text,
                    imported: (element.propertyName ?? element.name).text,
                    from: statement.moduleSpecifier.text,
                });
            }
        }
    }
    for(const { name } of bindings) {
        const found = introduced.filter((each) => each.local === name || each.imported === name);
        assert(
            found.length === 1 &&
                found[0].local === name &&
                found[0].imported === name &&
                found[0].from === barrelSpecifier,
            `${checker} must import ${name} from "${barrelSpecifier}" under its own name, once`,
        );
    }
}

function requireStars(inputs, namespaces, bindings) {
    const host = treeHost((file) => inputs[file]);
    const options = compilerOptions(host);
    const resolve = (specifier, from) => {
        const found = ts.resolveModuleName(specifier, virtualRoot + from, options, host).resolvedModule;
        return found && path.posix.relative(virtualRoot, found.resolvedFileName);
    };
    assert(
        resolve(barrelSpecifier, checker) === barrel,
        `${barrelSpecifier} from ${checker} no longer resolves to ${barrel}`,
    );
    const stars = namespaces.statements.filter(
        (node) => ts.isExportDeclaration(node) && !node.exportClause && node.moduleSpecifier,
    );
    for(const { specifier, file } of bindings) {
        assert(resolve(specifier, barrel) === file, `${specifier} from ${barrel} no longer resolves to ${file}`);
        const reaching = stars.filter((node) => resolve(node.moduleSpecifier.text, barrel) === file);
        assert(
            reaching.length === 1 && reaching[0].moduleSpecifier.text === specifier && !reaching[0].isTypeOnly,
            `${barrel} needs exactly one export * from "${specifier}"`,
        );
    }
    // The supplier search reads src/ alone, so a star from outside it could bring a name the search never sees.
    for(const node of stars) {
        const target = path.posix.join(path.posix.dirname(barrel), node.moduleSpecifier.text);
        assert(
            target.startsWith('src/'),
            `${barrel}: export * from ${JSON.stringify(node.moduleSpecifier.text)} reaches outside src`,
        );
    }
}

function declaredNames(name) {
    if(!name) return [];
    if(!ts.isObjectBindingPattern(name) && !ts.isArrayBindingPattern(name)) return [name.text];
    return name.elements.flatMap((element) => (ts.isBindingElement(element) ? declaredNames(element.name) : []));
}

function isNamedDeclaration(node) {
    return (
        ts.isFunctionDeclaration(node) ||
        ts.isClassDeclaration(node) ||
        ts.isInterfaceDeclaration(node) ||
        ts.isTypeAliasDeclaration(node) ||
        ts.isEnumDeclaration(node) ||
        ts.isModuleDeclaration(node) ||
        ts.isImportEqualsDeclaration(node) ||
        ts.isVariableDeclaration(node)
    );
}

function isAugmentation(node) {
    return (
        ts.isModuleDeclaration(node) &&
        (ts.isStringLiteral(node.name) || (node.flags & ts.NodeFlags.GlobalAugmentation) !== 0)
    );
}

// Every way a file can supply one of the names: an export list or `* as` under that name, an exported declaration at
// the file's top level, and any declaration of it inside a `declare module` or `declare global` body, which needs no
// export word to change what the name means. Names are compared as parsed, so an escape can't hide one.
function suppliers(source, names) {
    const found = [];
    const note = (name, kind) => {
        if(names.has(name)) found.push({ name, kind });
    };
    function augmented(node) {
        if(isNamedDeclaration(node)) {
            for(const name of declaredNames(node.name)) note(name, 'augmentation');
        }
        ts.forEachChild(node, augmented);
    }
    function visit(node) {
        if(ts.isExportSpecifier(node) || ts.isNamespaceExport(node)) note(node.name.text, 'list');
        if(isAugmentation(node) && node.body) augmented(node.body);
        ts.forEachChild(node, visit);
    }
    visit(source);
    for(const statement of source.statements) {
        const words = new Set(statement.modifiers?.map((modifier) => modifier.kind));
        if(!words.has(ts.SyntaxKind.ExportKeyword) || words.has(ts.SyntaxKind.DefaultKeyword)) continue;
        const declarations = ts.isVariableStatement(statement)
            ? statement.declarationList.declarations
            : [statement];
        for(const declaration of declarations) {
            for(const name of declaredNames(declaration.name)) note(name, 'declaration');
        }
    }
    return found;
}

function requireOneSupplier(inputs, bindings) {
    const names = new Set(bindings.map((binding) => binding.name));
    const declared = new Set();
    for(const [file, text] of Object.entries(inputs)) {
        if(!file.startsWith('src/') || !isSourceFile(file)) continue;
        // An escaped spelling hides a name from a text search, so a file holding a backslash is parsed too.
        if(!text.includes('\\') && ![...names].some((name) => text.includes(name))) continue;
        for(const { name, kind } of suppliers(parse(file, text), names)) {
            assert(kind !== 'augmentation', `${file}: ${name} declared inside a module or global augmentation`);
            assert(kind !== 'list', `${file}: ${name} named by an export list`);
            const binding = bindings.find((each) => each.name === name);
            assert(binding.file === file, `${file}: a second export of ${name}`);
            declared.add(name);
        }
    }
    for(const { name, file } of bindings) assert(declared.has(name), `${file} exports no ${name}`);
}

// Each binding is { name, file, specifier }: the name checker.ts takes from the barrel, the file that declares it,
// and the specifier the barrel's star export names that file by.
function checkBindings(inputs, bindings) {
    const source = parse(checker, inputs[checker]);
    const namespaces = parse(barrel, inputs[barrel]);
    requireRelativeSpecifiers([source, namespaces]);
    requireOwnImports(source, bindings);
    requireStars(inputs, namespaces, bindings);
    requireOneSupplier(inputs, bindings);
}

module.exports = { barrel, checkBindings, checker, compilerConfig, readInputs };
